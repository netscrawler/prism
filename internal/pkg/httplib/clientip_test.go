package httplib

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// TestClientIP проверяет определение IP клиента через доверенные прокси.
func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

	req.RemoteAddr = "10.0.0.1:1"
	req.Header.Set(XForwardedFor, "203.0.113.1, 10.0.0.2")

	if got := ClientIP(
		req,
		trusted,
	); got != netip.MustParseAddr(
		"203.0.113.1",
	) {
		t.Fatalf("ip=%v", got)
	}
}

// TestClientIPContract проверяет выбор IP клиента с учётом доверенных прокси.
func TestClientIPContract(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}

	for _, tt := range []struct {
		// name — название проверяемого сценария.
		name string
		// remote — адрес непосредственного HTTP-клиента.
		remote string
		// forwarded — значение заголовка X-Forwarded-For.
		forwarded string
		// want — ожидаемый результат сценария.
		want string
	}{
		{"no headers", "203.0.113.5:1000", "", "203.0.113.5"},
		{"untrusted ignores xff", "203.0.113.5:1000", "6.6.6.6", "203.0.113.5"},
		{"trusted chain", "10.0.0.1:1000", "1.2.3.4, 10.0.0.2", "1.2.3.4"},
		{"spoofed left", "10.0.0.1:1000", "9.9.9.9, 1.2.3.4", "1.2.3.4"},
		{"ipv6", "10.0.0.1:1000", "2001:db8::1", "2001:db8::1"},
		{"malformed stops", "10.0.0.1:1000", "1.2.3.4, unknown, 10.0.0.2", "10.0.0.2"},
		{"all trusted", "10.0.0.1:1000", "10.0.0.9, 10.0.0.2", "10.0.0.9"},
		{"mapped remote", "[::ffff:10.0.0.1]:1234", "1.2.3.4", "1.2.3.4"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

			r.RemoteAddr = tt.remote

			if tt.forwarded != "" {
				r.Header.Set(XForwardedFor, tt.forwarded)
			}

			if got := ClientIP(
				r,
				trusted,
			); got != netip.MustParseAddr(
				tt.want,
			) {
				t.Fatalf("got %v want %s", got, tt.want)
			}
		})
	}

	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

	r.RemoteAddr = "10.0.0.1:1000"
	r.Header.Set(Forwarded, "for=6.6.6.6")
	r.Header.Set(XForwardedFor, "1.2.3.4")

	if got := ClientIP(r, trusted); got != netip.MustParseAddr("1.2.3.4") {
		t.Fatalf("Forwarded must be ignored, got %v", got)
	}
}
