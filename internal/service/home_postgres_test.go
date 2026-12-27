package service

import (
	"testing"

	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

func TestPostgresHome(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	reader := NewReportReader(pool)
	exec := func(statement string, args ...any) {
		t.Helper()

		_, err := pool.Exec(ctx, statement, args...)
		require.NoError(t, err)
	}
	first := auth.Principal{AccountID: uuid.New(), Role: auth.RoleViewer}
	second := auth.Principal{AccountID: uuid.New(), Role: auth.RoleAdmin}
	exec(`insert into accounts(id,login,source,role) values
		($1,'alice','local','viewer'), ($2,'bob','local','admin')`, first.AccountID, second.AccountID)

	id := uuid.New()
	exec(`insert into reports(id,name,dsl,active,everyone_mask) values
		($1,'requests','{"title":"Requests","nodes":[
			{"id":"a","component":"snk.report","properties":{"formats":["html"],"title":"SLA"}},
			{"id":"b","component":"snk.report","properties":{"formats":["html"],"title":"SLA"}}
		]}',true,1)`, id)

	home := func(p auth.Principal) Home {
		t.Helper()

		result, err := reader.Home(ctx, p)
		require.NoError(t, err)

		return result
	}
	empty := Home{Pinned: []HomeItem{}, Recent: []HomeItem{}}
	require.Equal(t, empty, home(first))
	require.NoError(t, reader.Visit(ctx, first, id, ""))
	require.NoError(t, reader.Visit(ctx, second, id, ""))
	require.NoError(t, reader.Visit(ctx, first, id, "a"))
	require.NoError(t, reader.Visit(ctx, first, id, "b"))
	require.NoError(t, reader.Visit(ctx, first, id, ""))

	for range 2 {
		require.NoError(t, reader.SetPin(ctx, first, id, "a", true))
	}

	report := HomeItem{ReportID: id, Title: "Requests"}
	a := HomeItem{
		ReportID:    id,
		Title:       "SLA",
		ReportTitle: "Requests",
		NodeID:      "a",
		Pinned:      true,
	}
	b := HomeItem{
		ReportID:    id,
		Title:       "SLA",
		ReportTitle: "Requests",
		NodeID:      "b",
	}
	require.Equal(
		t,
		Home{Recent: []HomeItem{report, b, a}, Pinned: []HomeItem{a}},
		home(first),
	)
	require.Equal(
		t,
		Home{Recent: []HomeItem{report}, Pinned: []HomeItem{}},
		home(second),
	)
	require.ErrorIs(
		t,
		reader.Visit(ctx, first, id, "unknown"),
		models.ErrNotFound,
	)

	exec(`update reports set everyone_mask=2`)
	require.Equal(
		t,
		Home{Recent: []HomeItem{report}, Pinned: []HomeItem{}},
		home(first),
	)
	require.ErrorIs(
		t,
		reader.SetPin(ctx, first, id, "a", true),
		models.ErrNotFound,
	)
	exec(`update reports set everyone_mask=0`)
	require.Equal(t, empty, home(first))
	require.ErrorIs(t, reader.Visit(ctx, first, id, ""), models.ErrNotFound)
	exec(`update reports set everyone_mask=1, dsl='{"title":"New","nodes":[
		{"id":"a","component":"snk.report","properties":{"formats":["pdf"]}}
	]}'`)

	report.Title = "New"
	require.Equal(
		t,
		Home{Recent: []HomeItem{report}, Pinned: []HomeItem{}},
		home(first),
	)
	require.ErrorIs(t, reader.Visit(ctx, first, id, "a"), models.ErrNotFound)
	exec("update reports set active=false")
	require.Equal(t, empty, home(first))
	require.Equal(t, []HomeItem{report}, home(second).Recent)
	exec("update reports set active=true, archived=true")
	require.Equal(t, empty, home(second))
	require.ErrorIs(
		t,
		reader.SetPin(ctx, second, id, "", true),
		models.ErrNotFound,
	)
	exec("update reports set archived=false")
	require.NoError(t, reader.SetPin(ctx, first, id, "", true))

	var ids [16]uuid.UUID

	for i := range ids {
		next := uuid.New()

		ids[i] = next
		exec(
			`insert into reports(id,name,dsl,active,everyone_mask) values ($1,$2,'{}',true,1)`,
			next,
			next.String(),
		)
	}

	var group errgroup.Group

	for _, next := range ids {
		group.Go(func() error { return reader.Visit(ctx, first, next, "") })
	}

	require.NoError(t, group.Wait())

	result := home(first)
	require.Len(t, result.Recent, 12)

	report.Pinned = true
	require.Equal(t, []HomeItem{report}, result.Pinned)
	require.NotContains(t, result.Recent, report)
	require.NoError(t, reader.SetPin(ctx, first, id, "", false))
	require.Empty(t, home(first).Pinned)
	require.Equal(t, result.Recent, home(first).Recent)
	exec("delete from reports")
	require.Equal(t, empty, home(first))
	require.ErrorIs(t, reader.Visit(ctx, first, id, ""), models.ErrNotFound)
}
