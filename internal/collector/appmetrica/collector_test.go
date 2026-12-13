package appmetrica

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"support_bot/internal/connection"

	"github.com/stretchr/testify/require"
)

// TestFetchSendsRealToken проверяет передачу настоящего токена в запросе AppMetrica.
func TestFetchSendsRealToken(t *testing.T) {
	var got string

	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")

			_, _ = w.Write([]byte(`{}`))
		}),
	)
	defer srv.Close()

	c := NewCollector(&Config{OAuthToken: "am-secret"}, slog.Default())
	_, err := c.Fetch(t.Context(), srv.URL, nil)
	require.NoError(t, err)

	require.Equal(t, "OAuth am-secret", got)
}

type testProvider func(context.Context, connection.Kind, string) (connection.Entry, error)

func (p testProvider) Get(
	ctx context.Context,
	kind connection.Kind,
	name string,
) (connection.Entry, error) {
	return p(ctx, kind, name)
}

type testTransport func(*http.Request) (*http.Response, error)

func (t testTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	return t(req)
}

func TestRequestsReadCurrentConnection(t *testing.T) {
	t.Parallel()

	var auth []string

	provider := testProvider(func(
		_ context.Context, kind connection.Kind, name string,
	) (connection.Entry, error) {
		require.Equal(t, connection.AppMetrica, kind)
		require.Equal(t, connection.DefaultName, name)

		if len(auth) == 0 {
			return connection.Entry{
				Config: Config{OAuthToken: "report-token"},
			}, nil
		}

		return connection.Entry{
			Config: Config{OAuthToken: "applications-token"},
		}, nil
	})

	var logs bytes.Buffer

	logger := slog.New(
		slog.NewTextHandler(
			&logs,
			&slog.HandlerOptions{Level: slog.LevelDebug},
		),
	)
	collector := NewWithProvider(provider, logger)

	collector.client.Transport = testTransport(
		func(req *http.Request) (*http.Response, error) {
			auth = append(auth, req.Header.Get("Authorization"))

			body := `{}`

			if req.URL.Path == "/management/v1/applications" {
				body = `{"applications":[{"id":1,"name":"Support"}]}`
			}

			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 report-token",
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		},
	)

	_, err := collector.Fetch(
		t.Context(),
		"https://appmetrica.example/report?key=report-token",
		nil,
	)
	require.NoError(t, err)
	require.NotContains(t, logs.String(), "report-token")

	apps, err := collector.GetApplications(t.Context())
	require.NoError(t, err)
	require.Equal(t, []SupportedApplications{{AppName: "Support", ID: 1}}, apps)
	require.Equal(
		t,
		[]string{"OAuth report-token", "OAuth applications-token"},
		auth,
	)
}
