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

	collectorpkg "support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/assert"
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

func TestFetchSourceRetainsDimensionsAndMetricsOrder(t *testing.T) {
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(
				t,
				"OAuth snapshot-token",
				r.Header.Get("Authorization"),
			)
			assert.Equal(t, "private-date", r.URL.Query().Get("date1"))

			if r.URL.Path == "/csv" {
				w.Header().Set("Content-Type", "text/csv")

				_, _ = io.WriteString(w, "\xEF\xBB\xBFz,a\n")

				return
			}

			w.Header().Set("Content-Type", "application/json")

			_, _ = io.WriteString(
				w,
				`{"query":{"dimensions":["z","a"],"metrics":["y","b"]},
			"data":[{"dimensions":[{"name":"first"}],"metrics":[5.25,null]}]}`,
			)
		}),
	)
	defer srv.Close()

	var log bytes.Buffer

	logger := slog.New(
		slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}),
	)
	c := NewWithProvider(nil, logger)
	req := collectorpkg.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.AppMetrica, Name: connection.DefaultName,
			Config: Config{OAuthToken: "snapshot-token"},
		},
		CardUUID: srv.URL + "?client_id=private-client",
		Params:   map[string]string{"date1": "private-date"},
	}
	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "z", Type: table.String},
		{Name: "a", Type: table.String},
		{Name: "y", Type: table.Number},
		{Name: "b", Type: table.String},
	}, got.Columns)
	require.Equal(t, [][]any{{"first", nil, float64(5.25), nil}}, got.Rows)

	req.CardUUID = srv.URL + "/csv"
	got, err = c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "z", Type: table.String}, {Name: "a", Type: table.String},
	}, got.Columns)
	require.Empty(t, got.Rows)
	require.Contains(t, log.String(), "making request")
	require.NotContains(t, log.String(), "private-date")
	require.NotContains(t, log.String(), "private-client")
}
