package secret

import (
	"net"
	"net/url"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
)

// HostMatches проверяет хост назначения, учитывая порт, если он задан у секрета.
func HostMatches(host string, u *url.URL) bool {
	host = asciiHost(host)

	return host != "" && (strings.EqualFold(host, asciiHost(u.Host)) ||
		strings.EqualFold(host, asciiHost(u.Hostname())))
}

func asciiHost(host string) string {
	if strings.IndexFunc(
		host,
		func(r rune) bool { return r > unicode.MaxASCII },
	) < 0 {
		return host
	}

	name, port, splitErr := net.SplitHostPort(host)
	if splitErr != nil {
		name = host
	}

	// Сравниваем имена в ASCII, который net/http использует для разрешения адреса.
	ascii, err := idna.Lookup.ToASCII(name)
	if err != nil || ascii == "" {
		return ""
	}

	if splitErr == nil {
		return net.JoinHostPort(ascii, port)
	}

	return ascii
}
