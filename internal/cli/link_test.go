package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestLinkInvalidArgs(t *testing.T) {
	t.Parallel()

	open := func(context.Context, string) (linkStore, func(), error) {
		t.Fatal("invalid arguments opened a database")

		return nil, nil, nil
	}

	require.Error(t, linkCreate(t.Context(), open, io.Discard, nil))
	require.Error(
		t,
		linkCreate(
			t.Context(),
			open,
			io.Discard,
			[]string{"-report", "r", "-ttl", "-1h"},
		),
	)
	require.Error(
		t,
		linkRevoke(t.Context(), open, io.Discard, []string{"not-an-id"}),
	)
}

func TestPostgresLinkCLI(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := audit.WithActor(t.Context(), ctlActor())
	dailyID := uuid.New()
	_, err := pool.Exec(
		ctx,
		`insert into reports (id, name, dsl, active, archived) values
		($1, 'daily', '{"schema_version":2}', true, false),
		($2, 'required', '{"schema_version":2,"parameters":[{"name":"region","type":"string","required":true}]}', true, false),
		($3, 'inactive', '{"schema_version":2}', false, false),
		($4, 'archived', '{"schema_version":2}', false, true)`,
		dailyID,
		uuid.New(),
		uuid.New(),
		uuid.New(),
	)
	require.NoError(t, err)

	linkDB := &cliLinkStore{
		service.NewReportWriter(pool, slog.Default()),
		service.NewReportReader(pool),
	}
	open := func(context.Context, string) (linkStore, func(), error) { return linkDB, func() {}, nil }

	for _, name := range []string{"missing", "required", "inactive", "archived"} {
		require.Error(
			t,
			linkCreate(ctx, open, io.Discard, []string{"-report", name}),
			name,
		)
	}

	var out bytes.Buffer

	require.NoError(
		t,
		linkCreate(
			ctx,
			open,
			&out,
			[]string{"-report", "daily", "-ttl", "168h"},
		),
	)

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 2)

	id, err := uuid.Parse(lines[0])
	require.NoError(t, err)

	secret, ok := strings.CutPrefix(lines[1], "/api/v1/public/report/")
	require.True(t, ok)

	token, err := base64.RawURLEncoding.Strict().DecodeString(secret)
	require.NoError(t, err)
	require.Len(t, token, 32)

	digest := sha256.Sum256(token)

	q := sqlcgen.New(pool)
	row, err := q.GetPublicLinkByHash(ctx, digest[:])
	require.NoError(t, err)
	require.Equal(t, id, uuid.UUID(row.ID.Bytes))
	require.Equal(t, dailyID, uuid.UUID(row.ReportID.Bytes))
	require.False(t, row.AuthorID.Valid)

	actor, _ := audit.ActorFrom(ctx)
	require.Equal(t, &actor.Login, row.AuthorLogin)
	require.True(t, row.ExpiresAt.Valid)
	require.WithinDuration(
		t,
		row.CreatedAt.Time.Add(168*time.Hour),
		row.ExpiresAt.Time,
		time.Second,
	)

	var generated int

	generator := service.NewReport(
		pool,
		nil,
		func(_ context.Context, _ models.Report, _ runqueue.PublicAdmission) (models.Data, error) {
			generated++

			return models.Data{}, nil
		},
	)

	_, err = generator.GenerateReport(ctx, digest, nil)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"update public_links set expires_at = now() - interval '1 minute' where id = $1",
		id,
	)
	require.NoError(t, err)

	_, err = generator.GenerateReport(ctx, digest, nil)
	require.ErrorIs(t, err, models.ErrLinkExpired)

	_, err = pool.Exec(
		ctx,
		"update public_links set expires_at = null where id = $1",
		id,
	)
	require.NoError(t, err)

	out.Reset()
	require.NoError(
		t,
		linkList(ctx, open, &out, []string{"-report", "missing"}),
	)
	require.NotContains(t, out.String(), id.String())

	require.NoError(t, linkRevoke(ctx, open, io.Discard, []string{id.String()}))

	_, err = generator.GenerateReport(ctx, digest, nil)
	require.ErrorIs(t, err, models.ErrLinkExpired)
	require.Equal(t, 1, generated)
	require.ErrorContains(
		t,
		linkRevoke(ctx, open, io.Discard, []string{uuid.NewString()}),
		"link not found",
	)

	out.Reset()
	require.NoError(t, linkList(ctx, open, &out, []string{"-report", "daily"}))
	require.Contains(t, out.String(), id.String())
	require.Contains(t, out.String(), actor.Login)
	require.Contains(t, out.String(), "отозвана")
	require.NotContains(t, out.String(), secret)
	require.Len(t, strings.Split(strings.TrimSpace(out.String()), "\n"), 2)
}
