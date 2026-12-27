package service

import (
	"bytes"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/store"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresLocalConnectionReportVersions(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := localAccountContext(t, pool, auth.RoleAdmin)
	author, _ := auth.PrincipalFrom(ctx)
	scope := connection.Scope{ActorID: author.AccountID, DraftID: uuid.New()}
	draft := connection.WithScope(ctx, scope)
	id := uuid.New()
	name := "@report:" + id.String()
	_, err := pool.Exec(
		ctx,
		`insert into connections(id,name,kind,properties,updated_by_login,updated_by_id)
	values ($1,$2,'http','{"base_url":"https://example.test"}','test',$3)`,
		id,
		name,
		author.AccountID,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into report_connections(connection_id,display_name,draft_id,author_id)
	values ($1,'source',$2,$3)`,
		id,
		scope.DraftID,
		scope.ActorID,
	)
	require.NoError(t, err)

	writer := NewReportWriter(pool, nil)
	input := ReportInput{
		DSL: writeValidationDSL(
			`{"id":"data","component":"src.http","connection":"`+name+`","properties":{}}`,
			"",
		),
	}

	var invalid *ReportValidationError

	require.ErrorAs(t, writer.ValidateCreate(ctx, input), &invalid)
	require.NoError(t, writer.ValidateCreate(draft, input))

	q := sqlcgen.New(pool)
	provider, err := connection.NewProvider(ctx, q, nil)
	require.NoError(t, err)

	snapshots := store.RunSnapshots{Connections: provider}
	for _, opts := range []store.RunSnapshotOptions{
		{Base: time.Now(), PreviewNode: "data"},
		{Base: time.Now(), Draft: true, FileOnly: true},
	} {
		raw, buildErr := snapshots.Build(
			draft,
			q,
			sqlcgen.Report{Dsl: input.DSL},
			opts,
		)
		require.NoError(t, buildErr)

		kind := models.RunKindTest
		if opts.PreviewNode != "" {
			kind = models.RunKindPreview
		}

		run := sqlcgen.Run{
			Kind:     string(kind),
			Snapshot: raw,
			AuthorID: accessUUID(author.AccountID),
		}
		_, loadErr := snapshots.Load(ctx, q, run, AuthorizeRunAuthor)
		require.NoError(t, loadErr)

		// Проба уже выполняется до первой записи отчёта, поэтому в снимке нет report_id.
		tx, scenarioErr := pool.Begin(ctx)
		require.NoError(t, scenarioErr)
		t.Cleanup(func() { _ = tx.Rollback(ctx) })

		_, scenarioErr = tx.Exec(
			ctx,
			`insert into runs(id,kind,state,author_id,snapshot)
			values($1,$2,'running',$3,$4)`,
			uuid.New(),
			run.Kind,
			run.AuthorID,
			raw,
		)
		require.NoError(t, scenarioErr)

		writerTx := NewReportWriter(tx, nil)
		saved, scenarioErr := writerTx.Create(draft, input)
		require.NoError(t, scenarioErr)

		archived, scenarioErr := writerTx.Archive(
			ctx,
			saved.ID.Bytes,
			saved.Revision,
		)
		require.NoError(t, scenarioErr)

		_, scenarioErr = writerTx.Delete(
			ctx,
			saved.ID.Bytes,
			archived.Revision,
			true,
		)
		require.ErrorIs(t, scenarioErr, ErrReportRunInProgress, kind)
		require.NoError(t, tx.Rollback(ctx))
	}

	_, err = writer.Create(
		ctx,
		ReportInput{DSL: writeValidationDSL(httpReportSource, "")},
	)
	require.NoError(t, err)

	_, err = writer.Create(draft, input)
	require.ErrorIs(t, err, models.ErrAlreadyExist)

	input.DSL = bytes.Replace(
		input.DSL,
		[]byte(`"name":"report"`),
		[]byte(`"name":"retry"`),
		1,
	)

	created, err := writer.Create(draft, input)
	require.NoError(t, err)

	reportID := uuid.UUID(created.ID.Bytes)

	scope.ReportID = reportID
	require.ErrorAs(
		t,
		writer.ValidateCreate(connection.WithScope(ctx, scope), input),
		&invalid,
	)
	require.NoError(t, writer.ValidateUpdate(ctx, reportID, input))

	_, err = pool.Exec(
		ctx,
		`insert into secrets(id,name,value,host) values ($1,'other','unused','other.test')`,
		uuid.New(),
	)
	require.NoError(t, err)

	mismatch := ReportInput{
		DSL: bytes.Replace(
			input.DSL,
			[]byte(`"properties":{}`),
			[]byte(`"properties":{"secret":"other"}`),
			1,
		),
	}
	require.ErrorAs(t, writer.ValidateCreate(ctx, mismatch), &invalid)
	require.Len(t, invalid.Result.Fields, 1)
	require.Equal(t, "connection_not_found", invalid.Result.Fields[0].Code)
	require.ErrorAs(t, writer.ValidateUpdate(ctx, reportID, mismatch), &invalid)
	require.Len(t, invalid.Result.Fields, 1)
	require.Equal(t, "secret_host_conflict", invalid.Result.Fields[0].Code)

	row, err := q.GetReportRowByID(ctx, created.ID)
	require.NoError(t, err)

	opts := store.RunSnapshotOptions{Base: time.Now(), FileOnly: true}

	_, err = snapshots.Build(ctx, q, row, opts)
	require.NoError(t, err)

	row.ID = accessUUID(uuid.New())
	_, err = snapshots.Build(connection.WithScope(ctx, scope), q, row, opts)
	require.ErrorIs(t, err, models.ErrNotFound)

	updated, err := writer.Update(
		ctx,
		reportID,
		created.Revision,
		ReportInput{
			DSL: bytes.Replace(
				writeValidationDSL(httpReportSource, ""),
				[]byte(`"name":"report"`),
				[]byte(`"name":"retry"`),
				1,
			),
		},
	)
	require.NoError(t, err)

	rolled, err := writer.Rollback(ctx, reportID, updated.Revision, 1, nil)
	require.NoError(t, err)

	queue := runqueue.New(pool, 1, 10, time.Minute, time.Minute)
	admission := NewRunAdmission(
		pool,
		queue,
		func() bool { return true },
		snapshots,
		nil,
	)
	key := uuid.NewString()
	request := runqueue.RunRequest{
		Mode:        "preview",
		PreviewNode: "data",
		DSL:         input.DSL,
	}
	outsider := localAccountContext(t, pool, auth.RoleEditor)
	privateRequest := runqueue.RunRequest{
		Mode:        "preview",
		PreviewNode: "data",
		DSL:         writeValidationDSL(httpReportSource, ""),
	}

	_, err = admission.EnqueuePreview(
		connection.WithScope(outsider, scope),
		uuid.NewString(),
		privateRequest,
	)
	require.ErrorIs(t, err, models.ErrNotFound)

	preview, err := admission.EnqueuePreview(
		connection.WithScope(ctx, scope),
		key,
		request,
	)
	require.NoError(t, err)

	_, err = admission.EnqueuePreview(ctx, key, request)
	require.ErrorIs(t, err, runqueue.ErrIdempotencyConflict)

	archived, err := writer.Archive(ctx, reportID, rolled.Revision)
	require.NoError(t, err)

	var private bool

	require.NoError(
		t,
		pool.QueryRow(ctx, `select report_id is null and state='queued' from runs where id=$1`, preview).
			Scan(&private),
	)
	require.True(t, private)

	for _, state := range []string{"queued", "running"} {
		_, err = pool.Exec(
			ctx,
			`update runs set state=$2 where id=$1`,
			preview,
			state,
		)
		require.NoError(t, err)

		_, err = writer.Delete(ctx, reportID, archived.Revision, true)
		require.ErrorIs(t, err, ErrReportRunInProgress)
	}

	_, err = pool.Exec(
		ctx,
		`update runs set state='succeeded' where id=$1`,
		preview,
	)
	require.NoError(t, err)

	restored, err := writer.Restore(ctx, reportID, archived.Revision)
	require.NoError(t, err)

	archived, err = writer.Archive(ctx, reportID, restored.Revision)
	require.NoError(t, err)

	_, err = writer.Delete(ctx, reportID, archived.Revision, true)
	require.NoError(t, err)
}
