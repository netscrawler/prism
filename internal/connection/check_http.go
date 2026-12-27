package connection

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"prism/internal/pkg/httplib"
)

func checkGET(
	ctx context.Context,
	client *http.Client,
	base, path string,
	auth func(*http.Request),
) error {
	req, err := newCheckRequest(ctx, http.MethodGet, base, path, http.NoBody)
	if err != nil {
		return err
	}

	if auth != nil {
		auth(req)
	}

	status, err := checkHTTPStatus(client, req)
	if err != nil {
		return err
	}

	return checkResponseStatus(status)
}

func checkNamedHTTP(
	ctx context.Context,
	client *http.Client,
	cfg HTTPConfig,
) error {
	if DuplicateHTTPHeader(cfg.Headers) != "" {
		return ErrCheckBadResponse
	}

	req, err := newCheckRequest(
		ctx,
		http.MethodHead,
		cfg.BaseURL,
		"",
		http.NoBody,
	)
	if err != nil {
		return err
	}

	for key, value := range cfg.Headers {
		req.Header.Set(key, value)
	}

	switch cfg.Auth {
	case httpBearerAuth:
		bearerCheckAuth(cfg.Token)(req)
	case httpBasicAuth:
		req.SetBasicAuth(cfg.User, cfg.Password.Value())
	case httpHeaderAuth:
		req.Header.Set(cfg.AuthHeader, cfg.Token.Value())
	}

	status, err := checkHTTPStatus(client, req)
	if err == nil && status == http.StatusMethodNotAllowed {
		req.Method = http.MethodGet

		status, err = checkHTTPStatus(client, req)
	}

	if err != nil {
		return err
	}

	return checkResponseStatus(status)
}

func newCheckRequest(
	ctx context.Context,
	method, base, path string,
	body io.Reader,
) (*http.Request, error) {
	target, err := ParseHTTPURL(base)
	if err != nil || target.User != nil || target.Hostname() == "" {
		return nil, ErrCheckBadResponse
	}

	if path != "" {
		target = target.JoinPath(path)
	}

	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, ErrCheckBadResponse
	}

	req.Header.Set(httplib.Accept, "application/json")

	return req, nil
}

func checkHTTPStatus(client *http.Client, req *http.Request) (int, error) {
	resp, err := client.Do(req)
	if err != nil {
		return 0, checkTransportError(err)
	}

	defer resp.Body.Close()

	return resp.StatusCode, nil
}

func checkResponseStatus(status int) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrCheckAuthFailed
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return ErrCheckRedirectRejected
	}

	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return ErrCheckBadResponse
	}

	return nil
}

func checkZabbix(
	ctx context.Context,
	client *http.Client,
	cfg ZabbixConfig,
) error {
	var version string

	if err := checkZabbixRPC(
		ctx,
		client,
		cfg.URL,
		"apiinfo.version",
		map[string]string{},
		&version,
	); err != nil {
		return err
	}

	if version == "" {
		return ErrCheckBadResponse
	}

	var user struct {
		ID string `json:"userid"`
	}

	if err := checkZabbixRPC(
		ctx,
		client,
		cfg.URL,
		"user.checkAuthentication",
		map[string]string{"token": cfg.Token.Value()},
		&user,
	); err != nil {
		return err
	}

	if user.ID == "" {
		return ErrCheckBadResponse
	}

	return nil
}

func checkZabbixRPC(
	ctx context.Context,
	client *http.Client,
	base, method string,
	params map[string]string,
	result any,
) error {
	body, err := json.Marshal(struct {
		Version string            `json:"jsonrpc"`
		ID      int               `json:"id"`
		Method  string            `json:"method"`
		Params  map[string]string `json:"params"`
	}{Version: "2.0", ID: 1, Method: method, Params: params})
	if err != nil {
		return ErrCheckBadResponse
	}

	req, err := newCheckRequest(
		ctx,
		http.MethodPost,
		base,
		"api_jsonrpc.php",
		bytes.NewReader(body),
	)
	if err != nil {
		return err
	}

	req.Header.Set(httplib.ContentType, "application/json-rpc")

	resp, err := client.Do(req)
	if err != nil {
		return checkTransportError(err)
	}

	defer resp.Body.Close()

	if statusErr := checkResponseStatus(resp.StatusCode); statusErr != nil {
		return statusErr
	}

	const maxCheckRPCBody = 64 << 10

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCheckRPCBody+1))
	if err != nil {
		return checkTransportError(err)
	}

	var envelope struct {
		Version string          `json:"jsonrpc"`
		ID      int             `json:"id"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code int `json:"code"`
		} `json:"error"`
	}

	if len(data) > maxCheckRPCBody || json.Unmarshal(data, &envelope) != nil ||
		envelope.Version != "2.0" ||
		envelope.ID != 1 {
		return ErrCheckBadResponse
	}

	if envelope.Error != nil {
		if method == "user.checkAuthentication" &&
			(envelope.Error.Code == -32602 || envelope.Error.Code == -32500) {
			return ErrCheckAuthFailed
		}

		return ErrCheckBadResponse
	}

	if json.Unmarshal(envelope.Result, result) != nil {
		return ErrCheckBadResponse
	}

	return nil
}
