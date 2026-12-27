package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/runqueue"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrViewExpired         = errors.New("view expired")
	ErrViewSuperseded      = errors.New("view superseded")
	ErrViewRevisionChanged = errors.New("view revision changed")
	ErrViewFailed          = errors.New("view failed")
)

// Ключ живёт до перезапуска экземпляра Prism. Прежние ожидания становятся неизвестными.
func newViewCipher() cipher.AEAD {
	var key [32]byte

	if _, err := rand.Read(key[:]); err != nil {
		panic(err)
	}

	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err)
	}

	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}

	return aead
}

func (a *RunAdmission) viewWaitID(observer, reportID, runID uuid.UUID) string {
	sealed := a.waitCipher.Seal(
		nil,
		nil,
		runID[:],
		append(observer[:], reportID[:]...),
	)

	return base64.RawURLEncoding.EncodeToString(sealed)
}

// ViewStatus содержит состояние ожидания, готовый дашборд либо файл вариантов.
type ViewStatus struct {
	NodeID  string
	Live    DashboardLiveAdmission
	Options *sqlcgen.Artifact
}

// ViewStatus читает конкретный расчёт без повторной постановки или отмены view.
func (a *RunAdmission) ViewStatus(
	ctx context.Context,
	reportID uuid.UUID,
	waitID string,
) (ViewStatus, error) {
	var result ViewStatus

	sealedSize := len(uuid.Nil) + a.waitCipher.Overhead()
	if len(waitID) != base64.RawURLEncoding.EncodedLen(sealedSize) {
		return result, models.ErrNotFound
	}

	sealed, decodeErr := base64.RawURLEncoding.Strict().DecodeString(waitID)
	if decodeErr != nil {
		return result, models.ErrNotFound
	}

	err := db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		access, err := visibleReportForView(ctx, q, reportID)
		if errors.Is(err, auth.ErrPermissionDenied) {
			return models.ErrNotFound
		}

		if err != nil {
			return err
		}

		report, account := access.report, access.account

		raw, err := a.waitCipher.Open(
			nil,
			nil,
			sealed,
			append(account.AccountID[:], reportID[:]...),
		)
		if err != nil {
			return models.ErrNotFound
		}

		runID := pgtype.UUID{Bytes: [16]byte(raw), Valid: true}
		row, err := q.GetViewStatus(
			ctx,
			sqlcgen.GetViewStatusParams{
				RunID:     runID,
				ReportID:  report.ID,
				AccountID: pgtype.UUID{Bytes: account.AccountID, Valid: true},
			},
		)

		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("read view status: %w", err)
		}

		switch {
		case row.Revision != report.Revision:
			return ErrViewRevisionChanged
		case row.Superseded:
			return ErrViewSuperseded
		case row.Pending:
			result.Live.WaitID = waitID
			result.Live.Refreshing = true

		// До публикации expires_at задаёт резерв, срок результата отсчитывается от завершения.
		case row.Expired:
			return ErrViewExpired
		case row.CacheState != "succeeded":
			return ErrViewFailed
		case strings.HasPrefix(row.NodeID, runqueue.ParameterOptionsTarget("")):
			if row.Format != "json" {
				return ErrViewFailed
			}

			result.Options = &sqlcgen.Artifact{
				ID:        row.ArtifactID,
				RunID:     runID,
				Format:    row.Format,
				ExpiresAt: row.ExpiresAt,
				SizeBytes: row.SizeBytes,
			}

		default:
			result.NodeID, result.Live.OutputView = strings.CutPrefix(
				row.NodeID,
				outputViewPrefix,
			)
			result.Live.GeneratedAt = row.GeneratedAt.Time
			result.Live.Revision = row.Revision
			result.Live.ResultID = uuid.UUID(row.ID.Bytes)
			result.Live.NoData = !row.ArtifactID.Valid
		}

		return nil
	})

	return result, err
}
