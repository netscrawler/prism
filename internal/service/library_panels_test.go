package service

import (
	"log/slog"
	"testing"

	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestLibraryPanelValidation(t *testing.T) {
	t.Parallel()

	for _, input := range []LibraryPanelWrite{
		{Name: " ", Panel: []byte("{}")},
		{Name: "Sales"},
		{Name: "Sales", Panel: []byte(`{"repeat":"team"}`)},
		{Name: "Sales", Panel: []byte(`{"source":{"scope":"shared","node":"sales","table":"sales"}}`)},
	} {
		require.ErrorAs(
			t,
			input.validate(t.Context(), nil),
			new(*auth.ValidationError),
		)
	}
}

func TestPostgresLibraryPanelCatalog(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	m := NewDashboardManager(pool, slog.New(slog.DiscardHandler), nil, nil)
	owner := localAccountContext(t, pool, auth.RoleEditor)
	editor := localAccountContext(t, pool, auth.RoleEditor)
	viewer := localAccountContext(t, pool, auth.RoleViewer)
	input := LibraryPanelWrite{Name: "A", Panel: []byte(`{"title":"Москва"}`)}
	_, err := m.CreateLibraryPanel(owner, input)
	require.NoError(t, err)

	input.Name = "B"

	id, err := m.CreateLibraryPanel(owner, input)
	require.NoError(t, err)

	access, err := m.GetLibraryAccess(owner, id)
	require.NoError(t, err)

	group := uuid.New()

	_, err = pool.Exec(
		owner,
		"insert into access_groups (id,name,name_norm) values ($1,'Ops','ops')",
		group,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		owner,
		"insert into account_groups (account_id, group_id) values ($1,$2)",
		accessActor(editor),
		group,
	)
	require.NoError(t, err)

	access.Groups = []DatasetGrant{{ID: group, Level: "edit"}}
	require.NoError(t, m.SetLibraryAccess(owner, id, access.Revision, access))

	page, total, err := m.ListLibraryPanels(editor, 1, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, page, 1)
	require.Equal(t, id, page[0].ID)
	require.Empty(t, page[0].Panel)
	require.Equal(t, int64(1), page[0].Version)

	input.Panel = []byte(`{"title":"Тула"}`)
	require.NoError(t, m.SaveLibraryPanel(editor, id, page[0].Revision, input))

	history, total, err := m.LibraryVersions(owner, id, 5, 0)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, history, 2)
	require.Equal(t, uuid.UUID(accessActor(editor).Bytes), history[0].CreatedBy)
	require.JSONEq(t, string(input.Panel), string(history[0].Panel))
	require.JSONEq(t, `{"title":"Москва"}`, string(history[1].Panel))

	_, err = pool.Exec(owner, "delete from access_groups where id=$1", group)
	require.NoError(t, err)

	_, err = m.GetLibraryPanel(editor, id)
	require.ErrorIs(t, err, models.ErrNotFound)

	access, err = m.GetLibraryAccess(owner, id)
	require.NoError(t, err)
	require.Empty(t, access.Groups)
	require.Equal(t, int64(4), access.Revision)

	level := "view"

	access.Everyone = &level
	require.NoError(t, m.SetLibraryAccess(owner, id, access.Revision, access))

	_, err = m.GetLibraryPanel(viewer, id)
	require.ErrorIs(t, err, models.ErrNotFound)

	tx, err := pool.Begin(owner)
	require.NoError(t, err)

	defer func() { require.NoError(t, tx.Rollback(owner)) }()

	_, err = m.q.WithTx(tx).LockLibraryPanel(owner, accessUUID(id))
	require.NoError(t, err)

	_, err = lockLibraryPanel(editor, m.q, id)
	require.ErrorAs(t, err, new(*models.VersionConflictError))
}
