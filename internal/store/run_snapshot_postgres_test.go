package store_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"prism/internal/audit"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/orchestrator"
	"prism/internal/params"
	"prism/internal/pkg/secret"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/store"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	queuedReportDSL = `{
	"schema_version": 2, "title": "Original", "uses_period": true,
	"parameters": [
		{"name":"id","type":"integer","default":9007199254740993},
		{"name":"day","type":"date","default":"2026-01-15"},
		{"name":"instant","type":"datetime","default":"2026-01-15T20:59:00Z"}
	],
	"nodes": [
		{"id":"data","component":"src.http","connection":"source","properties":{"secret":"auth"}},
		{"id":"transform","component":"xf.lua","inputs":["data"],"properties":{"script_name":"transform"}},
		{"id":"output","component":"snk.report","inputs":["transform"],"properties":{}}
	]
}`
)

func TestPostgresParameterOptionsSnapshotPinsOnlyTargetDependencies(
	t *testing.T,
) {
	t.Parallel()

	const definition = `{
		"schema_version":2, "title":"Options", "uses_period":false,
		"parameters":[
			{"name":"region","type":"string","required":true,"options_from":{"node":"options","field":"city"}},
			{"name":"limit","type":"integer","default":7}
		],
		"nodes":[
			{"id":"data","component":"src.http","connection":"source","properties":{"secret":"auth"}},
			{"id":"options","component":"xf.sql","inputs":["data"],"properties":{"sql":"SELECT city FROM data"}},
			{"id":"other","component":"src.http","connection":"missing","properties":{}},
			{"id":"dashboard","component":"snk.report","inputs":["other"],"properties":{}}
		]
	}`

	pool, _, snapshots, id := queuedReport(t)
	ctx := t.Context()
	report := pgtype.UUID{Bytes: id, Valid: true}
	author := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	_, err := pool.Exec(
		ctx,
		"update reports set dsl = $2, everyone_mask = 7 where id = $1",
		report,
		definition,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"insert into accounts(id,login,source,role) values ($1,'options-author','local','viewer')",
		author,
	)
	require.NoError(t, err)

	q := sqlcgen.New(pool)
	row, err := q.GetReportRowByID(ctx, report)
	require.NoError(t, err)

	raw, err := snapshots.Build(ctx, q, row, store.RunSnapshotOptions{
		Base: time.Now(), Channel: "web", OptionsParam: "region",
	})
	require.NoError(t, err)

	var snapshot runqueue.Snapshot

	require.NoError(t, json.Unmarshal(raw, &snapshot))
	require.Empty(t, snapshot.ExportNodes)
	require.Empty(t, snapshot.Recipients)
	require.Empty(t, snapshot.RecipientIDs)
	require.Len(t, snapshot.Connections, 1)
	require.Equal(t, "source", snapshot.Connections[0].Name)
	require.Contains(t, snapshot.Secrets, "auth")

	run := sqlcgen.Run{
		Kind: string(
			models.RunKindView,
		),
		ReportID:       report,
		ReportRevision: &row.Revision,
		AuthorID:       author,
		Snapshot:       raw,
	}
	prepared, err := snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
	require.NoError(t, err)
	require.True(t, prepared.FileOnly)
	require.Equal(t, "region", prepared.Graph.OptionsParam)
	require.Equal(
		t,
		params.Values{"limit": int64(7)},
		prepared.Graph.Params.Values,
	)
	require.Equal(
		t,
		params.SourceDefault,
		prepared.Graph.Params.Sources["limit"],
	)
}

func TestPostgresCaptureLocksPendingSnapshotDependencies(t *testing.T) {
	t.Parallel()

	pool, _, snapshots, id := queuedReport(t)
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	q := sqlcgen.New(tx)
	row, err := q.GetReportRowByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	require.NoError(t, err)

	_, err = snapshots.Build(ctx, q, row, store.RunSnapshotOptions{
		Channel: "web", Base: time.Now(),
	})
	require.NoError(t, err)

	other, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = other.Rollback(ctx) }()

	_, err = other.Exec(ctx, "set local lock_timeout = '100ms'")
	require.NoError(t, err)

	_, err = sqlcgen.New(other).
		ApplyTelegramTopic(ctx, sqlcgen.ApplyTelegramTopicParams{
			ChatID:     123,
			ThreadID:   1,
			Closed:     true,
			NameOrder:  []int64{},
			StateOrder: []int64{1, 1},
		})

	var blocked *pgconn.PgError

	require.ErrorAs(t, err, &blocked)
	require.Equal(t, "55P03", blocked.Code)

	for _, lock := range []string{
		"select id from recipients for update nowait",
		"select id from chats for update nowait",
		"select id from connections for update nowait",
		"select id from secrets for update nowait",
		"select name from lua_scripts for update nowait",
	} {
		_, err := pool.Exec(ctx, lock)

		var conflict *pgconn.PgError

		require.ErrorAs(t, err, &conflict, lock)
		require.Equal(t, "55P03", conflict.Code, lock)
	}
}

func TestPostgresManualDeliveryChecksBotAndAvailability(t *testing.T) {
	pool, _, snapshots, id := queuedReport(t)
	ctx := t.Context()
	q := sqlcgen.New(pool)
	row, err := q.GetReportRowByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		update chats set ch_type='tg', membership='member', is_active=true;
		insert into integration_settings(channel,active) values
		('telegram','{"enabled":true,"bot_id":"101"}')`)
	require.NoError(t, err)

	summary, err := snapshots.DeliveryVersion(ctx, q, row)
	require.NoError(t, err)

	options := store.RunSnapshotOptions{
		Base:            time.Now(),
		Channel:         "web",
		RequireTarget:   true,
		DeliveryVersion: summary.Version,
	}
	raw, err := snapshots.Build(ctx, q, row, options)
	require.NoError(t, err)

	var saved runqueue.Snapshot

	require.NoError(t, json.Unmarshal(raw, &saved))
	require.Len(t, saved.DestinationStamps, 1)

	_, err = pool.Exec(ctx, "update chats set membership='left'")
	require.NoError(t, err)

	_, err = snapshots.Build(ctx, q, row, options)
	require.ErrorIs(t, err, store.ErrRunDeliveryUnavailable)

	_, err = pool.Exec(
		ctx,
		`update integration_settings set active='{"enabled":true,"bot_id":"102"}'`,
	)
	require.NoError(t, err)

	_, err = snapshots.Build(ctx, q, row, options)
	require.ErrorIs(t, err, store.ErrRunDeliveryChanged)
}

func TestPostgresQueuedRunSnapshotAcrossMidnight(t *testing.T) {
	pool, queue, snapshots, reportID := queuedReport(t)
	ctx := t.Context()

	_, err := pool.Exec(
		ctx,
		`insert into integration_settings(channel,active) values
    ('telegram','{"enabled":true,"bot_id":"101","ciphertext":"sensitive-bot-token"}')`,
	)
	require.NoError(t, err)

	queued := enqueueSnapshotCron(t, pool, queue, snapshots)
	require.NotContains(t, string(queued), "sensitive-bot-token")

	var saved runqueue.Snapshot

	require.NoError(t, json.Unmarshal(queued, &saved))
	require.Equal(t, reportID, saved.ReportID)

	admin := audit.Actor{
		ID:     uuid.New(),
		Login:  "admin",
		Method: audit.MethodSession,
	}

	_, err = pool.Exec(
		ctx,
		"insert into accounts(id,login,source,role) values ($1,'admin','local','admin')",
		admin.ID,
	)
	require.NoError(t, err)

	connections := connection.NewService(
		snapshots.Connections,
		pool,
		deps.NewConnectionUsageFinder,
	)
	stamp := saved.Connections[0]
	unchanged, err := connections.Update(
		audit.WithActor(ctx, admin),
		stamp.ID,
		stamp.Revision,
		connection.WriteInput{
			Name: stamp.Name,
			Kind: stamp.Kind,
			Properties: map[string]json.RawMessage{
				"base_url": []byte(`"https://source.example"`),
			},
		},
	)
	require.NoError(t, err)
	require.Equal(t, stamp.Revision, unchanged.Revision)
	require.Len(t, saved.DestinationStamps, 1)

	report := sqlcgen.Report{ID: pgtype.UUID{Bytes: reportID, Valid: true}}
	summary, err := snapshots.DeliveryVersion(ctx, sqlcgen.New(pool), report)
	require.NoError(t, err)

	other := store.RunSnapshots{}
	same, err := other.DeliveryVersion(ctx, sqlcgen.New(pool), report)
	require.NoError(t, err)
	require.Equal(t, summary, same)

	_, err = pool.Exec(
		ctx,
		`update integration_settings set active='{"enabled":true,"bot_id":"102"}'`,
	)
	require.NoError(t, err)

	changed, err := other.DeliveryVersion(ctx, sqlcgen.New(pool), report)
	require.NoError(t, err)
	require.NotEqual(t, summary.Version, changed.Version)
	require.Equal(t, int32(1), saved.ReportVersion)
	require.Equal(t, []string{"output"}, saved.ExportNodes)
	require.Equal(t, "Europe/Moscow", saved.Period.TZ)
	require.Equal(t, models.PeriodToday, saved.Period.Preset)
	require.NotContains(t, string(queued), "private-token")
	require.NotContains(t, string(queued), "embedded-legacy-password")

	_, err = pool.Exec(ctx, `
		update reports set dsl = '{"schema_version":2,"title":"Edited"}', revision = revision + 1;
		update lua_scripts set script = 'return "edited"';
		update chats set chat_id = 456;
		update report_versions set version = 2;
	`)
	require.NoError(t, err)

	loaded := make(chan runqueue.PreparedRun, 1)
	prepare := func(ctx context.Context, q *sqlcgen.Queries, run sqlcgen.Run) runqueue.Preparation {
		prepared, loadErr := snapshots.Load(
			ctx,
			q,
			run,
			service.AuthorizeRunAuthor,
		)
		if loadErr != nil {
			return runqueue.Preparation{Failure: &runqueue.Result{
				State:        "failed",
				ErrorCode:    "unexpected",
				ErrorMessage: loadErr.Error(),
			}}
		}

		return runqueue.Preparation{
			Handle: func(context.Context, sqlcgen.Run) runqueue.Result {
				loaded <- prepared

				return runqueue.Result{State: "succeeded"}
			},
		}
	}
	awaitQueuedRun(t, pool, queue, prepare, "succeeded", "")

	prepared := <-loaded

	var startedAt time.Time

	require.NoError(
		t,
		pool.QueryRow(ctx, "select started_at from runs").Scan(&startedAt),
	)
	require.True(t, startedAt.After(prepared.Graph.Period.To))
	require.Equal(t, "Original", prepared.Report.Title)
	require.Equal(t, int64(1), prepared.Report.Revision)
	require.Equal(t, int64(123), prepared.Report.Recipients[0].Chat.ChatID)
	require.Equal(t, "return inputs.data", prepared.Graph.Scripts["transform"])
	require.Equal(
		t,
		time.Date(2026, 1, 14, 21, 0, 0, 0, time.UTC),
		prepared.Graph.Period.From,
	)
	require.Equal(
		t,
		time.Date(2026, 1, 15, 21, 0, 0, 0, time.UTC),
		prepared.Graph.Period.To,
	)
	require.Equal(
		t,
		int64(9007199254740993),
		prepared.Graph.Params.Values["id"],
	)
	require.Equal(
		t,
		time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
		prepared.Graph.Params.Values["day"],
	)
	require.Equal(
		t,
		time.Date(2026, 1, 15, 20, 59, 0, 0, time.UTC),
		prepared.Graph.Params.Values["instant"],
	)
	require.Equal(t, params.SourceDefault, prepared.Graph.Params.Sources["id"])
	require.Equal(
		t,
		"private-token",
		prepared.Graph.Secrets["auth"].Value.Value(),
	)
}

func TestPostgresLinkedHTTPSecretInDraftAndQueue(t *testing.T) {
	t.Parallel()

	pool, queue, snapshots, reportID := queuedReport(t)
	ctx := t.Context()
	q := sqlcgen.New(pool)
	author := uuid.New()
	_, err := pool.Exec(ctx, `insert into accounts(id,login,source,role) values
		($1,'owner','local','admin'), ($2,'author','local','editor')`, uuid.New(), author)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		update source_access set owner_id=(select id from accounts where login='owner'), everyone_mask=2;
		update connections set http_secret_name='auth', properties='{"base_url":"https://source.example","auth":"bearer"}';
		update reports set dsl = replace(dsl::text, '"secret":"auth"', '')::json;`)
	require.NoError(t, err)

	row, err := q.GetReportRowByID(
		ctx,
		pgtype.UUID{Bytes: reportID, Valid: true},
	)
	require.NoError(t, err)

	report, err := dsl.Parse(row.Dsl)
	require.NoError(t, err)

	report.Nodes = report.Nodes[:1]
	require.JSONEq(t, "{}", string(report.Nodes[0].Properties))

	_, validation, err := store.ValidateReportReferences(ctx, q, report, author)
	require.NoError(t, err)
	require.True(t, validation.Valid)

	ctx = connection.WithScope(ctx, connection.Scope{ActorID: author})

	raw, err := snapshots.Build(ctx, q, row, store.RunSnapshotOptions{
		Base: time.Now(), PreviewNode: "data",
	})
	require.NoError(t, err)

	run := sqlcgen.Run{
		Kind:     string(models.RunKindPreview),
		AuthorID: pgtype.UUID{Bytes: author, Valid: true},
		Snapshot: raw,
	}
	preview, err := snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
	require.NoError(t, err)
	require.Equal(
		t,
		"private-token",
		preview.Graph.Secrets["auth"].Value.Value(),
	)

	_, err = pool.Exec(
		ctx,
		"update source_access set everyone_mask=0 where resource='secret'",
	)
	require.NoError(t, err)

	_, validation, err = store.ValidateReportReferences(ctx, q, report, author)
	require.NoError(t, err)
	require.False(t, validation.Valid)

	_, err = snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
	require.ErrorIs(t, err, models.ErrNotFound)

	queued := enqueueSnapshotCron(t, pool, queue, snapshots)
	require.NotContains(t, string(queued), "private-token")

	_, err = pool.Exec(ctx, "update secrets set revision = revision + 1")
	require.NoError(t, err)
	awaitQueuedRun(
		t,
		pool,
		queue,
		prepareSnapshotWithoutGenerator(pool, snapshots),
		"failed",
		"dependency_changed",
	)
}

func TestPostgresQueuedRunFailsWhenDependencyChanges(t *testing.T) {
	for _, update := range []struct {
		name string
		sql  string
	}{
		{"connection revised", "update connections set revision = revision + 1"},
		{"secret revised", "update secrets set revision = revision + 1"},
		{"secret missing", "delete from secrets"},
	} {
		t.Run(update.name, func(t *testing.T) {
			pool, queue, snapshots, _ := queuedReport(t)
			enqueueSnapshotCron(t, pool, queue, snapshots)

			_, err := pool.Exec(t.Context(), update.sql)
			require.NoError(t, err)

			prepare := prepareSnapshotWithoutGenerator(pool, snapshots)
			awaitQueuedRun(
				t,
				pool,
				queue,
				prepare,
				"failed",
				"dependency_changed",
			)
		})
	}
}

func TestPostgresQueuedRunReauthorizesBeforeClaim(t *testing.T) {
	for _, tc := range []struct {
		name   string
		revoke string
	}{
		{"use revoked", "update reports set everyone_mask=5"},
		{"role downgrade", "update accounts set role = 'viewer' where login = 'run-author'"},
		{"Telegram binding changed", "update accounts set telegram_id = 43 where login = 'run-author'"},
		{"test report archived", "update reports set active = false, archived = true"},
		{"cron detached", "delete from report_crons"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, queue, snapshots, reportID := queuedReport(t)
			ctx := t.Context()

			if tc.name == "cron detached" {
				enqueueSnapshotCron(t, pool, queue, snapshots)
			} else {
				authorID := uuid.New()
				_, err := pool.Exec(
					ctx,
					`insert into accounts(id,login,source,role,telegram_id)
					values ($1,'run-author','local','editor',42)`,
					authorID,
				)
				require.NoError(t, err)

				_, err = pool.Exec(
					ctx,
					"update reports set active = false, everyone_mask=2 where id = $1",
					reportID,
				)
				require.NoError(t, err)

				run := sqlcgen.Run{
					Kind:     string(models.RunKindTest),
					ReportID: pgtype.UUID{Bytes: reportID, Valid: true},
					AuthorID: pgtype.UUID{Bytes: authorID, Valid: true},
				}
				require.NoError(
					t,
					service.AuthorizeRun(
						ctx,
						sqlcgen.New(pool),
						run,
						new(int64(42)),
					),
				)

				_, err = pool.Exec(
					ctx,
					`insert into runs(id,kind,state,report_id,author_id,snapshot)
					values ($1,'test','queued',$2,$3,'{"telegram_chat_id":42}')`,
					uuid.New(),
					reportID,
					authorID,
				)
				require.NoError(t, err)
			}

			_, err := pool.Exec(ctx, tc.revoke)
			require.NoError(t, err)

			prepare := prepareSnapshotWithoutGenerator(pool, snapshots)
			awaitQueuedRun(
				t,
				pool,
				queue,
				prepare,
				"cancelled",
				"report_unavailable",
			)
		})
	}
}

func prepareSnapshotWithoutGenerator(
	pool *pgxpool.Pool,
	snapshots store.RunSnapshots,
) runqueue.PrepareHandler {
	// Без генератора ошибочный допуск задания приведёт к падению теста.
	orch := orchestrator.New(
		nil,
		nil,
		nil,
		nil,
		snapshotRecorder{},
		slog.Default(),
	)

	return orch.PrepareQueuedRun(
		func(ctx context.Context, q *sqlcgen.Queries, run sqlcgen.Run) (runqueue.PreparedRun, error) {
			return snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
		},
		func(ctx context.Context, run sqlcgen.Run, chatID *int64) error {
			return service.AuthorizeRun(ctx, sqlcgen.New(pool), run, chatID)
		},
	)
}

type snapshotRecorder struct{}

func (snapshotRecorder) Finished(context.Context, models.Run) {}

func (snapshotRecorder) LastSuccessHash(
	context.Context,
	string,
) (string, bool, error) {
	return "", false, nil
}

func queuedReport(
	t *testing.T,
) (*pgxpool.Pool, *runqueue.Queue, store.RunSnapshots, uuid.UUID) {
	t.Helper()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	q := sqlcgen.New(pool)
	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	_, err = connection.NewStore(q, cipher).Insert(
		ctx, connection.HTTP, "source",
		connection.HTTPConfig{
			BaseURL: "https://source.example",
		}, connection.Actor{Login: "test"},
	)
	require.NoError(t, err)

	sources, err := connection.NewProvider(ctx, q, cipher)
	require.NoError(t, err)

	secrets := store.NewSecretStore(pool, cipher)
	encrypted, err := cipher.Encrypt("auth", "source.example", "private-token")
	require.NoError(t, err)

	_, err = q.InsertSecret(ctx, sqlcgen.InsertSecretParams{
		ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
		Name:           "auth",
		Host:           "source.example",
		Value:          encrypted,
		UpdatedByLogin: "test",
	})
	require.NoError(t, err)

	reportID := uuid.New()

	_, err = pool.Exec(
		ctx,
		"insert into reports (id, name, dsl, active) values ($1, 'scheduled', $2, true)",
		reportID,
		queuedReportDSL,
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into crons (public_id, name, cron, is_active, event_type)
		values ('00000000-0000-0000-0000-000000000001', 'daily', '* * * * *', true, 0);
		insert into report_crons (report_id, cron_id)
		select reports.id, crons.id from reports cross join crons where crons.event_type = 0;
		insert into lua_scripts (name, script, public_id)
		values ('transform', 'return inputs.data', '00000000-0000-0000-0000-000000000004');
		insert into chats (public_id, chat_id, type)
		values ('00000000-0000-0000-0000-000000000002', 123, 'private');
		insert into recipients (public_id, name, config, chat_id, type)
		select '00000000-0000-0000-0000-000000000003', 'original',
		       '{"password":"embedded-legacy-password"}', id, 'tg' from chats;
		insert into report_recipients (report_id, recipient_id)
		select reports.id, recipients.id from reports cross join recipients;
		insert into accounts(id,login,source,role) values
		('00000000-0000-0000-0000-000000000005','saved-author','local','admin');
		insert into report_versions (report_id, version, dsl, author_id, author_login)
		select id, 1, dsl, '00000000-0000-0000-0000-000000000005', 'saved-author' from reports;
	`)
	require.NoError(t, err)

	queue := runqueue.New(pool, 1, 10, time.Minute, time.Minute)

	return pool, queue, store.RunSnapshots{
		Connections: sources,
		Secrets:     secrets,
	}, reportID
}

func enqueueSnapshotCron(
	t *testing.T,
	pool *pgxpool.Pool,
	queue *runqueue.Queue,
	snapshots store.RunSnapshots,
) []byte {
	t.Helper()

	crons := store.NewCronStore(pool, queue, snapshots)
	_, err := crons.ClaimScheduledTick(
		t.Context(),
		models.SheduleUnit{Name: "daily"},
		1,
		time.Date(2026, 1, 15, 20, 59, 0, 0, time.UTC),
	)
	require.NoError(t, err)

	var raw []byte

	require.NoError(
		t,
		pool.QueryRow(t.Context(), "select snapshot from runs where state = 'queued'").
			Scan(&raw),
	)

	return raw
}

func awaitQueuedRun(
	t *testing.T,
	pool *pgxpool.Pool,
	queue *runqueue.Queue,
	prepare runqueue.PrepareHandler,
	expectedState, expectedCode string,
) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		queue.Work(ctx, ctx, nil, prepare, slog.New(slog.DiscardHandler))
	}()

	defer func() {
		cancel()
		<-done
	}()

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var state, code string

		err := pool.QueryRow(ctx, "select state, coalesce(error_code, '') from runs").
			Scan(&state, &code)
		require.NoError(c, err)
		require.Equal(c, expectedState, state)
		require.Equal(c, expectedCode, code)
	}, 5*time.Second, 25*time.Millisecond)
}

func TestPostgresRunUsesVersionAuthorForSources(t *testing.T) {
	t.Parallel()

	pool, queue, snapshots, id := queuedReport(t)
	ctx := t.Context()
	q := sqlcgen.New(pool)
	author, admin := uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `insert into accounts(id,login,source,role) values
	($1,'version-author','local','editor'),($2,'manager','local','admin')`, author, admin)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `update report_versions set author_id=$1`, author)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `update reports set updated_by_id=$1`, admin)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`update source_access set owner_id=$1,everyone_mask=2`,
		admin,
	)
	require.NoError(t, err)

	row, err := q.GetReportRowByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	require.NoError(t, err)

	ctx = connection.WithScope(
		ctx,
		connection.Scope{
			ActorID:  admin,
			ReportID: uuid.New(),
			DraftID:  uuid.New(),
		},
	)

	options := store.RunSnapshotOptions{Base: time.Now(), Channel: "cron"}
	raw, err := snapshots.Build(ctx, q, row, options)
	require.NoError(t, err)

	run := sqlcgen.Run{
		Kind:           "public",
		ReportID:       row.ID,
		ReportRevision: &row.Revision,
		Snapshot:       raw,
	}

	_, err = snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
	require.NoError(t, err)

	for _, resource := range []string{"connection", "secret"} {
		_, err = pool.Exec(
			ctx,
			`update source_access set everyone_mask=case when resource=$1 then 0 else 2 end`,
			resource,
		)
		require.NoError(t, err)

		_, err = snapshots.Build(ctx, q, row, options)
		require.ErrorIs(t, err, models.ErrNotFound)

		_, err = snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
		require.ErrorIs(t, err, models.ErrNotFound)
	}

	cron := store.NewCronStore(pool, queue, snapshots)

	_, err = cron.ClaimScheduledTick(
		ctx,
		models.SheduleUnit{Name: "daily"},
		1,
		time.Now(),
	)
	require.NoError(t, err)

	var reason string

	require.NoError(
		t,
		pool.QueryRow(ctx, `select skip_reason from runs where state='skipped'`).
			Scan(&reason),
	)
	require.Equal(t, "source_unavailable", reason)

	require.NoError(
		t,
		q.AppendReportVersion(
			ctx,
			sqlcgen.AppendReportVersionParams{ReportID: row.ID},
		),
	)

	_, err = snapshots.Build(ctx, q, row, options)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `delete from accounts where id=$1`, admin)
	require.NoError(t, err)

	_, err = snapshots.Build(ctx, q, row, options)
	require.ErrorIs(t, err, models.ErrNotFound)
}

func TestPostgresSavedSourcesRequireVersionAuthor(t *testing.T) {
	t.Parallel()

	pool, _, snapshots, id := queuedReport(t)
	ctx := t.Context()
	q := sqlcgen.New(pool)
	row, err := q.GetReportRowByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	require.NoError(t, err)

	options := store.RunSnapshotOptions{Base: time.Now(), Channel: "cron"}
	raw, err := snapshots.Build(ctx, q, row, options)
	require.NoError(t, err)

	var legacy runqueue.Snapshot

	require.NoError(t, json.Unmarshal(raw, &legacy))

	legacy.VersionAuthorID = uuid.Nil
	raw, err = json.Marshal(legacy)
	require.NoError(t, err)

	run := sqlcgen.Run{Kind: "public", ReportID: row.ID, Snapshot: raw}

	_, err = snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
	require.ErrorIs(t, err, models.ErrNotFound)

	run.Snapshot = []byte(`{}`)
	_, err = snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
	require.ErrorIs(t, err, models.ErrNotFound)

	for _, query := range []string{"update report_versions set author_id=null", "delete from report_versions"} {
		_, err = pool.Exec(ctx, query)
		require.NoError(t, err)

		_, err = snapshots.Build(ctx, q, row, options)
		require.ErrorIs(t, err, models.ErrNotFound)
	}
}

func TestPostgresRunDatasetAccess(t *testing.T) {
	t.Parallel()

	pool, _, snapshots, id := queuedReport(t)
	author, owner, root, child := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ctx := connection.WithScope(t.Context(), connection.Scope{ActorID: owner})
	q := sqlcgen.New(pool)
	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec(`insert into accounts(id,login,source,role) values
 ($1,'writer','local','editor'),($2,'owner','local','editor')`, author, owner)
	exec(`update report_versions set author_id=$1`, author)
	exec(`insert into datasets(id,name,description,draft,owner_id) values
 ($1,'root','','{}',$3),($2,'child','','{}',$3)`, root, child, owner)
	exec(
		`insert into dataset_versions(dataset_id,version,name,description,definition) values
 ($1,1,'root','',$3),($2,1,'child','','{"nodes":[{"id":"data","component":"src.http","connection":"source","properties":{}}],"outputs":[{"node":"data","table":"data"}]}')`,
		root,
		child,
		`{"nodes":[{"id":"data","component":"src.dataset","properties":{"dataset_id":"`+child.String()+`","table":"data"}}],"outputs":[{"node":"data","table":"data"}]}`,
	)
	exec(
		`insert into dataset_grants(dataset_id,account_id,level) values ($1,$3,'use'),($2,$3,'use')`,
		root,
		child,
		author,
	)
	exec(
		`insert into dataset_connections select $1,id,true from connections where name='source'`,
		child,
	)

	row, err := q.GetReportRowByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	require.NoError(t, err)

	row.Dsl = []byte(
		`{"schema_version":2,"title":"Report","uses_period":false,"nodes":[
 {"id":"data","component":"src.dataset","properties":{"dataset_id":"` + root.String() + `","table":"data"}},
 {"id":"output","component":"snk.report","inputs":["data"],"properties":{}}]}`,
	)

	options := store.RunSnapshotOptions{Base: time.Now(), Channel: "cron"}
	raw, err := snapshots.Build(ctx, q, row, options)
	require.NoError(t, err)

	run := sqlcgen.Run{
		Kind:           "public",
		ReportID:       row.ID,
		ReportRevision: &row.Revision,
		Snapshot:       raw,
	}
	prepared, err := snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
	require.NoError(t, err)
	require.Equal(t, author, prepared.Graph.DatasetActor)

	exec("delete from dataset_grants where dataset_id=$1", child)

	_, err = snapshots.Build(ctx, q, row, options)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = snapshots.Load(ctx, q, run, service.AuthorizeRunAuthor)
	require.ErrorIs(t, err, models.ErrNotFound)

	raw, err = snapshots.Build(
		ctx,
		q,
		row,
		store.RunSnapshotOptions{Base: time.Now(), PreviewNode: "data"},
	)
	require.NoError(t, err)

	preview := sqlcgen.Run{
		Kind:     string(models.RunKindPreview),
		AuthorID: pgtype.UUID{Bytes: owner, Valid: true},
		Snapshot: raw,
	}

	prepared, err = snapshots.Load(ctx, q, preview, service.AuthorizeRunAuthor)
	require.NoError(t, err)
	require.Equal(t, owner, prepared.Graph.DatasetActor)
	exec("update dataset_connections set approved=false")

	_, err = snapshots.Load(ctx, q, preview, service.AuthorizeRunAuthor)
	require.ErrorIs(t, err, models.ErrNotFound)
}
