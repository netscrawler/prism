package runqueue

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrInvalidIdempotencyKey означает отсутствующий или некорректный ключ запроса.
	ErrInvalidIdempotencyKey = errors.New("invalid idempotency key")
	// ErrIdempotencyConflict означает, что ключ уже использован для другого запроса.
	ErrIdempotencyConflict = errors.New("idempotency key conflict")
)

// RunRequest описывает выбор пользователя до чтения текущего отчёта.
type RunRequest struct {
	Sample           *SourceSample              `json:"sample,omitempty"`
	SampleRuns       map[string]uuid.UUID       `json:"sample_runs,omitempty"`
	RecipientVersion string                     `json:"recipient_version,omitempty"`
	DeliveryVersion  string                     `json:"delivery_version,omitempty"`
	DraftID          uuid.UUID                  `json:"draft_id,omitzero"`
	Scope            string                     `json:"scope,omitempty"`
	ReportID         uuid.UUID                  `json:"report_id"`
	Mode             string                     `json:"mode"`
	ReportRevision   int64                      `json:"report_revision"`
	Period           *models.PeriodRequest      `json:"period"`
	Params           map[string]json.RawMessage `json:"params,omitempty"`
	ExportNodes      []string                   `json:"export_nodes"`
	Destination      *string                    `json:"destination"`
	Confirm          bool                       `json:"confirm"`
	DSL              json.RawMessage            `json:"dsl,omitempty"`
	PreviewNode      string                     `json:"node_id,omitempty"`
}

// ValidateIdempotencyKey проверяет длину ключа и допустимость его байтов в HTTP и PostgreSQL.
func ValidateIdempotencyKey(key string) error {
	if len(key) < 16 || len(key) > 128 {
		return ErrInvalidIdempotencyKey
	}

	for i := range len(key) {
		if key[i] < ' ' || key[i] > '~' {
			return ErrInvalidIdempotencyKey
		}
	}

	return nil
}

// AcceptIdempotent проверяет актуальные права и принимает новый запрос в одной транзакции Read Committed.
// approve проверяет доступ для каждого запроса, accept вызывается только после проверки ключа.
func (q *Queue) AcceptIdempotent(
	ctx context.Context,
	accountID uuid.UUID,
	key string,
	request RunRequest,
	approve func(context.Context, *sqlcgen.Queries) error,
	accept func(context.Context, *sqlcgen.Queries, RunRequest) (uuid.UUID, error),
) (uuid.UUID, error) {
	if err := ValidateIdempotencyKey(key); err != nil {
		return uuid.Nil, err
	}

	if request.Mode == "test" && request.Destination == nil {
		request.Destination = new("file")
	}

	request.ExportNodes = slices.Clone(request.ExportNodes)
	slices.Sort(request.ExportNodes)

	fingerprint, err := request.fingerprint()
	if err != nil {
		return uuid.Nil, err
	}

	var id uuid.UUID

	err = db.ExecTx(ctx, q.pool, func(tx *sqlcgen.Queries) error {
		if authErr := approve(ctx, tx); authErr != nil {
			return authErr
		}

		var acceptErr error

		id, acceptErr = acceptRunRequest(
			ctx,
			tx,
			accountID,
			key,
			fingerprint[:],
			func() (uuid.UUID, error) {
				return accept(ctx, tx, request)
			},
		)

		return acceptErr
	})
	if err != nil {
		return uuid.Nil, err
	}

	return id, nil
}

func (r RunRequest) fingerprint() ([sha256.Size]byte, error) {
	value, err := json.Marshal(r)
	if err != nil {
		return [sha256.Size]byte{}, fmt.Errorf("marshal run request: %w", err)
	}

	canonical := jsontext.Value(value)
	// Сохраняем точные числа и различие между целочисленной и дробной записью для параметров.
	if err := canonical.Canonicalize(
		jsontext.CanonicalizeRawInts(false),
		jsontext.CanonicalizeRawFloats(false),
	); err != nil {
		return [sha256.Size]byte{}, fmt.Errorf(
			"canonicalize run request: %w",
			err,
		)
	}

	return sha256.Sum256(canonical), nil
}

func acceptRunRequest(
	ctx context.Context,
	tx *sqlcgen.Queries,
	accountID uuid.UUID,
	key string,
	fingerprint []byte,
	accept func() (uuid.UUID, error),
) (uuid.UUID, error) {
	// Пока первый запрос создаёт запуск, повтор ждёт ключ и не занимает место в очереди.
	digest := sha256.Sum256(append(accountID[:], key...))
	lockID := int64(binary.BigEndian.Uint64(digest[:]) >> 1)

	if err := tx.LockRunIdempotencyKey(ctx, lockID); err != nil {
		return uuid.Nil, fmt.Errorf("lock run idempotency key: %w", err)
	}

	account := pgtype.UUID{Bytes: accountID, Valid: true}

	prior, err := tx.ActiveRunIdempotencyKey(
		ctx,
		sqlcgen.ActiveRunIdempotencyKeyParams{
			AccountID: account,
			Key:       key,
		},
	)
	if err == nil {
		if !bytes.Equal(prior.Fingerprint, fingerprint) {
			return uuid.Nil, ErrIdempotencyConflict
		}

		return uuid.UUID(prior.RunID.Bytes), nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("read run idempotency key: %w", err)
	}

	id, err := accept()
	if err != nil {
		return uuid.Nil, err
	}

	saved, err := tx.SaveRunIdempotencyKey(
		ctx,
		sqlcgen.SaveRunIdempotencyKeyParams{
			AccountID: account, Key: key, Fingerprint: fingerprint,
			RunID: pgtype.UUID{Bytes: id, Valid: true},
		},
	)
	if err != nil {
		return uuid.Nil, fmt.Errorf("save run idempotency key: %w", err)
	}

	if saved == 0 {
		return uuid.Nil, ErrIdempotencyConflict
	}

	return id, nil
}
