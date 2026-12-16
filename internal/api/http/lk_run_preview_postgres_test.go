package http

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/export/table"
	"support_bot/internal/generator"
	"support_bot/internal/models"
	"support_bot/internal/orchestrator"
	"support_bot/internal/pipeline"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
	"support_bot/internal/store"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	previewTestDSN   = "postgres://fixture-user:fixture-password@example.test/preview"
	previewTestToken = "synthetic-preview-token"
)

func TestPostgresLKPreviewAdmissionAndArtifact(t *testing.T) {
	var snapshots store.RunSnapshots

	fixture := newLKRunFixtureWithSnapshots(
		t,
		2,
		func(pool *pgxpool.Pool) store.RunSnapshots {
			snapshots = previewTestSnapshots(t, pool)

			return snapshots
		},
	)
	_, owner := fixture.account(t, auth.RoleEditor)
	_, other := fixture.account(t, auth.RoleAdmin)
	_, viewer := fixture.account(t, auth.RoleViewer)

	const key = "preview-admission-key"

	dsl := `{
	  "schema_version":2, "name":"preview", "title":"Preview", "evaluation":"false",
	  "parameters":[{"name":"amount","type":"integer","required":true},{"name":"label","type":"string","required":true}],
	  "nodes":[
	    {"id":"pg","component":"src.postgres","connection":"pg","properties":{"query":"SELECT 1"}},
	    {"id":"web","component":"src.http","connection":"web","properties":{}},
	    {"id":"target","component":"xf.sql","inputs":["pg","web"],"properties":{"sql":"SELECT label FROM _params"}},
	    {"id":"out","component":"snk.report","inputs":["target"],"properties":{
	      "title":"Preview", "formats":["html"], "layout":{"page":{"orientation":"portrait"},"rows":[
	        {"blocks":[{"id":"sample","type":"table","w":12,"table":"target"}]}
	      ]}}}
	  ]
	}`
	body := `{"mode":"preview","node_id":"target","dsl":` + dsl + `,"params":{"amount":2,"label":"explicit-value"}}`

	invalid := strings.Replace(
		body,
		`"amount":2,"label":"explicit-value"`,
		`"amount":false,"label":2`,
		1,
	)
	bad := postTestPreview(fixture, owner, key, invalid)
	require.Equal(
		t,
		http.StatusUnprocessableEntity,
		bad.Code,
		bad.Body.String(),
	)
	require.Contains(t, bad.Body.String(), "/params/amount")
	require.Contains(t, bad.Body.String(), "/params/label")

	forbidden := postTestPreview(fixture, viewer, key, body)
	require.Equal(
		t,
		http.StatusForbidden,
		forbidden.Code,
		forbidden.Body.String(),
	)

	accepted := postTestPreview(fixture, owner, key, body)
	require.Equal(t, http.StatusAccepted, accepted.Code, accepted.Body.String())

	runID := acceptedRunID(t, accepted)
	url := accepted.Header().Get("Location")

	replay := postTestPreview(fixture, owner, key, body)
	require.Equal(t, http.StatusAccepted, replay.Code, replay.Body.String())
	require.Equal(t, runID, acceptedRunID(t, replay))
	require.Equal(t, url, replay.Header().Get("Location"))

	changed := postTestPreview(
		fixture,
		owner,
		key,
		strings.Replace(body, `"target"`, `"out"`, 1),
	)
	require.Equal(t, http.StatusConflict, changed.Code, changed.Body.String())
	require.Contains(t, changed.Body.String(), "idempotency_conflict")

	busy := postTestPreview(fixture, owner, "different-preview-key", body)
	require.Equal(t, http.StatusConflict, busy.Code, busy.Body.String())
	require.Contains(t, busy.Body.String(), "run_in_progress")

	var (
		raw      []byte
		noReport bool
		audits   int
	)

	require.NoError(t, fixture.pool.QueryRow(t.Context(), `
		select snapshot, report_id is null,
		       (select count(*) from audit_events where action = 'preview' and result = 'success'
		         and details = '{}'::jsonb and object_key = runs.id::text)
		from runs where id = $1
	`, runID).Scan(&raw, &noReport, &audits))
	require.True(t, noReport)
	require.Equal(t, 1, audits)
	require.NotContains(t, string(raw), previewTestToken)
	require.NotContains(t, string(raw), previewTestDSN)

	startTestPreviewExecutor(t, fixture, snapshots)

	download := url + "/artifacts/" + runID.String()
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		response := readTestPreview(fixture, owner, download)
		assert.Equal(c, http.StatusOK, response.Code, response.Body.String())
		assert.Contains(
			c,
			readTestPreview(fixture, owner, url).Body.String(),
			`"state":"succeeded"`,
		)
	}, 8*time.Second, 25*time.Millisecond)

	result := readArtifact(t, fixture, owner, download, http.StatusOK, "")
	require.Equal(t, "application/json", result.Header().Get("Content-Type"))

	var preview pipeline.PreviewResult

	require.NoError(t, json.Unmarshal(result.Body.Bytes(), &preview))
	require.Len(t, preview.Tables, 3)
	require.Contains(t, result.Body.String(), "explicit-value")
	require.Contains(t, result.Body.String(), "source-row")
	require.NotContains(t, result.Body.String(), previewTestToken)
	require.NotContains(t, result.Body.String(), previewTestDSN)
	require.NotContains(t, result.Body.String(), "fixture-password")
	require.NotContains(t, result.Body.String(), "_params")

	journal := readTestPreview(fixture, owner, url)
	require.Equal(t, http.StatusOK, journal.Code, journal.Body.String())
	require.Contains(t, journal.Body.String(), download)
	readArtifact(t, fixture, other, download, http.StatusNotFound, "not_found")

	foreign := readTestPreview(fixture, other, url)
	require.Equal(t, http.StatusNotFound, foreign.Code, foreign.Body.String())

	foreignList := readTestPreview(
		fixture,
		other,
		"/api/v1/lk/runs?type=preview",
	)
	require.Equal(t, http.StatusOK, foreignList.Code, foreignList.Body.String())
	require.NotContains(t, foreignList.Body.String(), runID.String())

	var ttl time.Duration

	require.NoError(t, fixture.pool.QueryRow(t.Context(), `
		select extract(epoch from (a.expires_at - r.finished_at))::bigint
		from artifacts a join runs r on r.id = a.run_id where r.id = $1
	`, runID).Scan(&ttl))
	require.Equal(t, time.Hour/time.Second, ttl)

	execArtifactSQL(
		t,
		fixture,
		"update runs set finished_at = now() - interval '1 hour' where id = $1",
		runID,
	)
	execArtifactSQL(
		t,
		fixture,
		"update artifacts set expires_at = now() where run_id = $1",
		runID,
	)

	_, err := fixture.artifacts.Cleanup(t.Context())
	require.NoError(t, err)
	readArtifact(t, fixture, owner, download, http.StatusGone, "result_expired")
	readArtifact(t, fixture, other, download, http.StatusNotFound, "not_found")

	var sideEffects int

	require.NoError(t, fixture.pool.QueryRow(t.Context(), `
		select (select count(*) from dedup_state) + (select count(*) from delivery_intents)
	`).Scan(&sideEffects))
	require.Zero(t, sideEffects)
}

func postTestPreview(
	f *lkRunFixture,
	token, key, body string,
) *httptest.ResponseRecorder {
	r := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/lk/runs/preview",
		strings.NewReader(body),
	)
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", key)

	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)

	return w
}

func readTestPreview(
	f *lkRunFixture,
	token, url string,
) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, url, http.NoBody)
	r.Header.Set("Authorization", "Bearer "+token)

	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)

	return w
}

func previewTestSnapshots(t *testing.T, pool *pgxpool.Pool) store.RunSnapshots {
	t.Helper()

	ctx := t.Context()
	q := sqlcgen.New(pool)
	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	connections := connection.NewStore(q, cipher)
	actor := connection.Actor{Login: "test"}

	_, err = connections.Insert(
		ctx,
		connection.Postgres,
		"pg",
		connection.PostgresConfig{DSN: previewTestDSN},
		actor,
	)
	require.NoError(t, err)

	_, err = connections.Insert(
		ctx,
		connection.HTTP,
		"web",
		connection.HTTPConfig{
			BaseURL: "https://example.test",
			Token:   previewTestToken,
			Auth:    "bearer",
		},
		actor,
	)
	require.NoError(t, err)

	provider, err := connection.NewProvider(ctx, q, cipher)
	require.NoError(t, err)

	return store.RunSnapshots{Connections: provider}
}

func startTestPreviewExecutor(
	t *testing.T,
	f *lkRunFixture,
	snapshots store.RunSnapshots,
) {
	t.Helper()

	log := slog.New(slog.DiscardHandler)
	graph, err := pipeline.New(
		pipeline.Config{Workdir: t.TempDir(), Log: log},
		map[string]collector.SourceFetcher{
			"src.postgres": previewSource{
				value: previewTestDSN,
				extra: "fixture-password",
			},
			"src.http": previewSource{value: previewTestToken},
		},
	)
	require.NoError(t, err)

	gen := generator.New(1, log, generator.Graph{Runner: graph})
	o := orchestrator.New(nil, nil, nil, gen, nil, previewRecorder{}, log)
	o.SetArtifactStorage(f.artifacts, 24*time.Hour, 1<<20)

	q := sqlcgen.New(f.pool)
	f.queue.SetRunPreparer(o.PrepareQueuedRun(
		func(ctx context.Context, tx *sqlcgen.Queries, run sqlcgen.Run) (runqueue.PreparedRun, error) {
			return snapshots.Load(ctx, tx, run, service.AuthorizeRunAuthor)
		},
		func(ctx context.Context, row sqlcgen.Run, chat *int64) error {
			return service.AuthorizeRun(ctx, q, row, chat)
		},
	))

	executor := runqueue.NewExecutor(
		f.queue,
		f.pool.Config().ConnConfig,
		time.Second,
		log,
	)
	executor.SetArtifactStorage(f.artifacts, 24*time.Hour)
	require.NoError(t, executor.Start(t.Context(), o.HandleQueuedRun, nil))
	require.True(t, executor.Ready())

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		require.NoError(t, executor.Stop(ctx))
	})
}

type previewSource struct {
	value string
	extra string
}

func (s previewSource) FetchSource(
	context.Context,
	collector.SourceRequest,
) (*table.Table, error) {
	return &table.Table{
		Columns: []table.Column{{Name: "value", Type: table.String}},
		Rows:    [][]any{{"source-row"}, {s.value}, {s.extra}},
	}, nil
}

type previewRecorder struct{}

func (previewRecorder) Finished(context.Context, models.Run) {}

func (previewRecorder) LastSuccessHash(
	context.Context,
	string,
) (string, bool, error) {
	panic("preview accessed dedup state")
}
