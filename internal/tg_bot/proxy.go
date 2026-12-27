package tgbot

import (
	"errors"
	"net/http"
	"net/url"
)

// buildHTTPClient применяет заданный прокси, включая авторизацию SOCKS5.
func buildHTTPClient(proxyStr string) (*http.Client, error) {
	if proxyStr == "" {
		return &http.Client{}, nil
	}

	u, err := url.Parse(proxyStr)
	if err != nil || u.Hostname() == "" {
		return nil, errors.New("invalid proxy")
	}

	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
		return &http.Client{
			Transport: &http.Transport{Proxy: http.ProxyURL(u)},
		}, nil

	default:
		return nil, errors.New("unsupported proxy scheme")
	}
}
