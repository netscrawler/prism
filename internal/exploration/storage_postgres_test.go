package exploration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestPostgresExplorationStorage(t *testing.T) {
	t.Parallel()

	s := Storage{Pool: testpostgres.NewPool(t, "../../migrations/init.sql")}
	owner, reader, group := uuid.New(), uuid.New(), uuid.New()
	session := func(id uuid.UUID) context.Context {
		return audit.WithActor(
			auth.WithPrincipal(t.Context(), auth.Principal{AccountID: id}),
			audit.Actor{
				ID:     id,
				Login:  id.String(),
				Method: audit.MethodSession,
			},
		)
	}
	ctx := session(owner)
	other := session(reader)
	exec := func(query string, args ...any) {
		t.Helper()

		_, err := s.Pool.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(
		`insert into accounts(id,login,role,source) values ($1,'owner','admin','local'),($2,'reader','viewer','local')`,
		owner,
		reader,
	)
	exec(
		`insert into access_groups(id,name,name_norm) values ($1,'Sales','sales')`,
		group,
	)

	doc := json.RawMessage(
		`{"schema_version":2,"name":"Sales","notes":"private\u0000text","tabs":[{"id":"a","steps":[{"id":"q","mode":"sql","execution":"source"}],"parameters":[{"id":"n","value":9007199254740993}]}]}`,
	)
	race := func(save func() error) {
		t.Helper()

		done := make(chan error, 2)
		for range 2 {
			go func() { done <- save() }()
		}

		a, b := <-done, <-done
		if a != nil {
			a, b = b, a
		}

		require.NoError(t, a)

		var conflict *models.VersionConflictError

		require.ErrorAs(t, b, &conflict)
		require.Equal(t, int64(2), conflict.Current)
	}
	race(func() error {
		_, err := s.SaveDraft(ctx, owner, 1, doc)

		return err
	})

	draft, rev, err := s.Draft(ctx, owner)
	require.NoError(t, err)
	require.Equal(t, int64(2), rev)
	require.Equal(t, doc, draft)
	exec("update accounts set disabled=true where id=$1", owner)

	_, err = s.SaveDraft(ctx, owner, rev, doc)
	require.Error(t, err)
	exec("update accounts set disabled=false where id=$1", owner)

	_, unchanged, err := s.Draft(ctx, owner)
	require.NoError(t, err)
	require.Equal(t, rev, unchanged)

	_, err = s.Create(
		ctx,
		owner,
		json.RawMessage(strings.Replace(string(doc), "Sales", `X\u0000Y`, 1)),
	)
	require.ErrorIs(t, err, ErrInvalidDocument)

	item, err := s.Create(ctx, owner, doc)
	require.NoError(t, err)

	id := item.ID
	race(func() error {
		_, saveErr := s.Save(ctx, owner, id, 1, doc)

		return saveErr
	})

	grants := Grants{
		Users:  []Grant{{ID: reader.String(), Level: "view"}},
		Groups: []Grant{{ID: group.String(), Level: "edit"}},
	}

	rev, err = s.SetAccess(ctx, owner, id, 2, grants)
	require.NoError(t, err)
	require.ErrorIs(t, s.CheckExecute(other, reader, id), pgx.ErrNoRows)

	comment := CommentInput{TabID: "a", StepID: "q", Text: "private"}

	_, err = s.AddComment(other, reader, id, 1, comment)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	exec(
		`insert into account_groups(account_id,group_id) values ($1,$2)`,
		reader,
		group,
	)
	require.NoError(t, s.CheckExecute(other, reader, id))

	catalog, err := s.List(other, reader, 50, 0)
	require.NoError(t, err)
	require.Equal(
		t,
		[]Summary{
			{ID: id, OwnerID: owner, Version: 2, Name: "Sales", Level: "edit"},
		},
		catalog.Items,
	)
	require.Equal(t, int64(1), catalog.Total)

	for _, bad := range []CommentInput{
		{TabID: "a", StepID: "missing", Text: "text"},
		{TabID: "missing", Text: "text"},
		{TabID: "a", Text: "  "},
		{TabID: "a", Text: "a\x00b"},
		{TabID: "a", Text: strings.Repeat("ж", 4001)},
	} {
		_, err = s.AddComment(other, reader, id, 1, bad)
		require.ErrorIs(t, err, ErrInvalidDocument)
	}

	step, err := s.AddComment(other, reader, id, 1, comment)
	require.NoError(t, err)
	require.Equal(t, &reader, step.AuthorID)
	require.Equal(t, comment, step.CommentInput)
	require.False(t, step.CreatedAt.IsZero())

	comment.StepID = ""

	result, err := s.AddComment(ctx, owner, id, 1, comment)
	require.NoError(t, err)
	require.Equal(t, &owner, result.AuthorID)

	saved, err := s.Save(other, reader, id, rev, doc)
	require.NoError(t, err)
	require.Equal(t, "edit", saved.Level)
	require.Equal(t, doc, saved.Document)

	_, _, err = s.Access(other, reader, id)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	versions, err := s.Versions(ctx, owner, id, 50, 0)
	require.NoError(t, err)
	require.Len(t, versions.Items, 3)
	require.Equal(t, &reader, versions.Items[0].AuthorID)
	require.Regexp(t, `[.]\d{3}Z$`, versions.Items[0].CreatedAt)
	exec(`delete from account_groups where group_id=$1`, group)

	comments, err := s.Comments(other, reader, id, 1, 1, 1)
	require.NoError(t, err)
	require.Equal(t, int64(2), comments.Total)
	require.Len(t, comments.Items, 1)
	require.Equal(t, result.ID, comments.Items[0].ID)
	require.Empty(t, comments.Items[0].StepID)

	comments, err = s.Comments(other, reader, id, 2, 50, 0)
	require.NoError(t, err)
	require.Empty(t, comments.Items)

	_, err = s.Save(other, reader, id, saved.Revision, doc)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	exec(`delete from access_groups where id=$1`, group)

	current, err := s.Read(other, reader, id, 0)
	require.NoError(t, err)
	require.Equal(t, saved.Version, current.Version)
	require.Equal(t, saved.Revision+1, current.Revision)

	grants.Groups = []Grant{}
	grants.Users[0].Level = "execute"
	rev, err = s.SetAccess(ctx, owner, id, current.Revision, grants)
	require.NoError(t, err)
	require.NoError(t, s.CheckExecute(other, reader, id))

	_, err = s.Save(other, reader, id, rev, doc)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	grants.Users[0].Level = "manage"
	rev, err = s.SetAccess(ctx, owner, id, rev, grants)
	require.NoError(t, err)

	for _, bad := range []Grants{
		{Users: grants.Users, Groups: []Grant{{ID: group.String(), Level: "view"}}},
		{Users: []Grant{{ID: reader.String(), Level: "unknown"}}, Groups: []Grant{}},
		{Users: []Grant{grants.Users[0], grants.Users[0]}, Groups: []Grant{}},
	} {
		_, err = s.SetAccess(other, reader, id, rev, bad)
		require.ErrorIs(t, err, ErrInvalidDocument)
	}

	_, err = s.SetAccess(
		auth.WithPrincipal(t.Context(), auth.Principal{AccountID: reader}),
		reader,
		id,
		rev,
		Grants{Users: []Grant{}, Groups: []Grant{}},
	)
	require.Error(t, err)

	got, revision, err := s.Access(other, reader, id)
	require.NoError(t, err)
	require.Equal(t, rev, revision)
	require.Equal(t, grants, got)

	clone, err := s.Copy(other, reader, id)
	require.NoError(t, err)
	require.Equal(t, doc, clone.Document)

	comments, err = s.Comments(other, reader, clone.ID, 1, 50, 0)
	require.NoError(t, err)
	require.Empty(t, comments.Items)

	_, err = s.Save(
		other,
		reader,
		clone.ID,
		1,
		json.RawMessage(strings.Replace(string(doc), "Sales", "Copy", 1)),
	)
	require.NoError(t, err)

	original, err := s.Read(ctx, owner, id, 0)
	require.NoError(t, err)
	require.Equal(t, doc, original.Document)

	_, err = s.SetAccess(
		other,
		reader,
		id,
		rev,
		Grants{Users: []Grant{}, Groups: []Grant{}},
	)
	require.NoError(t, err)

	_, err = s.Read(other, reader, id, 1)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	_, err = s.Comments(other, reader, id, 1, 50, 0)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	catalog, err = s.List(other, reader, 50, 0)
	require.NoError(t, err)
	require.Len(t, catalog.Items, 1)
	require.Equal(t, clone.ID, catalog.Items[0].ID)

	var leaked bool

	require.NoError(
		t,
		s.Pool.QueryRow(ctx, `select bool_or(details::text like '%private%') from audit_events where action like 'exploration.%'`).
			Scan(&leaked),
	)
	require.False(t, leaked)
}
