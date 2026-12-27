package runqueue

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"prism/internal/artifact"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/params"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	viewSupersededCode    = "view_superseded"
	viewSupersededMessage = "Запуск отменён новым живым запросом."
)

// ViewFilter содержит проверенные сервером фильтры живого дашборда.
type ViewFilter struct {
	PrivateAuthor uuid.UUID
	Files         *artifact.Store
	NodeID        string
	TTL           time.Duration
	Period        *models.ResolvedPeriod
	Params        params.Values
}

// ParameterOptionsTarget отделяет ключ вариантов параметра от ID HTML-узлов.
func ParameterOptionsTarget(name string) string { return "options:" + name }

// OptionsRun читает состояние запуска для ожидающего запроса вариантов.
func (q *Queue) OptionsRun(
	ctx context.Context,
	id uuid.UUID,
) (sqlcgen.GetOptionsRunRow, error) {
	return sqlcgen.New(q.pool).
		GetOptionsRun(ctx, pgtype.UUID{Bytes: id, Valid: true})
}

// ViewAdmission содержит доступный результат и ID незавершённого запуска для его автора.
type ViewAdmission struct {
	GeneratedAt time.Time
	Refreshing  bool
	RunID       uuid.UUID
	PendingRun  uuid.UUID `json:"-"`
	ResultID    uuid.UUID
	NoData      bool
}

// ViewResult описывает построенный HTML или успешную проверку без данных.
type ViewResult struct {
	ArtifactID   uuid.UUID
	ScriptHashes []string
	ClickMap     []byte
}

func publishViewResult(
	ctx context.Context,
	tx *sqlcgen.Queries,
	runID pgtype.UUID,
	finished time.Time,
	result ViewResult,
) error {
	if _, err := tx.PublishLiveResult(ctx, sqlcgen.PublishLiveResultParams{
		RunID:    runID,
		Finished: pgtype.Timestamptz{Time: finished, Valid: true},
		ArtifactID: pgtype.UUID{
			Bytes: result.ArtifactID,
			Valid: result.ArtifactID != uuid.Nil,
		},
		ScriptHashes: result.ScriptHashes,
		ClickMap:     result.ClickMap,
	}); err != nil {
		return fmt.Errorf("publish live result: %w", err)
	}

	return nil
}

// LookupView проверяет кеш и склейку до закрепления зависимостей нового запуска.
func (q *Queue) LookupView(
	ctx context.Context,
	tx *sqlcgen.Queries,
	run sqlcgen.Run,
	filter ViewFilter,
) (ViewAdmission, bool, error) {
	_, current, err := lookupView(ctx, tx, run, filter)
	if err != nil {
		return ViewAdmission{}, false, err
	}

	if !current.Fresh && !current.PendingActive {
		return ViewAdmission{}, false, nil
	}

	return viewAdmission(current, run.AuthorID), true, nil
}

// EnqueueView находит или создаёт запуск после проверки доступа, в транзакции вызывающего.
func (q *Queue) EnqueueView(
	ctx context.Context,
	tx *sqlcgen.Queries,
	run sqlcgen.Run,
	filter ViewFilter,
) (ViewAdmission, error) {
	if err := tx.LockRunEnqueue(ctx); err != nil {
		return ViewAdmission{}, fmt.Errorf("lock run queue: %w", err)
	}

	key, current, err := lookupView(ctx, tx, run, filter)
	if err != nil {
		return ViewAdmission{}, err
	}

	reply := viewAdmission(current, run.AuthorID)
	if current.Fresh || current.PendingActive {
		return reply, nil
	}

	if q.concurrency/2 == 0 {
		return ViewAdmission{}, ErrQueueFull
	}

	pending, err := tx.CountQueuedRunsExceptAuthorView(ctx, run.AuthorID)
	if err != nil {
		return ViewAdmission{}, fmt.Errorf(
			"count queued runs for view: %w",
			err,
		)
	}

	if pending >= int64(q.queueSize) {
		return ViewAdmission{}, ErrQueueFull
	}

	if supersedeErr := tx.SupersedeAuthorViews(
		ctx,
		sqlcgen.SupersedeAuthorViewsParams{
			AuthorID:     run.AuthorID,
			ErrorCode:    viewSupersededCode,
			ErrorMessage: viewSupersededMessage,
		},
	); supersedeErr != nil {
		return ViewAdmission{}, fmt.Errorf(
			"supersede author's views: %w",
			supersedeErr,
		)
	}

	if current.PendingRunID.Valid {
		if retireErr := tx.RetirePendingLiveResult(
			ctx,
			current.PendingRunID,
		); retireErr != nil {
			return ViewAdmission{}, fmt.Errorf(
				"retire unfinished live result: %w",
				retireErr,
			)
		}
	}

	run.Kind = string(models.RunKindView)

	runID, err := insertLocked(ctx, tx, run)
	if err != nil {
		return ViewAdmission{}, err
	}

	if err = tx.ReserveLiveResult(ctx, sqlcgen.ReserveLiveResultParams{
		ID:        pgtype.UUID{Bytes: uuid.New(), Valid: true},
		LiveKey:   key[:],
		RunID:     pgtype.UUID{Bytes: runID, Valid: true},
		ReportID:  run.ReportID,
		Revision:  *run.ReportRevision,
		NodeID:    filter.NodeID,
		Retention: liveInterval(filter.TTL + time.Hour),
	}); err != nil {
		return ViewAdmission{}, fmt.Errorf("reserve live result: %w", err)
	}

	reply.Refreshing = true
	reply.RunID = runID
	reply.PendingRun = runID

	return reply, nil
}

// viewContext следит за отменой, которую может записать другой процесс.
func viewContext(
	parent context.Context,
	queries *sqlcgen.Queries,
	id pgtype.UUID,
) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	cancellationRequested := func() bool {
		attempt, stop := context.WithTimeout(ctx, dbTimeout)
		defer stop()

		requested, err := queries.ViewCancelRequested(attempt, id)

		return requested || errors.Is(err, pgx.ErrNoRows)
	}

	if cancellationRequested() {
		cancel()

		return ctx, cancel
	}

	go func() {
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if cancellationRequested() {
					cancel()

					return
				}
			}
		}
	}()

	return ctx, cancel
}

func applyViewCancellation(
	ctx context.Context,
	tx *sqlcgen.Queries,
	id pgtype.UUID,
	result *Result,
) error {
	requested, err := tx.LockViewRunCancellation(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errRunNotRunning
	}

	if err != nil {
		return fmt.Errorf("lock view cancellation: %w", err)
	}

	if requested {
		*result = Result{
			State: string(
				models.RunStatusCancelled,
			),
			ErrorCode:    viewSupersededCode,
			ErrorMessage: viewSupersededMessage,
			Nodes:        result.Nodes,
			AfterCommit:  result.AfterCommit,
		}
	}

	return nil
}

func lookupView(
	ctx context.Context,
	tx *sqlcgen.Queries,
	run sqlcgen.Run,
	filter ViewFilter,
) ([sha256.Size]byte, sqlcgen.LookupLiveResultRow, error) {
	if !run.ReportID.Valid || run.ReportRevision == nil || !run.AuthorID.Valid {
		return [sha256.Size]byte{}, sqlcgen.LookupLiveResultRow{}, errRunResult
	}

	key, err := viewKey(run.ReportID.Bytes, *run.ReportRevision, filter)
	if err != nil {
		return key, sqlcgen.LookupLiveResultRow{}, fmt.Errorf(
			"encode live key: %w",
			err,
		)
	}

	current, err := tx.LookupLiveResult(ctx, sqlcgen.LookupLiveResultParams{
		Ttl:     liveInterval(filter.TTL),
		LiveKey: key[:],
	})
	if err != nil {
		return key, current, fmt.Errorf("lookup live result: %w", err)
	}

	// Проверяем также при повторном поиске под блокировкой очереди.
	if filter.Files != nil && current.ArtifactID.Valid {
		file, openErr := filter.Files.Open(sqlcgen.Artifact{
			RunID: current.ResultRunID, ID: current.ArtifactID,
			ExpiresAt: current.ExpiresAt, SizeBytes: current.SizeBytes,
		}, time.Now())
		if openErr != nil || file.Close() != nil {
			current.ResultID = pgtype.UUID{}
			current.Fresh = false
		}
	}

	return key, current, nil
}

func viewAdmission(
	current sqlcgen.LookupLiveResultRow,
	author pgtype.UUID,
) ViewAdmission {
	reply := ViewAdmission{
		Refreshing: !current.Fresh && current.PendingActive,
		ResultID:   uuid.UUID(current.ResultID.Bytes),
		NoData:     current.NoData,
	}
	if current.Fresh {
		reply.GeneratedAt = current.GeneratedAt.Time
	}

	if reply.Refreshing {
		reply.PendingRun = uuid.UUID(current.PendingRunID.Bytes)
		if current.PendingAuthorID == author {
			reply.RunID = reply.PendingRun
		}
	}

	return reply
}

func liveInterval(duration time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: duration.Microseconds(), Valid: true}
}

func viewKey(
	reportID uuid.UUID,
	revision int64,
	filter ViewFilter,
) ([sha256.Size]byte, error) {
	input := struct {
		PrivateAuthor uuid.UUID `json:",omitzero"`
		ReportID      uuid.UUID
		Revision      int64
		NodeID        string
		From          time.Time
		To            time.Time
		Timezone      string
		Params        params.Values
	}{
		PrivateAuthor: filter.PrivateAuthor,
		ReportID:      reportID,
		Revision:      revision,
		NodeID:        filter.NodeID,
		Params:        filter.Params,
	}
	if filter.Period != nil {
		input.From, input.To = filter.Period.From, filter.Period.To
		input.Timezone = filter.Period.TZ
	}

	raw, err := json.Marshal(
		input,
		json.Deterministic(true),
		json.WithMarshalers(
			json.MarshalFunc(func(value time.Time) ([]byte, error) {
				return value.UTC().MarshalJSON()
			}),
		),
	)

	return sha256.Sum256(raw), err
}
