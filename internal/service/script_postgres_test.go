package service

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/deps"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/processor/lua"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPostgresScriptPermissions(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	manager := NewScriptManager(pool, slog.New(slog.DiscardHandler))
	admin := localAccountContext(t, pool, auth.RoleAdmin)
	editor := localAccountContext(t, pool, auth.RoleEditor)
	viewer := localAccountContext(t, pool, auth.RoleViewer)
	input := ScriptInput{Name: "Usage.lua", Code: "return 1"}

	script, err := manager.Create(admin, input)
	require.NoError(t, err)

	_, err = manager.Create(
		viewer,
		ScriptInput{Name: "other", Code: input.Code},
	)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)

	_, err = manager.Update(viewer, script.ID, script.Revision, input)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)

	_, err = manager.Rollback(viewer, script.ID, script.Revision, 1, nil)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
	require.ErrorIs(
		t,
		manager.Delete(viewer, script.ID, script.Revision),
		auth.ErrPermissionDenied,
	)

	_, _, err = manager.List(viewer, "", 25, 0)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)

	_, err = manager.Get(viewer, script.ID)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)

	_, err = manager.Get(editor, script.ID)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = manager.Create(editor, ScriptInput{Name: "mine", Code: input.Code})
	require.NoError(t, err)

	rows, total, err := manager.List(editor, "", 1, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, rows, 1)
	require.Equal(t, "mine", rows[0].Name)

	principal, _ := auth.PrincipalFrom(admin)

	_, err = pool.Exec(
		t.Context(),
		"update accounts set role = 'viewer' where id = $1",
		principal.AccountID,
	)
	require.NoError(t, err)

	_, err = manager.Update(admin, script.ID, script.Revision, input)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)

	var (
		denied   int
		redacted bool
	)

	err = pool.QueryRow(t.Context(), `
		select count(*), bool_and(object_key = '' and details = '{}'::jsonb) from audit_events
		where object_type = 'script' and result = 'denied'
	`).Scan(&denied, &redacted)
	require.NoError(t, err)
	require.Equal(t, 5, denied)
	require.True(t, redacted)
}

func TestPostgresScriptRevokedWhileWaiting(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	manager := NewScriptManager(pool, slog.New(slog.DiscardHandler))
	owner := localAccountContext(t, pool, auth.RoleEditor)
	editor := localAccountContext(t, pool, auth.RoleEditor)
	input := ScriptInput{Name: "shared", Code: "return 1"}
	script, err := manager.Create(owner, input)
	require.NoError(t, err)

	_, err = pool.Exec(owner, "update script_access set everyone_mask=5")
	require.NoError(t, err)

	tx, err := pool.Begin(owner)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(owner) }()

	_, err = tx.Exec(
		owner,
		"update script_access set everyone_mask=0, revision=revision+1",
	)
	require.NoError(t, err)

	done := make(chan error, 1)

	go func() {
		_, updateErr := manager.Update(
			editor,
			script.ID,
			script.Revision,
			input,
		)
		done <- updateErr
	}()

	blocker := tx.Conn().PgConn().PID()
	require.Eventually(t, func() bool {
		var blocked bool

		queryErr := pool.QueryRow(owner, `select exists (
    select 1 from pg_stat_activity
    where application_name = current_setting('application_name')
    and $1 = any(pg_blocking_pids(pid))
  )`, blocker).Scan(&blocked)

		return queryErr == nil && blocked
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit(owner))
	require.ErrorIs(t, <-done, models.ErrNotFound)

	unchanged, err := manager.Get(owner, script.ID)
	require.NoError(t, err)
	require.Equal(t, script.Revision, unchanged.Revision)
}

func TestPostgresScriptTransferBusyOwner(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	manager := NewScriptManager(pool, slog.New(slog.DiscardHandler))
	owner := localAccountContext(t, pool, auth.RoleEditor)
	next, _ := auth.PrincipalFrom(localAccountContext(t, pool, auth.RoleEditor))
	script, err := manager.Create(
		owner,
		ScriptInput{Name: "transfer", Code: "return 1"},
	)
	require.NoError(t, err)

	access, err := manager.GetAccess(owner, script.ID)
	require.NoError(t, err)

	tx, err := pool.Begin(owner)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(owner) }()

	// Удаление группы сначала повышает ревизию учётки, затем блокирует группу.
	_, err = tx.Exec(
		owner,
		"update accounts set revision=revision+1 where id=$1",
		next.AccountID,
	)
	require.NoError(t, err)

	access.OwnerID = next.AccountID

	ctx, cancel := context.WithTimeout(owner, 3*time.Second)
	defer cancel()

	err = manager.SetAccess(
		ctx,
		script.ID,
		access.Revision,
		access.ObjectAssignments,
	)

	var invalid *auth.ValidationError

	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "owner_id", invalid.Field)
	require.NoError(t, tx.Commit(owner))
	require.NoError(
		t,
		manager.SetAccess(
			owner,
			script.ID,
			access.Revision,
			access.ObjectAssignments,
		),
	)
}

func TestPostgresScriptVersions(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	manager := NewScriptManager(pool, slog.New(slog.DiscardHandler))
	admin := localAccountContext(t, pool, auth.RoleAdmin)
	input := ScriptInput{Name: "Usage.lua", Code: "os.exit(42)"}

	first, err := manager.Create(admin, input)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, first.ID)
	require.EqualValues(t, 1, first.Revision)
	require.Equal(t, input.Code, first.Code)

	_, err = manager.Create(
		admin,
		ScriptInput{Name: "usage.lua", Code: "return 1"},
	)
	require.ErrorIs(t, err, models.ErrAlreadyExist)

	_, err = manager.Update(
		admin,
		first.ID,
		first.Revision,
		ScriptInput{Name: "usage.lua", Code: input.Code},
	)
	require.ErrorAs(t, err, new(*auth.ValidationError))

	note := "private comment"
	changed := ScriptInput{
		Name:    input.Name,
		Code:    "return 'private body'",
		Comment: &note,
	}
	second, err := manager.Update(admin, first.ID, first.Revision, changed)
	require.NoError(t, err)
	require.EqualValues(t, 2, second.Revision)

	changed.Name = "forged.lua"
	_, err = manager.Update(admin, first.ID, first.Revision, changed)

	var conflict *models.VersionConflictError

	require.ErrorAs(t, err, &conflict)
	require.Equal(t, second.Revision, conflict.Current)
	require.ErrorAs(
		t,
		manager.Delete(admin, first.ID, first.Revision),
		new(*models.VersionConflictError),
	)

	changes, err := manager.Diff(admin, first.ID, 1, 2)
	require.NoError(t, err)
	require.Equal(t, []dsl.Change{
		{
			Path:       "/code",
			OldPresent: true,
			NewPresent: true,
			OldValue:   input.Code,
			NewValue:   changed.Code,
		},
	}, changes)

	third, err := manager.Rollback(admin, first.ID, second.Revision, 1, nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, third.Revision)
	require.Equal(t, input.Code, third.Code)

	versions, total, err := manager.ListVersions(admin, first.ID, 1, 1)
	require.NoError(t, err)
	require.Equal(t, 3, total)
	require.Len(t, versions, 1)
	require.EqualValues(t, 2, versions[0].Version)
	require.Equal(t, note, *versions[0].Comment)

	actor, ok := audit.ActorFrom(admin)
	require.True(t, ok)
	require.Equal(t, actor.ID, uuid.UUID(versions[0].AuthorID.Bytes))
	require.Equal(t, actor.Login, versions[0].AuthorLogin)
	require.True(t, versions[0].CreatedAt.Valid)

	version, err := manager.Version(admin, first.ID, 2)
	require.NoError(t, err)
	require.Equal(t, changed.Code, version.Code)

	_, err = manager.Version(admin, first.ID, 4)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = pool.Exec(
		t.Context(),
		"update script_versions set code = $1 where version = 1",
		strings.Repeat("\n", 6)+"function unfinished()",
	)
	require.NoError(t, err)

	var compileErr *lua.CompileError

	_, err = manager.Rollback(admin, first.ID, third.Revision, 1, nil)
	require.ErrorAs(t, err, &compileErr)
	require.Equal(t, 7, compileErr.Line)
	require.Contains(t, compileErr.Message, "EOF")

	read, err := manager.Get(admin, first.ID)
	require.NoError(t, err)
	require.Equal(t, third, read)

	require.NoError(t, manager.Delete(admin, first.ID, third.Revision))

	_, err = manager.Get(admin, first.ID)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, _, err = manager.ListVersions(admin, first.ID, 25, 0)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = manager.Create(admin, input)
	require.ErrorIs(t, err, models.ErrAlreadyExist)

	var (
		actions []string
		noCode  bool
	)

	err = pool.QueryRow(t.Context(), `
		select array_agg(action order by id), bool_and(details = '{}'::jsonb) from audit_events
		where object_type = 'script' and object_key = $1 and actor_id = $2 and result = 'success'
	`, input.Name, actor.ID).Scan(&actions, &noCode)
	require.NoError(t, err)
	require.Equal(
		t,
		[]string{
			"script.create",
			"script.update",
			"script.rollback",
			"script.delete",
		},
		actions,
	)
	require.True(t, noCode)

	var keys []string

	err = pool.QueryRow(t.Context(), `
		select array_agg(action order by id), array_agg(object_key order by id), bool_and(details = '{}'::jsonb)
		from audit_events where object_type = 'script' and result = 'conflict' and actor_id = $1
	`, actor.ID).Scan(&actions, &keys, &noCode)
	require.NoError(t, err)
	require.Equal(t, []string{"", input.Name, "", ""}, keys)
	require.Equal(
		t,
		[]string{
			"script.create",
			"script.update",
			"script.delete",
			"script.create",
		},
		actions,
	)
	require.True(t, noCode)
}

func TestPostgresScriptDependencies(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	manager := NewScriptManager(pool, slog.New(slog.DiscardHandler))
	admin := localAccountContext(t, pool, auth.RoleAdmin)
	input := ScriptInput{Name: "Library", Code: "return 1"}

	script, err := manager.Create(admin, input)
	require.NoError(t, err)

	archived := uuid.New()

	_, err = pool.Exec(t.Context(), `
		insert into reports (id, name, dsl, archived) values
		($1, 'archive', '{"nodes":[
			{"component":"xf.lua","properties":{"script_name":"Library"}},
			{"component":"xf.lua","properties":{"script_name":"Library"}}
		]}', true),
		($2, 'case', '{"nodes":[{"component":"xf.lua","properties":{"script_name":"library"}}]}', false)
	`, archived, uuid.New())
	require.NoError(t, err)

	run := uuid.New()
	principal, _ := auth.PrincipalFrom(admin)

	_, err = pool.Exec(t.Context(), `
		insert into runs (id, kind, state, author_id, snapshot) values
		($1, 'preview', 'queued', $3, '{"scripts":{"Library":"return 1"}}'),
		($2, 'preview', 'failed', $3, '{"scripts":{"Library":"return 1"}}')
	`, run, uuid.New(), principal.AccountID)
	require.NoError(t, err)

	rows, total, err := manager.List(admin, "LIB", 1, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)

	usage := []deps.ScriptUsage{
		{ReportID: archived, ReportName: "archive", Archived: true},
	}

	require.Equal(
		t,
		[]Script{
			{
				ID:       script.ID,
				Name:     input.Name,
				Revision: script.Revision,
				Actions:  script.Actions,
				Usage:    usage,
			},
		},
		rows,
	)

	var inUse *ScriptInUseError

	err = manager.Delete(admin, script.ID, script.Revision)
	require.ErrorAs(t, err, &inUse)
	require.Equal(t, usage, inUse.Reports)
	require.Equal(t, []uuid.UUID{run}, inUse.RunIDs)

	_, err = pool.Exec(
		t.Context(),
		"delete from reports where id = $1",
		archived,
	)
	require.NoError(t, err)

	err = manager.Delete(admin, script.ID, script.Revision)
	require.ErrorAs(t, err, &inUse)
	require.Empty(t, inUse.Reports)
	require.Equal(t, []uuid.UUID{run}, inUse.RunIDs)

	_, err = pool.Exec(
		t.Context(),
		"update runs set state = 'failed' where id = $1",
		run,
	)
	require.NoError(t, err)
	require.NoError(t, manager.Delete(admin, script.ID, script.Revision))

	_, err = manager.Create(
		admin,
		ScriptInput{Name: "library", Code: input.Code},
	)
	require.ErrorIs(t, err, models.ErrAlreadyExist)
}

func TestPostgresScriptCreateRollsBackOnAuditFailure(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	manager := NewScriptManager(pool, slog.New(slog.DiscardHandler))
	admin := localAccountContext(t, pool, auth.RoleAdmin)
	input := ScriptInput{Name: "rollback.lua", Code: "return 2"}

	_, err := pool.Exec(
		admin,
		`alter table audit_events add check (object_key <> 'rollback.lua')`,
	)
	require.NoError(t, err)

	_, err = manager.Create(admin, input)
	require.ErrorContains(t, err, "insert audit event")

	var saved bool

	err = pool.QueryRow(admin, `
		select exists (select from lua_scripts where name = $1)
		    or exists (select from script_names where name_norm = $1)
	`, input.Name).Scan(&saved)
	require.NoError(t, err)
	require.False(t, saved)
}

func TestPostgresScriptNameReservedConcurrently(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	manager := NewScriptManager(pool, slog.New(slog.DiscardHandler))
	admin := localAccountContext(t, pool, auth.RoleAdmin)
	otherAdmin := localAccountContext(t, pool, auth.RoleAdmin)

	start := make(chan struct{})
	results := make(chan error, 2)

	go func() {
		<-start

		_, err := manager.Create(
			admin,
			ScriptInput{Name: "Library", Code: "return 1"},
		)
		results <- err
	}()

	go func() {
		<-start

		_, err := manager.Create(
			otherAdmin,
			ScriptInput{Name: "library", Code: "return 2"},
		)
		results <- err
	}()

	close(start)

	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}

	require.NoError(t, first)
	require.ErrorIs(t, second, models.ErrAlreadyExist)
}

func TestPostgresScriptEmptyCode(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	manager := NewScriptManager(pool, slog.New(slog.DiscardHandler))
	ctx := localAccountContext(t, pool, auth.RoleAdmin)
	input := ScriptInput{Name: "empty"}

	var invalid *auth.ValidationError

	for _, code := range []string{"", " \n\t", "-- строка\n--[[return 1]]"} {
		input.Code = code

		_, err := manager.Create(ctx, input)
		require.ErrorAs(t, err, &invalid)
		require.Equal(t, "empty_code", invalid.Code)
	}

	script, err := manager.Create(
		ctx,
		ScriptInput{Name: input.Name, Code: "return 1"},
	)
	require.NoError(t, err)

	_, err = manager.Update(ctx, script.ID, 1, input)
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "empty_code", invalid.Code)

	_, err = pool.Exec(
		ctx,
		"update script_versions set code=$1 where version=1",
		input.Code,
	)
	require.NoError(t, err)

	old, err := manager.Version(ctx, script.ID, 1)
	require.NoError(t, err)
	require.Equal(t, input.Code, old.Code)

	_, err = manager.Rollback(ctx, script.ID, 1, 1, nil)
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "empty_code", invalid.Code)

	current, err := manager.Get(ctx, script.ID)
	require.NoError(t, err)
	require.Equal(t, script, current)
}

func TestPostgresScriptCommentAndRollback(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	manager := NewScriptManager(pool, slog.New(slog.DiscardHandler))
	ctx := localAccountContext(t, pool, auth.RoleAdmin)
	input := ScriptInput{Name: "history", Code: "return 1"}
	first, err := manager.Create(ctx, input)
	require.NoError(t, err)

	id := first.ID

	input.Comment = new("")

	same, err := manager.Update(ctx, id, 1, input)
	require.NoError(t, err)
	require.Equal(t, first, same)

	input.Comment = new("только комментарий")

	results := make(chan error, 2)

	for range 2 {
		go func() {
			_, updateErr := manager.Update(ctx, id, 1, input)
			results <- updateErr
		}()
	}

	success, stale := <-results, <-results
	if success != nil {
		success, stale = stale, success
	}

	var conflict *models.VersionConflictError

	require.NoError(t, success)
	require.ErrorAs(t, stale, &conflict)
	require.EqualValues(t, 2, conflict.Current)

	second, err := manager.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, input.Comment, second.Comment)

	third, err := manager.Rollback(ctx, id, 2, 1, nil)
	require.NoError(t, err)

	input.Comment = nil
	same, err = manager.Update(ctx, id, 3, input)
	require.NoError(t, err)
	require.Equal(t, third, same)

	input.Comment = new("откат")

	fourth, err := manager.Rollback(ctx, id, 3, 2, input.Comment)
	require.NoError(t, err)

	current, err := manager.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, fourth, current)

	same, err = manager.Update(ctx, id, 4, input)
	require.NoError(t, err)
	require.Equal(t, fourth, same)

	versions, total, err := manager.ListVersions(ctx, id, 5, 0)
	require.NoError(t, err)
	require.Equal(t, 4, total)
	require.Equal(t, input.Comment, versions[0].Comment)
	require.Equal(t, new(int32(2)), versions[0].RollbackFrom)
	require.Equal(t, new(int32(1)), versions[1].RollbackFrom)
	require.Nil(t, versions[2].RollbackFrom)
	require.Nil(t, versions[3].RollbackFrom)

	detail, err := manager.Version(ctx, id, 4)
	require.NoError(t, err)
	require.Equal(t, versions[0].RollbackFrom, detail.RollbackFrom)

	input.Comment = nil

	cleared, err := manager.Update(ctx, id, 4, input)
	require.NoError(t, err)
	require.EqualValues(t, 5, cleared.Revision)
	require.Nil(t, cleared.Comment)

	var updates int

	err = pool.QueryRow(ctx, "select count(*) from audit_events where action='script.update' and result='success'").
		Scan(&updates)
	require.NoError(t, err)
	require.Equal(t, 2, updates)
}

func localAccountContext(
	t *testing.T,
	pool *pgxpool.Pool,
	role string,
) context.Context {
	t.Helper()

	id := uuid.New()
	login := id.String()
	_, err := pool.Exec(t.Context(), `
		insert into accounts (id, login, display_name, source, role, password_hash)
		values ($1, $2, $2, 'local', $3, 'unused')
	`, id, login, role)
	require.NoError(t, err)

	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: id, Login: login, Role: role},
	)

	return audit.WithActor(
		ctx,
		audit.Actor{ID: id, Login: login, Method: audit.MethodToken},
	)
}
