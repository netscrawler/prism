package service

import (
	"log/slog"
	"testing"

	"support_bot/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestReportWriterRejectsActiveCreateBeforeInserting(t *testing.T) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	id := uuid.New()

	pool.ExpectBegin()
	pool.ExpectQuery("LockAccountForMutation").
		WithArgs(pgtype.UUID{Bytes: id, Valid: true}).
		WillReturnRows(pgxmock.NewRows([]string{
			"role",
			"source",
			"permissions",
			"disabled",
			"must_change_password",
			"ad_denied",
			"ad_checked_at",
		}).AddRow(auth.RoleEditor, "local", []string{}, false, false, false, pgtype.Timestamptz{}))
	pool.ExpectRollback()

	writer := NewReportWriter(pool, nil, slog.New(slog.DiscardHandler))
	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: id, Role: auth.RoleEditor},
	)

	_, err = writer.Create(
		ctx,
		ReportInput{
			DSL: writeValidationDSL(httpReportSource, `"active":true,`),
		},
	)

	var invalid *ReportValidationError

	require.ErrorAs(t, err, &invalid)
	require.Len(t, invalid.Result.Fields, 1)
	require.Equal(
		t,
		"initially_inactive_required",
		invalid.Result.Fields[0].Code,
	)
	require.NoError(t, pool.ExpectationsWereMet())
}
