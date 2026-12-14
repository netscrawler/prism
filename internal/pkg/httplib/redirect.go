package httplib

import (
	"errors"
	"net/http"
)

// ErrTooManyRedirects останавливает цепочку перенаправлений.
var ErrTooManyRedirects = errors.New("stopped after 10 redirects")

// SameHostRedirect запрещает отправлять секретные заголовки другому хосту или по другой схеме.
func SameHostRedirect(req *http.Request, via []*http.Request) error {
	const maxRedirects = 10

	if len(via) >= maxRedirects {
		return ErrTooManyRedirects
	}

	if req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
		return http.ErrUseLastResponse
	}

	return nil
}
