package tests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/collector/postgres"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"
	"prism/internal/generator"
	"prism/internal/models"
	"prism/internal/orchestrator"
	"prism/internal/pipeline"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	previewTestDSN   = "postgres://fixture-user:fixture-password@example.test/preview"
	previewTestToken = "synthetic-preview-token"
)

func TestPostgresPreviewAdmissionAndArtifact(t *testing.T) {
	fixture, snapshots := newPreviewFixture(t)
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
	url := accepted.Header().Get(httplib.Location)

	replay := postTestPreview(fixture, owner, key, body)
	require.Equal(t, http.StatusAccepted, replay.Code, replay.Body.String())
	require.Equal(t, runID, acceptedRunID(t, replay))
	require.Equal(t, url, replay.Header().Get(httplib.Location))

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

	branch := strings.Replace(
		body,
		`"mode":"preview"`,
		`"mode":"preview","scope":"branch"`,
		1,
	)
	conflict := postTestPreview(fixture, owner, key, branch)
	require.Equal(t, http.StatusConflict, conflict.Code, conflict.Body.String())
	require.Contains(t, conflict.Body.String(), "idempotency_conflict")

	preview := checkPreviewArtifact(
		t,
		fixture,
		snapshots,
		owner,
		other,
		accepted,
		"target",
	)
	require.Nil(t, preview.Sample)
	require.Len(t, preview.Tables, 3)
	require.Equal(t, "pg", preview.Tables[0].InputNodeID)
	require.Equal(t, "web", preview.Tables[1].InputNodeID)
	require.Empty(t, preview.Tables[2].InputNodeID)
	require.Contains(t, preview.Tables[2].Rows, []any{"explicit-value"})
}

func newPreviewFixture(t *testing.T) (*webRunFixture, store.RunSnapshots) {
	t.Helper()

	return newPreviewWithDSN(t, previewTestDSN)
}

func newPreviewWithDSN(
	t *testing.T,
	dsn secret.String,
) (*webRunFixture, store.RunSnapshots) {
	t.Helper()

	var snapshots store.RunSnapshots

	fixture := newWebRunFixtureWithSnapshots(
		t,
		2,
		func(pool *pgxpool.Pool) store.RunSnapshots {
			snapshots = previewTestSnapshots(t, pool, dsn)

			return snapshots
		},
	)

	return fixture, snapshots
}

type previewArtifact struct {
	pipeline.PreviewResult

	Sample *struct {
		RowCount  int       `json:"row_count"`
		Truncated bool      `json:"truncated"`
		ExpiresAt time.Time `json:"expires_at"`
	} `json:"sample"`
}

func checkPreviewArtifact(
	t *testing.T,
	fixture *webRunFixture,
	snapshots store.RunSnapshots,
	owner, other string,
	accepted *httptest.ResponseRecorder,
	target string,
) previewArtifact {
	t.Helper()

	runID := acceptedRunID(t, accepted)
	url := accepted.Header().Get(httplib.Location)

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
	require.Equal(
		t,
		"application/json",
		result.Header().Get(httplib.ContentType),
	)

	var preview previewArtifact

	require.NoError(t, json.Unmarshal(result.Body.Bytes(), &preview))
	require.Contains(t, result.Body.String(), "source-row")
	require.NotContains(t, result.Body.String(), previewTestToken)
	require.NotContains(t, result.Body.String(), previewTestDSN)
	require.NotContains(t, result.Body.String(), "fixture-password")
	require.NotContains(t, result.Body.String(), "_params")

	journal := readTestPreview(fixture, owner, url)
	require.Equal(t, http.StatusOK, journal.Code, journal.Body.String())
	require.Contains(t, journal.Body.String(), download)

	wantNode := `"preview_node":"` + target + `"`
	require.Contains(t, journal.Body.String(), wantNode)
	require.Contains(
		t,
		readTestPreview(fixture, owner, "/api/v1/runs").Body.String(),
		wantNode,
	)
	readArtifact(t, fixture, other, download, http.StatusNotFound, "not_found")

	foreign := readTestPreview(fixture, other, url)
	require.Equal(t, http.StatusNotFound, foreign.Code, foreign.Body.String())

	foreignList := readTestPreview(
		fixture,
		other,
		"/api/v1/runs?type=preview",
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

	return preview
}

func postTestPreview(
	f *webRunFixture,
	token, key, body string,
) *httptest.ResponseRecorder {
	r := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/runs/preview",
		strings.NewReader(body),
	)
	r.Header.Set(httplib.Authorization, "Bearer "+token)
	r.Header.Set(httplib.ContentType, "application/json")
	r.Header.Set(httplib.IdempotencyKey, key)

	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)

	return w
}

func readTestPreview(
	f *webRunFixture,
	token, url string,
) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, url, http.NoBody)
	r.Header.Set(httplib.Authorization, "Bearer "+token)

	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)

	return w
}

func previewTestSnapshots(
	t *testing.T,
	pool *pgxpool.Pool,
	dsn secret.String,
) store.RunSnapshots {
	t.Helper()

	ctx := t.Context()
	q := sqlcgen.New(pool)
	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	connections := connection.NewStore(q, cipher)
	owner := uuid.New()

	_, err = pool.Exec(
		ctx,
		`insert into accounts(id,login,display_name,source,role,password_hash)
        values ($1,'source-owner','test','local','admin','unused')`,
		owner,
	)
	require.NoError(t, err)

	actor := connection.Actor{ID: pg(owner), Login: "source-owner"}

	_, err = connections.Insert(
		ctx,
		connection.Postgres,
		"pg",
		connection.PostgresConfig{DSN: dsn},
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

	_, err = connections.Insert(
		ctx,
		connection.Grafana,
		"alerts",
		connection.GrafanaConfig{
			URL:   "https://example.test",
			Token: previewTestToken,
		},
		actor,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"update source_access set everyone_mask=2 where owner_id=$1",
		owner,
	)
	require.NoError(t, err)

	provider, err := connection.NewProvider(ctx, q, cipher)
	require.NoError(t, err)

	return store.RunSnapshots{Connections: provider}
}

func startTestPreviewExecutor(
	t *testing.T,
	f *webRunFixture,
	snapshots store.RunSnapshots,
) {
	t.Helper()

	startPreviewWithSource(
		t,
		f,
		snapshots,
		previewSource{value: previewTestDSN, extra: "fixture-password"},
	)
}

func startPreviewWithSource(
	t *testing.T,
	f *webRunFixture,
	snapshots store.RunSnapshots,
	pg collector.SourceFetcher,
) {
	t.Helper()

	log := slog.New(slog.DiscardHandler)
	graph, err := pipeline.New(
		pipeline.Config{Workdir: t.TempDir(), Log: log},
		map[string]collector.SourceFetcher{
			"src.grafana_alerts": previewSource{value: previewTestToken},
			"src.postgres":       pg,
			"src.http":           previewSource{value: previewTestToken},
		},
	)
	require.NoError(t, err)

	gen := &generator.Generator{Runner: graph}
	o := orchestrator.New(nil, nil, gen, nil, previewRecorder{}, log)
	o.SetArtifactStorage(f.artifacts, 24*time.Hour, 1<<20)

	q := sqlcgen.New(f.pool)
	prepare := o.PrepareQueuedRun(
		func(ctx context.Context, tx *sqlcgen.Queries, run sqlcgen.Run) (runqueue.PreparedRun, error) {
			return snapshots.Load(ctx, tx, run, service.AuthorizeRunAuthor)
		},
		func(ctx context.Context, row sqlcgen.Run, chat *int64) error {
			return service.AuthorizeRun(ctx, q, row, chat)
		},
	)

	executor := runqueue.NewExecutor(
		f.queue,
		f.pool.Config().ConnConfig,
		time.Second,
		log,
	)
	executor.SetArtifactStorage(f.artifacts, 24*time.Hour)
	require.NoError(t, executor.Start(t.Context(), prepare, nil))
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

func TestF18BranchPreview(t *testing.T) {
	fixture, snapshots := newPreviewFixture(t)
	_, owner := fixture.account(t, auth.RoleEditor)
	_, other := fixture.account(t, auth.RoleAdmin)
	_, viewer := fixture.account(t, auth.RoleViewer)

	const (
		key    = "branch-preview-key"
		source = `{"id":"pg","component":"src.postgres","connection":"pg","properties":{"query":"SELECT 1"}}`
		draft  = `{
		"schema_version":2,"name":"","title":"",
		"parameters":[
			{"name":"amount","type":"integer","required":true,"minimum":1,
			 "options_from":{"node":"unfinished","field":"amount"}},
			{"name":"label","type":"string","default":"test",
			 "options_from":{"node":"unfinished","field":"label"}}
		],
		"nodes":[
			{"id":"unfinished","component":"src.http","properties":null},
			` + source + `
		]}`
		body = `{"mode":"preview","scope":"branch","node_id":"pg","params":{"amount":2},"dsl":` + draft + `}`
	)

	strict := strings.Replace(body, `"scope":"branch",`, "", 1)

	post := func(token, requestKey, input string, status int) *httptest.ResponseRecorder {
		t.Helper()

		response := postTestPreview(fixture, token, requestKey, input)
		require.Equal(t, status, response.Code, response.Body.String())

		return response
	}

	post(viewer, key, body, http.StatusForbidden)
	post(
		owner,
		key,
		body+strings.Repeat(" ", 4096),
		http.StatusRequestEntityTooLarge,
	)

	for _, scope := range []string{`"full"`, `""`, `null`} {
		post(
			owner,
			key,
			strings.Replace(body, `"branch"`, scope, 1),
			http.StatusBadRequest,
		)
	}

	post(owner, key, strict, http.StatusUnprocessableEntity)

	extra := strings.Replace(
		body,
		`"schema_version":2`,
		`"schema_version":2,"node_id":"pg"`,
		1,
	)
	invalidDSL := post(owner, key, extra, http.StatusUnprocessableEntity)
	require.Contains(t, invalidDSL.Body.String(), `"path":"/dsl/node_id"`)

	missing := strings.Replace(body, `"node_id":"pg"`, `"node_id":"absent"`, 1)
	invalidTarget := post(owner, key, missing, http.StatusUnprocessableEntity)
	require.Contains(t, invalidTarget.Body.String(), `"path":"/node_id"`)

	writes := newReportWriteFixture(t)
	for _, path := range []string{reportWritePath + "/validate", reportWritePath} {
		writes.call(
			t,
			http.MethodPost,
			path,
			`{"dsl":`+draft+`}`,
			"",
			http.StatusUnprocessableEntity,
		)
	}

	for _, value := range []string{`{}`, `{"amount":false}`, `{"amount":0}`} {
		invalid := strings.Replace(body, `{"amount":2}`, value, 1)
		bad := post(owner, key, invalid, http.StatusUnprocessableEntity)
		require.Contains(t, bad.Body.String(), "/params/amount")
	}

	const target = `{"id":"target","component":"xf.sql","inputs":["pg"],"properties":{"sql":"SELECT * FROM pg"}}`

	ancestor := strings.Replace(body, `"node_id":"pg"`, `"node_id":"target"`, 1)

	ancestor = strings.Replace(ancestor, source, source+","+target, 1)

	cycle := strings.Replace(
		ancestor,
		`"inputs":["pg"]`,
		`"inputs":["target"]`,
		1,
	)
	bad := post(owner, key, cycle, http.StatusUnprocessableEntity)
	require.Contains(t, bad.Body.String(), "/dsl/nodes/2/inputs")
	require.Contains(t, bad.Body.String(), `"code":"cycle"`)

	duplicate := strings.Replace(body, `"id":"unfinished"`, `"id":"pg"`, 1)

	bad = post(owner, key, duplicate, http.StatusUnprocessableEntity)
	require.Contains(t, bad.Body.String(), "/dsl/nodes/1/id")

	forbidden := strings.Replace(
		ancestor,
		`"connection":"pg"`,
		`"connection":"web"`,
		1,
	)

	bad = post(owner, key, forbidden, http.StatusUnprocessableEntity)
	require.Contains(t, bad.Body.String(), "/dsl/nodes/1/connection")
	require.Contains(t, bad.Body.String(), "connection_kind_mismatch")

	accepted := post(owner, key, body, http.StatusAccepted)
	runID := acceptedRunID(t, accepted)
	replay := post(owner, key, body, http.StatusAccepted)
	require.Equal(t, runID, acceptedRunID(t, replay))

	changed := strings.Replace(body, `"properties":null`, `"properties":{}`, 1)
	for _, input := range []string{strict, changed} {
		conflict := post(owner, key, input, http.StatusConflict)
		require.Contains(t, conflict.Body.String(), "idempotency_conflict")
	}

	const full = `{"mode":"preview","node_id":"pg","dsl":{
		"schema_version":2,"name":"preview","title":"Preview","evaluation":"false",
		"nodes":[` + source + `,
			{"id":"out","component":"snk.report","inputs":["pg"],"properties":{
				"title":"Preview","formats":["html"],"layout":{"page":{"orientation":"portrait"},
				"rows":[{"blocks":[{"id":"sample","type":"table","w":12,"table":"pg"}]}]}}}
		]}}`

	self := strings.NewReplacer(
		`"node_id":"pg"`,
		`"node_id":"out","scope":"branch"`,
		`"name":"preview"`,
		`"name":"sales"`,
		`"table":"pg"`,
		`"table":"pg","on_click":{"action":"open_report","report":"sales","params":{"amount":"value"}}`,
	).Replace(full)

	bad = post(
		owner,
		"branch-preview-self-link",
		self,
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, bad.Body.String(), "same_report")

	busy := post(owner, "full-preview-while-busy", full, http.StatusConflict)
	require.Contains(t, busy.Body.String(), "run_in_progress")

	var snapshot runqueue.Snapshot

	require.NoError(t, fixture.pool.QueryRow(t.Context(),
		"select snapshot from runs where id=$1", runID,
	).Scan(&snapshot))
	require.NotContains(t, string(snapshot.DSL), "src.http")
	require.Len(t, snapshot.Connections, 1)
	require.Equal(t, "pg", snapshot.Connections[0].Name)
	require.JSONEq(
		t,
		`{"values":{"amount":2,"label":"test"},"sources":{"amount":"request","label":"default"}}`,
		string(snapshot.Params),
	)

	preview := checkPreviewArtifact(
		t,
		fixture,
		snapshots,
		owner,
		other,
		accepted,
		"pg",
	)
	require.Len(t, preview.Tables, 1)
	require.Equal(t, "pg", preview.Tables[0].Name)
}

// TestPostgresQueryPreview проверяет запрос черновика на настоящем PostgreSQL.
func TestPostgresQueryPreview(t *testing.T) {
	dsn := secret.String(os.Getenv("PRISM_TEST_DATABASE_URL"))
	f, snapshots := newPreviewWithDSN(t, dsn)
	_, owner := f.account(t, auth.RoleEditor)
	_, other := f.account(t, auth.RoleAdmin)
	pg := postgres.New()
	t.Cleanup(pg.Close)
	startPreviewWithSource(t, f, snapshots, pg)

	const body = `{"mode":"preview","scope":"branch","node_id":"pg","dsl":{"schema_version":2,"nodes":[
        {"id":"pg","component":"src.postgres","connection":"pg","properties":{"query":"QUERY"}},
        {"id":"unused","component":"src.postgres","connection":"pg","properties":{"query":"SELECT 1/0"}}
    ]}}`

	for _, tc := range []struct {
		key, query string
		rows       [][]any
		code       string
	}{
		{"query-preview-one", "SELECT 1 AS value", [][]any{{float64(1)}}, ""},
		{"query-preview-two", "SELECT 2 AS value", [][]any{{float64(2)}}, ""},
		{"query-preview-empty", "SELECT 1 AS value WHERE false", [][]any{}, ""},
		{"query-preview-syntax", "BROKEN_TOKEN 'private-param'", nil, "postgres_syntax_error"},
		{"query-preview-invalid", "SELECT 'private-param'::int", nil, "run_failed"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			input := strings.Replace(body, "QUERY", tc.query, 1)
			reply := postTestPreview(f, owner, tc.key, input)
			require.Equal(
				t,
				http.StatusAccepted,
				reply.Code,
				reply.Body.String(),
			)

			id := acceptedRunID(t, reply)
			url := reply.Header().Get(httplib.Location)

			var journal string

			require.Eventually(t, func() bool {
				journal = readTestPreview(f, owner, url).Body.String()

				return strings.Contains(journal, `"state":"succeeded"`) ||
					strings.Contains(journal, `"state":"failed"`)
			}, 8*time.Second, 25*time.Millisecond)

			foreign := readTestPreview(f, other, url)
			require.Equal(t, http.StatusNotFound, foreign.Code)
			require.NotContains(t, journal, "BROKEN_TOKEN")
			require.NotContains(t, journal, "private-param")
			require.NotContains(t, journal, "SQLSTATE")

			if tc.code != "" {
				require.Contains(t, journal, `"code":"`+tc.code+`"`)
				require.Contains(t, journal, `"artifacts":[]`)

				if tc.code == "postgres_syntax_error" {
					require.Contains(
						t,
						journal,
						`"message":"PostgreSQL syntax error"`,
					)
				}

				return
			}

			download := url + "/artifacts/" + id.String()
			result := readArtifact(t, f, owner, download, http.StatusOK, "")

			var preview pipeline.PreviewResult

			require.NoError(t, json.Unmarshal(result.Body.Bytes(), &preview))
			require.Equal(t, []pipeline.TablePreview{
				{
					Name: "pg",
					Columns: []table.Column{
						{Name: "value", Type: table.Integer},
					},
					Rows:     tc.rows,
					RowCount: len(tc.rows),
				},
			}, preview.Tables)
		})
	}

	var effects int

	require.NoError(t, f.pool.QueryRow(t.Context(), `
   select (select count(*) from report_versions) + (select count(*) from delivery_intents)
  `).Scan(&effects))
	require.Zero(t, effects)
}

func TestPreviewNodeOutcomes(t *testing.T) {
	f, snapshots := newPreviewFixture(t)
	_, owner := f.account(t, auth.RoleEditor)
	startTestPreviewExecutor(t, f, snapshots)

	const body = `{"mode":"preview","scope":"branch","node_id":"check","dsl":{"schema_version":2,"nodes":[
		{"id":"stage_data","component":"src.postgres","connection":"pg","properties":{"query":"SELECT 1"}},
		{"id":"summary","component":"xf.sql","inputs":["stage_data"],"properties":{"sql":"QUERY"}},
		{"id":"check","component":"qa.assert","inputs":["summary"],"properties":{"sql":"SELECT OK AS ok, 'private-row' AS message FROM summary","on_fail":"MODE"}}
	]}}`

	for _, tc := range []struct{ name, query, ok, mode, state, nodeState, code, column string }{
		{"passed", "SELECT count(*) AS total FROM stage_data", "true", "fail", "succeeded", "succeeded", "", ""},
		{"warn", "SELECT count(*) AS total FROM stage_data", "false", "warn", "succeeded", "warned", "assertion_failed", ""},
		{"fail", "SELECT count(*) AS total FROM stage_data", "false", "fail", "failed", "failed", "assertion_failed", ""},
		{"ancestor", "SELECT nonexistent FROM stage_data", "true", "fail", "failed", "failed", "sql_failed", "nonexistent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.NewReplacer("QUERY", tc.query, "OK", tc.ok, "MODE", tc.mode).
				Replace(body)
			reply := postTestPreview(
				f,
				owner,
				"preview-outcome-"+tc.name,
				input,
			)
			require.Equal(
				t,
				http.StatusAccepted,
				reply.Code,
				reply.Body.String(),
			)

			var (
				run struct {
					State string                    `json:"state"`
					Nodes []models.RunNodeTelemetry `json:"nodes"`
				}
				raw string
			)

			require.Eventually(t, func() bool {
				raw = readTestPreview(
					f,
					owner,
					reply.Header().Get(httplib.Location),
				).Body.String()

				return json.Unmarshal([]byte(raw), &run) == nil &&
					run.State == tc.state
			}, 8*time.Second, 25*time.Millisecond)

			for _, marker := range []string{"private-row", previewTestDSN, "Binder Error", "SELECT "} {
				require.NotContains(t, raw, marker)
			}

			id := "check"
			if tc.column != "" {
				id = "summary"
			}

			for _, node := range run.Nodes {
				if node.NodeID != id {
					continue
				}

				require.Equal(t, tc.nodeState, node.State)
				require.Equal(t, tc.code, node.Code)
				require.Equal(t, tc.column, node.MissingColumn)

				return
			}

			t.Fatalf("Нет результата узла %s", id)
		})
	}
}

func TestPostgresSourceSample(t *testing.T) {
	fixture, snapshots := newPreviewFixture(t)
	_, owner := fixture.account(t, auth.RoleEditor)
	_, other := fixture.account(t, auth.RoleAdmin)
	_, viewer := fixture.account(t, auth.RoleViewer)

	const (
		key    = "source-sample-key"
		draft  = "31284a41-86fb-47d7-afcd-d7192bfb88c3"
		sample = `"sample":"auto","sample_draft_id":"` + draft + `",`
		source = `{"id":"alerts","component":"src.grafana_alerts","connection":"alerts","properties":{"query":"rules"}}`
		body   = `{"mode":"preview","scope":"branch",` + sample + `"node_id":"alerts","dsl":{"schema_version":2,"nodes":[` + source + `]}}`
	)

	post := func(token, input string, status int) *httptest.ResponseRecorder {
		t.Helper()

		response := postTestPreview(fixture, token, key, input)
		require.Equal(t, status, response.Code, response.Body.String())

		return response
	}
	post(viewer, body, http.StatusForbidden)

	for _, change := range []string{`"sample":"auto",`, `"sample_draft_id":"` + draft + `",`, strings.Replace(sample, "auto", "unknown", 1)} {
		post(
			owner,
			strings.Replace(body, sample, change, 1),
			http.StatusBadRequest,
		)
	}

	post(
		owner,
		strings.Replace(body, `"scope":"branch",`, "", 1),
		http.StatusBadRequest,
	)

	for _, invalid := range []string{
		`{"id":"alerts","component":"src.postgres","connection":"pg","properties":{"query":"SELECT 1"}}`,
		`{"id":"alerts","component":"src.zabbix","connection":"zbx","properties":{"query":"{\"method\":\"item.delete\"}"}}`,
		strings.Replace(source, `"query":"rules"`, "", 1),
	} {
		post(
			owner,
			strings.Replace(body, source, invalid, 1),
			http.StatusUnprocessableEntity,
		)
	}

	accepted := post(owner, body, http.StatusAccepted)
	replay := post(owner, body, http.StatusAccepted)
	require.Equal(t, acceptedRunID(t, accepted), acceptedRunID(t, replay))

	for _, changed := range []string{strings.Replace(body, "auto", "manual", 1), strings.Replace(body, draft, uuid.NewString(), 1)} {
		conflict := post(owner, changed, http.StatusConflict)
		require.Contains(t, conflict.Body.String(), "idempotency_conflict")
	}

	result := checkPreviewArtifact(
		t,
		fixture,
		snapshots,
		owner,
		other,
		accepted,
		"alerts",
	)
	require.NotNil(t, result.Sample)
	require.Equal(t, 3, result.Sample.RowCount)
	require.False(t, result.Sample.Truncated)
	require.WithinDuration(
		t,
		time.Now().Add(5*time.Minute),
		result.Sample.ExpiresAt,
		10*time.Second,
	)
}
