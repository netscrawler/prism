package pipeline_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/collector/httpcoll"
	"support_bot/internal/dsl"
	"support_bot/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestRunCancellationClosesHTTPSourceRequest(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	disconnected := make(chan struct{})

	var requests atomic.Int32

	server := httptest.NewServer(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			first := requests.Add(1) == 1
			if first {
				close(started)
			}

			<-r.Context().Done()

			if first {
				close(disconnected)
			}
		}),
	)
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
	})

	runner := runner(t, pipeline.Config{}, map[string]collector.SourceFetcher{
		"src.http": httpcoll.New(nil),
	})
	source := httpSource("blocked", "rows")
	raw, err := json.Marshal(map[string]string{"card_uuid": server.URL})
	require.NoError(t, err)

	source.Properties = raw

	snapshot := pipeline.Snapshot{
		DSL: dsl.Report{Nodes: []dsl.Node{source, sink("blocked")}},
	}
	wait, stop := context.WithTimeout(t.Context(), 5*time.Second)

	defer stop()

	runCtx, cancel := context.WithCancel(wait)
	defer cancel()

	finished := make(chan error, 1)
	go func() {
		_, err := runner.Run(runCtx, snapshot)
		finished <- err
	}()

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("run completed before sending the request: %v", err)
	case <-wait.Done():
		t.Fatal("HTTP source did not start")
	}

	cancel()

	select {
	case err := <-finished:
		require.ErrorIs(t, err, context.Canceled)
	case <-wait.Done():
		t.Fatal("graph did not exit after cancellation")
	}

	select {
	case <-disconnected:
	case <-wait.Done():
		t.Fatal("HTTP server did not observe the disconnected client")
	}

	require.EqualValues(t, 1, requests.Load())
}
