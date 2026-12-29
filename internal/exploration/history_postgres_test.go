package exploration

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/service"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresExplorationHistory(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	h := History{Pool: testpostgres.NewPool(t, "../../migrations/init.sql")}
	owner, other := uuid.New(), uuid.New()
	source := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	exec := func(query string, args ...any) {
		t.Helper()

		_, err := h.Pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`insert into accounts(id,login,role,source) values
 ($1,'owner','admin','local'),($2,'other','admin','local')`, owner, other)
	exec(`insert into connections(id,name,kind,properties,updated_by_login)
 values ($1,'analytics','postgres','{}','owner')`, source)

	data := []byte(`{"columns":[],"rows":[]}`)
	entry := Execution{
		Kind:       connection.Postgres,
		Connection: "analytics",
		Schema:     "public",
		Table:      "Sales",
		StartedAt:  time.Now(),
		RowLimit:   10,
		Status:     "success",
		Bytes:      int64(len(data)),
	}
	limits := auth.EffectiveLimits{
		TempBytes:        2 * entry.Bytes,
		RetentionSeconds: 60,
	}
	save := func(id uuid.UUID, who uuid.UUID, body []byte) error {
		e := entry

		e.finishedAt = time.Now()
		e.ID = id
		e.Bytes = int64(len(body))

		return h.Save(
			ctx,
			who,
			e,
			dependencies{connections: []pgtype.UUID{source}},
			body,
			limits,
		)
	}
	first, foreign := uuid.New(), uuid.New()
	require.NoError(t, save(first, owner, data))
	require.NoError(t, save(foreign, other, data))

	search := func(q string) []Execution {
		t.Helper()

		got, err := h.Search(ctx, owner, q)
		require.NoError(t, err)

		return got
	}
	for _, q := range []string{"ALYT", "PUB", "sAL"} {
		got := search(q)
		require.Len(t, got, 1)
		require.Equal(t, first, got[0].ID)
		require.True(t, got[0].Available)
	}

	require.Equal(t, []Execution{}, search("%"))

	_, err := h.Result(ctx, other, first)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	const count = 8

	results := make(chan error, count)

	for range count {
		go func() { results <- save(uuid.New(), owner, data) }()
	}

	for range count {
		require.NoError(t, <-results)
	}

	got := search("")
	require.Len(t, got, count+1)

	for i, e := range got {
		require.Equal(t, i < 2, e.Available)
		require.Equal(t, entry.Bytes, e.Bytes)
	}

	_, err = h.Result(ctx, owner, first)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	large := uuid.New()
	require.NoError(t, save(large, owner, make([]byte, limits.TempBytes+1)))

	got = search("")
	require.Equal(t, large, got[0].ID)
	require.Equal(t, limits.TempBytes+1, got[0].Bytes)
	require.False(t, got[0].Available)
	require.True(t, got[1].Available)
	require.True(t, got[2].Available)

	late := entry

	late.ID = uuid.New()
	late.StartedAt = time.Now().Add(-2 * time.Minute)
	late.finishedAt = late.StartedAt
	require.NoError(
		t,
		h.Save(
			ctx,
			owner,
			late,
			dependencies{connections: []pgtype.UUID{source}},
			data,
			limits,
		),
	)

	_, err = h.Result(ctx, owner, late.ID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.True(t, search("")[2].Available)

	expired := got[1].ID
	exec(
		"update exploration_results set expires_at=now() where execution_id=$1",
		expired,
	)

	_, err = h.Result(ctx, owner, expired)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.False(t, search("")[1].Available)

	runCtx, cancel := context.WithCancel(ctx)

	var worker sync.WaitGroup

	worker.Go(func() { h.Run(runCtx, slog.Default()) })

	defer worker.Wait()
	defer cancel()

	require.Eventually(t, func() bool {
		var n int

		countErr := h.Pool.QueryRow(ctx, "select count(*) from exploration_results").
			Scan(&n)

		return countErr == nil && n == 2
	}, 3*time.Second, 10*time.Millisecond)
	require.Len(t, search(""), count+3)

	body, err := h.Result(ctx, other, foreign)
	require.NoError(t, err)
	require.Equal(t, data, body)
	exec("delete from connections where id=$1", source)

	_, err = h.Result(ctx, other, foreign)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.False(t, search("")[2].Available)
}

func TestSQLHistorySources(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	h := History{Pool: testpostgres.NewPool(t, "../../migrations/init.sql")}
	owner := uuid.New()
	sources := []pgtype.UUID{
		{Bytes: uuid.New(), Valid: true},
		{Bytes: uuid.New(), Valid: true},
	}
	_, err := h.Pool.Exec(
		ctx,
		"insert into accounts(id,login,role,source) values ($1,'admin','admin','local')",
		owner,
	)
	require.NoError(t, err)

	_, err = h.Pool.Exec(
		ctx,
		`insert into connections(id,name,kind,properties,updated_by_login)
 values ($1,'a','postgres','{}','admin'),($2,'b','postgres','{}','admin')`,
		sources[0],
		sources[1],
	)
	require.NoError(t, err)

	e := Execution{
		ID:         uuid.New(),
		Kind:       "duckdb",
		SQL:        "select $x",
		Params:     []byte(`{"x":"1"}`),
		Status:     "success",
		StartedAt:  time.Now(),
		finishedAt: time.Now(),
	}
	require.NoError(
		t,
		h.Save(
			ctx,
			owner,
			e,
			dependencies{connections: sources},
			[]byte("{}"),
			auth.EffectiveLimits{RetentionSeconds: 60, TempBytes: 1024},
		),
	)

	entries, err := h.Search(ctx, owner, "")
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, e.SQL, entries[0].SQL)
	require.JSONEq(t, string(e.Params), string(entries[0].Params))
	require.True(t, entries[0].Available)

	_, err = h.Pool.Exec(
		ctx,
		"update source_access set retired=true where id=$1",
		sources[1],
	)
	require.NoError(t, err)

	_, err = h.Result(ctx, owner, e.ID)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	entries, err = h.Search(ctx, owner, "")
	require.NoError(t, err)
	require.False(t, entries[0].Available)
}

func TestDashboardHistory(t *testing.T) {
	t.Parallel()

	owner, id := uuid.New(), uuid.New()
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{AccountID: owner})
	h := History{Pool: testpostgres.NewPool(t, "../../migrations/init.sql")}
	exec := func(query string, args ...any) {
		t.Helper()

		_, err := h.Pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(
		"insert into accounts(id,login,role,source) values ($1,'owner','editor','local')",
		owner,
	)
	exec(
		"insert into dashboards(id,owner_id,name,description,draft) values ($1,$2,'test','','{}')",
		id,
		owner,
	)
	exec(
		`insert into dashboard_publications(dashboard_id,version,name,description,definition,dataset_ids,author_id)
 values ($1,1,'test','','{"schema_version":2,"panels":[{"id":"sales"}]}','{}',$2)`,
		id,
		owner,
	)

	e := Execution{
		ID:          uuid.New(),
		Kind:        "dashboard",
		DashboardID: &id,
		Version:     new(1),
		PanelID:     "sales",
		Table:       "sales",
		Filters: map[string]json.RawMessage{
			"n":     []byte("9007199254740993"),
			"token": []byte(`"private"`),
		},
		Repeat: &service.DashboardRepeat{
			ID:    "token",
			Value: new("private"),
		},
		Status:     "success",
		StartedAt:  time.Now(),
		finishedAt: time.Now(),
	}
	limits := auth.EffectiveLimits{RetentionSeconds: 60, TempBytes: 1024}
	deps := dependencies{
		dashboards: []service.DashboardPublication{{ID: id, Version: 1}},
	}
	require.NoError(t, h.Save(ctx, owner, e, deps, []byte("{}"), limits))

	got, err := h.Search(ctx, owner, "")
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.True(t, got[0].Available)
	require.Empty(t, got[0].Params)
	require.Nil(t, got[0].Repeat)
	require.Equal(
		t,
		map[string]json.RawMessage{"n": []byte("9007199254740993")},
		got[0].Filters,
	)
	require.Equal(t, "private", *e.Repeat.Value)
	require.Len(t, e.Filters, 2)

	// Публикация одна, но один из двух снимков зависит от недоступной версии набора.
	stale := e

	stale.ID = uuid.New()
	stale.finishedAt = time.Now()

	withDataset := deps.dashboards[0]

	withDataset.Datasets = []sqlcgen.ResolveDatasetVersionParams{
		{DatasetID: pgID(uuid.New()), Version: 2},
	}
	deps.addDashboard(withDataset)
	deps.addDashboard(withDataset)
	require.Len(t, deps.dashboards, 2)
	require.NoError(t, h.Save(ctx, owner, stale, deps, []byte("{}"), limits))

	got, err = h.Search(ctx, owner, "")
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.False(t, got[0].Available)
	require.True(t, got[1].Available)

	_, err = h.Result(ctx, owner, stale.ID)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	exec("update dashboards set archived=true")

	got, err = h.Search(ctx, owner, "")
	require.NoError(t, err)
	require.False(t, got[1].Available)

	_, err = h.Result(ctx, owner, e.ID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
}
