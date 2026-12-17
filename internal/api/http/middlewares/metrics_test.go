package middlewares

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"support_bot/internal/metrics"
	"support_bot/internal/pkg/httplib"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"
)

// TestMW_Metrics_CountsByRoutePatternAndStatus проверяет метки маршрута и статуса в счётчике HTTP-запросов.
func TestMW_Metrics_CountsByRoutePatternAndStatus(t *testing.T) {
	mw := NewMiddleware(slog.New(slog.DiscardHandler), 0)

	router := httplib.NewRouter()
	router.Use(mw.Metrics)
	router.Get("/report/{id}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	router.Get("/fail", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	ok := metrics.HTTPRequests.WithLabelValues("GET /report/{id}", "200")
	fail := metrics.HTTPRequests.WithLabelValues("GET /fail", "500")
	okBefore, failBefore := testutil.ToFloat64(ok), testutil.ToFloat64(fail)

	for _, path := range []string{"/report/42", "/fail"} {
		router.Mux().ServeHTTP(
			httptest.NewRecorder(),
			httptest.NewRequest(http.MethodGet, path, http.NoBody),
		)
	}

	if got := testutil.ToFloat64(ok) - okBefore; got != 1 {
		t.Errorf("200 delta = %v, want 1", got)
	}

	if got := testutil.ToFloat64(fail) - failBefore; got != 1 {
		t.Errorf("500 delta = %v, want 1", got)
	}
}

// TestLKMetricsDownload проверяет метку шаблона и замер до начала передачи файла.
func TestLKMetricsDownload(t *testing.T) {
	const route = "/api/v1/lk/runs/{id}/artifacts/{artifact_id}"

	mw := NewMiddleware(slog.New(slog.DiscardHandler), 0)
	router := httplib.NewRouter()
	router.Use(mw.Metrics)
	router.Get(route, func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(time.Second)
		w.Header().Set("Content-Disposition", "attachment")
		w.WriteHeader(http.StatusOK)
		time.Sleep(10 * time.Second)

		_, _ = w.Write([]byte("file"))
	})

	count := metrics.HTTPRequests.WithLabelValues(route, "200")
	duration, ok := metrics.HTTPRequestDuration.WithLabelValues(route).(prometheus.Metric)
	require.True(t, ok)

	beforeCount := testutil.ToFloat64(count)
	before := new(dto.Metric)
	require.NoError(t, duration.Write(before))

	synctest.Test(t, func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(
			http.MethodGet,
			"/api/v1/lk/runs/a/artifacts/b",
			http.NoBody,
		)
		router.Mux().ServeHTTP(rec, req)
		require.Equal(t, "file", rec.Body.String())
	})

	after := new(dto.Metric)
	require.NoError(t, duration.Write(after))
	require.InDelta(t, beforeCount+1, testutil.ToFloat64(count), 0)

	first, last := before.GetHistogram(), after.GetHistogram()
	require.Equal(t, first.GetSampleCount()+1, last.GetSampleCount())
	require.InDelta(t, 1, last.GetSampleSum()-first.GetSampleSum(), 0)
}

func TestLKMetricsParameterOptions(t *testing.T) {
	const route = "/api/v1/lk/reports/{id}/params/{name}/options"

	for _, tc := range []struct {
		name        string
		disposition string
		wantSeconds float64
	}{
		{name: "inline", disposition: "inline", wantSeconds: 1},
		{name: "regular JSON", wantSeconds: 11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mw := NewMiddleware(slog.New(slog.DiscardHandler), 0)
			handler := http.HandlerFunc(
				func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")

					if tc.disposition != "" {
						w.Header().Set("Content-Disposition", tc.disposition)
					}

					time.Sleep(time.Second)

					_, _ = w.Write([]byte("{"))

					time.Sleep(10 * time.Second)

					_, _ = w.Write([]byte("}"))
				},
			)
			h := mw.Metrics(handler)

			duration, ok := metrics.HTTPRequestDuration.WithLabelValues(route).(prometheus.Metric)
			require.True(t, ok)

			before := new(dto.Metric)
			require.NoError(t, duration.Write(before))

			synctest.Test(t, func(t *testing.T) {
				req := httptest.NewRequest(
					http.MethodGet,
					"/api/v1/lk/reports/a/params/b/options",
					http.NoBody,
				)

				req.Pattern = "GET " + route

				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				require.Equal(t, "{}", rec.Body.String())
			})

			after := new(dto.Metric)
			require.NoError(t, duration.Write(after))

			first, last := before.GetHistogram(), after.GetHistogram()
			require.Equal(t, first.GetSampleCount()+1, last.GetSampleCount())
			require.InDelta(
				t,
				tc.wantSeconds,
				last.GetSampleSum()-first.GetSampleSum(),
				0,
			)
		})
	}
}
