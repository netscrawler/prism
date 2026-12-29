package auth

import (
	"testing"

	"prism/internal/audit"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestEffectiveExplorationLimits(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	service := NewExplorationLimits(pool)
	admin, user, first, second := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ctx := WithPrincipal(
		t.Context(),
		Principal{AccountID: admin, Role: RoleAdmin},
	)

	ctx = audit.WithActor(
		ctx,
		audit.Actor{ID: admin, Login: "admin", Method: audit.MethodSession},
	)

	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}

	exec(
		`insert into accounts(id,login,role,source) values ($1,'admin','admin','local'),($2,'viewer','viewer','local')`,
		admin,
		user,
	)
	exec(
		`insert into access_groups(id,name,name_norm) values ($1,'A','a'),($2,'B','b')`,
		first,
		second,
	)
	exec(
		`insert into account_groups values ($1,$2),($1,$3)`,
		user,
		first,
		second,
	)

	want := EffectiveLimits{
		QuerySeconds:     300,
		ParallelQueries:  2,
		MemoryBytes:      512 << 20,
		TempBytes:        1 << 30,
		FileBytes:        100 << 20,
		Rows:             100000,
		RetentionSeconds: 86400,
		Sessions:         2,
	}
	check := func() {
		t.Helper()

		got, err := service.Effective(ctx, user)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	check()

	settings, revision, err := service.Get(ctx)
	require.NoError(t, err)

	settings.Global["rows"] = 100
	settings.Groups = []LimitAssignment{
		{
			ID:     first.String(),
			Limits: map[string]int64{"rows": 500, "memory_bytes": 1000},
		},
		{
			ID:     second.String(),
			Limits: map[string]int64{"rows": 300, "sessions": 1},
		},
	}
	settings.Users = []LimitAssignment{
		{ID: user.String(), Limits: map[string]int64{"sessions": 4}},
	}
	_, revision, err = service.Save(ctx, revision, settings)
	require.NoError(t, err)

	want.Rows, want.Sessions, want.MemoryBytes = 300, 4, 1000

	check()

	settings.Users[0].Limits["rows"] = 600
	_, revision, err = service.Save(ctx, revision, settings)
	require.NoError(t, err)

	want.Rows = 600

	check()

	exec(`delete from account_groups where group_id=$1`, first)

	want.MemoryBytes = 512 << 20

	check()

	exec(`delete from accounts where id=$1`, user)

	remaining, current, err := service.Get(ctx)
	require.NoError(t, err)
	require.NotEqual(t, revision, current)
	require.Empty(t, remaining.Users)
	require.Len(t, remaining.Groups, 2)

	_, err = service.Effective(ctx, user)
	require.Error(t, err)
}
