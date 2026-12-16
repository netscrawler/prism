package outcome

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync/atomic"
)

type beforeSendError struct{ error }

func (e beforeSendError) Unwrap() error { return e.error }

// BeforeSend reports whether a client error occurred before obtaining a connection.
func BeforeSend(err error) bool {
	if errors.Is(err, ErrUnknown) {
		return false
	}

	if _, ok := errors.AsType[beforeSendError](err); ok {
		return true
	}

	netErr, ok := errors.AsType[*net.OpError](err)

	return ok && netErr.Op == "dial"
}

// Request observes whether a transport connection was obtained before an error.
func Request(client *http.Client, req *http.Request) (*http.Response, error) {
	var connected atomic.Bool

	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) {
		connected.Store(true)
	}}

	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	req.GetBody = nil

	//nolint:gosec // Адрес API задаётся конфигурацией.
	resp, err := client.Do(
		req,
	)
	if err == nil {
		return resp, nil
	}

	// Telegram includes its token in the request URL.
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		err = urlErr.Err
	}

	if connected.Load() {
		return nil, MarkUnknown(err)
	}

	return nil, beforeSendError{err}
}
