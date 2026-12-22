package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"prism/internal/pkg/httplib"
)

const (
	api          = "/api/v1"
	reportsPath  = api + "/reports"
	accountsPath = api + "/users"
	groupsPath   = api + "/groups"
	runsPath     = api + "/runs"
	auditPath    = api + "/audit"
)

var (
	errorCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	objectIDPattern  = regexp.MustCompile(
		`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`,
	)
)

type client struct {
	base string
	http *http.Client
}

type session struct {
	id, csrf string
	cookie   *http.Cookie
}

type request struct {
	method, path, operation string
	body                    any
	etag, idempotencyKey    string
	status                  int
	conflictCode            string
}

type response struct {
	etag     string
	conflict bool
	cookies  []*http.Cookie
}

type statusError struct {
	status  int
	message string
}

func (e *statusError) Error() string { return e.message }

func isServerError(err error) bool {
	failure, ok := errors.AsType[*statusError](err)

	return ok && failure.status >= http.StatusInternalServerError
}

func loopbackURL(value string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil ||
		parsed.Fragment != "" ||
		parsed.RawQuery != "" ||
		parsed.ForceQuery {
		return nil, errors.New(
			"expected a plain HTTP loopback URL without credentials, query or fragment",
		)
	}

	address, err := netip.ParseAddr(parsed.Hostname())
	if err != nil || !address.IsLoopback() {
		return nil, errors.New("expected a numeric loopback address")
	}

	return parsed, nil
}

func newClient(baseURL, stubURL string) (client, error) {
	base, err := loopbackURL(baseURL)
	if err != nil {
		return client{}, fmt.Errorf("base URL: %w", err)
	}

	if base.Path != "" && base.Path != "/" {
		return client{}, errors.New("base URL cannot include an endpoint path")
	}

	if _, err := loopbackURL(stubURL); err != nil {
		return client{}, fmt.Errorf("stub URL: %w", err)
	}

	transport := &http.Transport{
		MaxIdleConnsPerHost: 32,
		IdleConnTimeout:     90 * time.Second,
	}

	return client{
		base: strings.TrimSuffix(base.String(), "/"),
		http: &http.Client{
			Timeout:       30 * time.Second,
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c client) do(
	ctx context.Context,
	auth session,
	call request,
	out any,
	stats *measurements,
) (response, error) {
	if !strings.HasPrefix(call.path, api+"/") {
		return response{}, errors.New(
			"expected an API path on the local server",
		)
	}

	var body io.Reader

	if call.body != nil {
		raw, err := json.Marshal(call.body)
		if err != nil {
			return response{}, fmt.Errorf("encode request body: %w", err)
		}

		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		call.method,
		c.base+call.path,
		body,
	)
	if err != nil {
		return response{}, fmt.Errorf("create API request: %w", err)
	}

	if body != nil {
		req.Header.Set(httplib.ContentType, "application/json")
	}

	if auth.cookie != nil {
		req.AddCookie(auth.cookie)
		req.Header.Set(httplib.XCSRFToken, auth.csrf)
	}

	if call.etag != "" {
		req.Header.Set(httplib.IfMatch, call.etag)
	}

	if call.idempotencyKey != "" {
		req.Header.Set(httplib.IdempotencyKey, call.idempotencyKey)
	}

	started := time.Now()

	ret, err := c.http.Do(req)
	if err != nil {
		stats.record(started, call, 0, false)

		return response{}, fmt.Errorf("%s %s: %w", call.method, call.path, err)
	}
	defer ret.Body.Close()

	if ret.StatusCode != call.status {
		var problem struct {
			Error string `json:"error"`
		}

		decoder := json.NewDecoder(io.LimitReader(ret.Body, 16<<10))
		if decodeErr := decoder.Decode(&problem); decodeErr != nil {
			problem.Error = ""
		}

		allowed := ret.StatusCode == http.StatusConflict &&
			call.conflictCode != "" &&
			call.conflictCode == problem.Error
		stats.record(started, call, ret.StatusCode, allowed)

		if allowed {
			return response{conflict: true}, nil
		}

		code := ""
		if errorCodePattern.MatchString(problem.Error) {
			code = " " + problem.Error
		}

		return response{}, &statusError{
			status: ret.StatusCode,
			message: fmt.Sprintf(
				"%s %s: HTTP %d%s, want %d",
				call.method,
				call.path,
				ret.StatusCode,
				code,
				call.status,
			),
		}
	}

	if out == nil {
		_, err = io.Copy(io.Discard, ret.Body)
	} else {
		err = json.NewDecoder(ret.Body).Decode(out)
	}

	if err != nil {
		stats.record(started, call, 0, false)

		return response{}, fmt.Errorf(
			"read %s %s response: %w",
			call.method,
			call.path,
			err,
		)
	}

	stats.record(started, call, ret.StatusCode, false)

	return response{
		etag:    ret.Header.Get(httplib.HeaderETag),
		cookies: ret.Cookies(),
	}, nil
}

func (c client) login(
	ctx context.Context,
	login, password string,
) (session, error) {
	var me struct {
		ID                 string `json:"id"`
		Role               string `json:"role"`
		Source             string `json:"source"`
		CSRF               string `json:"csrf_token"`
		MustChangePassword bool   `json:"must_change_password"`
	}

	ret, err := c.do(ctx, session{}, request{
		method:    http.MethodPost,
		path:      api + "/auth/login",
		operation: opLogin,
		status:    http.StatusOK,
		body:      map[string]string{"login": login, "password": password},
	}, &me, nil)
	if err != nil {
		return session{}, err
	}

	if me.Role != "admin" || me.Source != "local" ||
		!objectIDPattern.MatchString(me.ID) ||
		me.CSRF == "" ||
		me.MustChangePassword {
		return session{}, errors.New(
			"loadtest requires a local admin with an active session and no pending password change",
		)
	}

	for _, cookie := range ret.cookies {
		if cookie.Name == "prism_session" {
			return session{id: me.ID, csrf: me.CSRF, cookie: cookie}, nil
		}
	}

	return session{}, errors.New(
		"login response did not contain a session cookie",
	)
}

func (c client) logout(
	ctx context.Context,
	session session,
) error {
	_, err := c.do(ctx, session, request{
		method: http.MethodPost,
		path:   api + "/auth/logout",
		status: http.StatusNoContent,
	}, nil, nil)

	return err
}
