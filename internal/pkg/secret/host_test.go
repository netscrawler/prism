package secret

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHostMatches(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		host string
		url  string
		want bool
	}{
		{name: "distinct IDNs", host: "σ.test", url: "https://ς.test"},
		{name: "IDN to ASCII", host: "bücher.test", url: "https://xn--bcher-kva.test:8443", want: true},
		{name: "ASCII to IDN", host: "XN--BCHER-KVA.TEST:8443", url: "https://bücher.test:8443", want: true},
		{name: "different port", host: "bücher.test:443", url: "https://xn--bcher-kva.test:0443"},
		{name: "implicit port", host: "bücher.test:443", url: "https://xn--bcher-kva.test"},
		{name: "IPv6 any port", host: "2001:DB8::1", url: "https://[2001:db8::1]:443", want: true},
		{name: "IPv6 exact port", host: "[2001:DB8::1]:443", url: "https://[2001:db8::1]:443", want: true},
		{name: "bracketed IPv6 literal", host: "[::1]", url: "https://[::1]", want: true},
		{name: "bracketed IPv6 with URL port", host: "[::1]", url: "https://[::1]:443"},
		{name: "invalid IDN", host: "a\u200db.test", url: "https://a\u200db.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			u, err := url.Parse(tc.url)
			require.NoError(t, err)
			require.Equal(t, tc.want, HostMatches(tc.host, u))
		})
	}
}
