package integration

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	"prism/internal/audit"
	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	"prism/internal/pkg/secret"
	"prism/internal/testpostgres"

	"github.com/stretchr/testify/require"
)

func TestPostgresSettings(t *testing.T) {
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{Login: "admin", Method: audit.MethodSession},
	)
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	s := New(pool, key)
	mail := smtp.Config{
		Host:     "mail.test",
		Port:     "465",
		Email:    "a@example.test",
		Password: "original-secret",
	}
	share := smb.Config{
		Active:   true,
		Address:  "host:445",
		User:     "a",
		Password: "smb-secret",
		Share:    "public",
	}

	var opened smb.Config

	open := func(c smb.Config) error {
		opened = c

		return nil
	}
	probes := 0

	s.probe = func(_ context.Context, cfg Settings, pass secret.String) error {
		probes++

		require.NotEmpty(t, pass)

		if cfg.Host == "broken.test" {
			return errors.New("private reason")
		}

		return nil
	}
	_, err = New(pool, nil).Startup(ctx, mail, share, open, &Bots{})
	require.ErrorIs(t, err, ErrKey)

	bad := share

	bad.User = ""
	_, err = s.Startup(ctx, mail, bad, open, &Bots{})
	require.ErrorIs(t, err, ErrInvalid)

	var count int

	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from integration_settings").
			Scan(&count),
	)
	require.Zero(t, count)

	applied, err := s.Startup(ctx, mail, share, open, &Bots{})
	require.NoError(t, err)
	require.Equal(t, mail, applied)
	require.Equal(t, share, opened)

	state, err := s.Get(ctx, "smtp")
	require.NoError(t, err)
	require.True(t, state.Active.HasPassword)
	require.Nil(t, state.Pending)

	before := probes
	input := Input{
		Enabled: new(true),
		Host:    "other.test",
		Port:    mail.Port,
		Email:   mail.Email,
	}

	_, err = s.Check(ctx, "smtp", state.Revision, input)
	require.ErrorIs(t, err, ErrPasswordRequired)

	_, err = s.Save(ctx, "smtp", state.Revision, input)
	require.ErrorIs(t, err, ErrPasswordRequired)
	require.Equal(t, before, probes)

	input.Host = mail.Host
	_, err = s.Check(ctx, "smtp", state.Revision, input)
	require.NoError(t, err)

	input.Host = "broken.test"
	input.Password = "replacement-secret"
	_, err = s.Save(ctx, "smtp", state.Revision, input)
	require.ErrorIs(t, err, ErrCheck)

	input.Host = "other.test"

	next, err := s.Save(ctx, "smtp", state.Revision, input)
	require.NoError(t, err)
	require.Equal(t, mail.Host, next.Active.Host)
	require.Equal(t, input.Host, next.Pending.Host)
	require.Greater(t, next.Revision, state.Revision)

	stale, err := s.Save(ctx, "smtp", state.Revision, input)
	require.ErrorIs(t, err, ErrConflict)
	require.Equal(t, next.Revision, stale.Revision)

	snapshot, err := json.Marshal(next)
	require.NoError(t, err)
	require.NotContains(t, string(snapshot), "secret")

	var stored string

	require.NoError(
		t,
		pool.QueryRow(ctx, `select string_agg(row_to_json(i)::text,'') ||
 (select string_agg(row_to_json(a)::text,'') from audit_events a)
 from integration_settings i`).Scan(&stored),
	)
	require.NotContains(t, stored, "secret")
	require.Contains(t, stored, "integration.update")

	applied, err = New(pool, nil).Startup(ctx, mail, share, open, &Bots{})
	require.NoError(t, err)
	require.Empty(t, applied)

	failed, err := s.Get(ctx, "smtp")
	require.NoError(t, err)
	require.Equal(t, "key_unavailable", failed.ErrorCode)
	require.Equal(t, next.Pending, failed.Pending)

	applied, err = s.Startup(
		ctx,
		smtp.Config{Host: "incomplete"},
		bad,
		open,
		&Bots{},
	)
	require.NoError(t, err)
	require.Equal(t, input.Host, applied.Host)
	require.Equal(t, input.Password, applied.Password.Value())

	current, err := s.Get(ctx, "smtp")
	require.NoError(t, err)
	require.Empty(t, current.ErrorCode)
	require.Nil(t, current.Pending)

	repeated, restartErr := s.Startup(ctx, mail, share, open, &Bots{})
	require.NoError(t, restartErr)
	require.Equal(t, applied, repeated)

	stale, err = s.Check(ctx, "smtp", next.Revision, input)
	require.ErrorIs(t, err, ErrConflict)
	require.Equal(t, current.Revision, stale.Revision)

	_, err = s.Save(ctx, "smtp", current.Revision, Input{Enabled: new(false)})
	require.NoError(t, err)

	applied, err = s.Startup(ctx, mail, share, open, &Bots{})
	require.NoError(t, err)
	require.Empty(t, applied)

	_, err = pool.Exec(
		ctx,
		`update integration_settings set active=jsonb_set(active,'{address}','"other:445"') where channel='smb'`,
	)
	require.NoError(t, err)

	opened = smb.Config{}
	_, err = s.Startup(ctx, mail, share, open, &Bots{})
	require.NoError(t, err)
	require.Empty(t, opened)

	failed, err = s.Get(ctx, "smb")
	require.NoError(t, err)
	require.Equal(t, "key_unavailable", failed.ErrorCode)
}

func TestPostgresConcurrentSaveAndRecovery(t *testing.T) {
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{Login: "admin", Method: audit.MethodToken},
	)
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	s := New(pool, key)

	_, err = s.Startup(ctx, smtp.Config{}, smb.Config{}, nil, &Bots{})
	require.NoError(t, err)

	input := Input{
		Enabled:  new(true),
		Address:  "server:445",
		User:     "reader",
		Share:    "docs",
		Password: "private",
	}
	// Вторая запись успевает завершиться во время сетевой проверки первой.
	s.probe = func(context.Context, Settings, secret.String) error {
		s.probe = func(context.Context, Settings, secret.String) error { return nil }

		_, e := s.Save(ctx, "smb", 1, input)

		return e
	}

	losing := input

	losing.Share = "losing"

	result, err := s.Save(ctx, "smb", 1, losing)
	require.ErrorIs(t, err, ErrConflict)
	require.Equal(t, input.Share, result.Pending.Share)
	require.False(t, result.Active.Enabled)

	_, err = s.Startup(
		ctx,
		smtp.Config{},
		smb.Config{},
		func(c smb.Config) error {
			require.Equal(t, input.Share, c.Share)

			return errors.New("private reason")
		},
		&Bots{},
	)
	require.NoError(t, err)

	failed, err := s.Get(ctx, "smb")
	require.NoError(t, err)
	require.Equal(t, "check_failed", failed.ErrorCode)
	require.Equal(t, result.Pending, failed.Pending)
	require.Equal(t, result.Active, failed.Active)

	input.Share = "replacement"

	pending, err := s.Save(ctx, "smb", failed.Revision, input)
	require.NoError(t, err)
	require.Equal(t, failed.ErrorCode, pending.ErrorCode)

	_, err = s.Startup(
		ctx,
		smtp.Config{},
		smb.Config{},
		func(c smb.Config) error {
			require.Equal(t, input.Share, c.Share)

			return nil
		},
		&Bots{},
	)
	require.NoError(t, err)

	active, err := s.Get(ctx, "smb")
	require.NoError(t, err)
	require.Empty(t, active.ErrorCode)
	require.Nil(t, active.Pending)
	require.Equal(t, pending.Pending, active.Active)

	var opened smb.Config

	_, err = s.Startup(
		ctx,
		smtp.Config{},
		smb.Config{},
		func(c smb.Config) error {
			opened = c

			return nil
		},
		&Bots{},
	)
	require.NoError(t, err)
	require.Equal(t, input.Share, opened.Share)

	off := Input{Enabled: new(false)}

	_, err = s.Check(ctx, "smb", active.Revision, off)
	require.NoError(t, err)

	disabled, err := s.Save(ctx, "smb", active.Revision, off)
	require.NoError(t, err)
	require.True(t, disabled.Active.Enabled)
	require.False(t, disabled.Pending.Enabled)

	_, err = s.Startup(ctx, smtp.Config{}, opened, func(smb.Config) error {
		t.Fatal("disabled SMB must not reconnect")

		return nil
	}, &Bots{})
	require.NoError(t, err)
}

func TestPostgresAuditFailureRollsBackSave(t *testing.T) {
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{Login: "admin", Method: audit.MethodSession},
	)
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	s := New(pool, nil)
	_, err := s.Startup(ctx, smtp.Config{}, smb.Config{}, nil, &Bots{})
	require.NoError(t, err)

	off := Input{Enabled: new(false)}
	state, err := s.Save(ctx, "smtp", 1, off)
	require.NoError(t, err)

	var old, newValue int64

	require.NoError(
		t,
		pool.QueryRow(ctx, `select (details->'revision'->>'old')::bigint,
   (details->'revision'->>'new')::bigint from audit_events where action='integration.update'`).Scan(&old, &newValue),
	)
	require.Equal(t, int64(1), old)
	require.Equal(t, state.Revision, newValue)

	_, err = pool.Exec(
		ctx,
		`alter table audit_events add constraint reject_writes check (false) not valid`,
	)
	require.NoError(t, err)

	_, err = s.Save(ctx, "smtp", state.Revision, off)
	require.Error(t, err)

	unchanged, err := s.Get(ctx, "smtp")
	require.NoError(t, err)
	require.Equal(t, state, unchanged)
}
