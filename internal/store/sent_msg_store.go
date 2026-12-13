package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SentMsgStore сохраняет отправленные сообщения и управляет их удалением
// после окончания дня.
type SentMsgStore struct {
	// pool содержит пул подключений PostgreSQL для операций хранилища.
	pool *pgxpool.Pool
	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
	// log записывает события и ошибки хранилища.
	log *slog.Logger
}

// txOptsBeginner открывает транзакцию с заданным уровнем изоляции.
type txOptsBeginner interface {
	// BeginTx открывает транзакцию с указанными настройками.
	BeginTx(ctx context.Context, txOptions pgx.TxOptions) (pgx.Tx, error)
}

// NewSentMsgStore создаёт хранилище отправленных сообщений поверх пула PostgreSQL.
func NewSentMsgStore(pool *pgxpool.Pool, log *slog.Logger) *SentMsgStore {
	return &SentMsgStore{
		pool: pool,
		q:    sqlcgen.New(pool),
		log:  log.With(slog.Any("module", "store.sent_msg")),
	}
}

// SaveTgMsg сохраняет сообщения по одному без общей транзакции: ошибка
// отдельной записи не прерывает обработку остальных сообщений. Все ошибки
// объединяются и возвращаются после обработки пачки.
func (s *SentMsgStore) SaveTgMsg(
	ctx context.Context,
	reportName string,
	msgs []models.SentMessage,
) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("save sent message: %w", err)
	}

	var saveErr error

	for _, msg := range msgs {
		threadID, err := checkedInt32(msg.ThreadID)
		if err != nil {
			saveErr = errors.Join(
				saveErr,
				fmt.Errorf("sent message thread ID: %w", err),
			)

			continue
		}

		err = s.q.InsertSentMessage(ctx, sqlcgen.InsertSentMessageParams{
			ChatID:       msg.ChatID,
			ThreadID:     threadID,
			MessageID:    int64(msg.MessageID),
			MessageIDStr: msg.MessageIDStr,
			Title:        msg.Title,
			SentAt:       pgtype.Timestamptz{Time: msg.Time, Valid: true},
			ReportName:   reportName,
			ChType:       msg.ChType,
		})
		if err != nil {
			saveErr = errors.Join(saveErr, err)
		}
	}

	return saveErr
}

// WithLockedMsgsToDelete блокирует ещё не удалённые сообщения (select ... for
// update skip locked) в рамках одной транзакции и вызывает fn для каждого.
// Колбэк решает, нужно ли помечать сообщение удалённым; блокировка
// удерживается до завершения обработки всех выбранных сообщений.
func (s *SentMsgStore) WithLockedMsgsToDelete(
	ctx context.Context,
	fn func(ctx context.Context, msg models.SentMessage) (markDeleted bool),
) error {
	return s.withLockedMsgsToDeleteWithPool(ctx, s.pool, fn)
}

// RemoveDeletedMessages физически удаляет сообщения, уже помеченные
// deleted = true, и возвращает количество удалённых строк. Операция
// использует уровень изоляции ReadCommitted.
func (s *SentMsgStore) RemoveDeletedMessages(
	ctx context.Context,
) (int64, error) {
	return s.removeDeletedMessagesWithPool(ctx, s.pool)
}

// MarkEndOfDayMsgDeleted помечает удалённым (без физического удаления)
// последнее за вчерашний день сообщение на пару report_name+chat_id — оно
// остаётся видимым в чате как финальный отчёт за день. Если открыть
// транзакцию не удалось, запрос выполняется без неё, чтобы временная ошибка
// открытия транзакции не останавливала ежедневную очистку.
func (s *SentMsgStore) MarkEndOfDayMsgDeleted(ctx context.Context) error {
	return s.markEndOfDayMsgDeletedWithPool(ctx, s.pool)
}

// withLockedMsgsToDeleteWithPool обрабатывает сообщения под блокировкой в транзакции с переданным пулом.
func (s *SentMsgStore) withLockedMsgsToDeleteWithPool(
	ctx context.Context,
	pool txBeginner,
	fn func(ctx context.Context, msg models.SentMessage) (markDeleted bool),
) error {
	return ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		rows, err := q.LoadSentMsgsToDeleteForUpdate(ctx)
		if err != nil {
			return fmt.Errorf("load messages to delete: %w", err)
		}

		for _, row := range rows {
			msg := mapSentMsgToDeleteRow(row)

			if !fn(ctx, msg) {
				continue
			}

			// Ошибка здесь возвращается, а не логируется: она обрывает всю
			// ExecTx и приводит к rollback — что произошло бы в реальном
			// Postgres в любом случае, т.к. ошибка внутри транзакции делает
			// недействительными все последующие операторы вплоть до commit.
			// Возврат ошибки раньше просто не даёт выполнить заведомо
			// обречённые запросы для оставшихся строк. Вызывающий код
			// (Deleter.delete) сам логирует итоговую ошибку.
			//nolint:gosec // ids fit int32, see schema
			if err := q.MarkSentMsgDeleted(ctx, int32(msg.ID)); err != nil {
				return fmt.Errorf("mark deleted id=%d: %w", msg.ID, err)
			}
		}

		return nil
	})
}

// removeDeletedMessagesWithPool удаляет помеченные сообщения через переданный пул и возвращает число строк.
func (s *SentMsgStore) removeDeletedMessagesWithPool(
	ctx context.Context,
	pool txOptsBeginner,
) (int64, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}

	defer func() {
		if rollbackErr := tx.Rollback(
			ctx,
		); rollbackErr != nil &&
			!errors.Is(rollbackErr, pgx.ErrTxClosed) {
			s.log.ErrorContext(
				ctx,
				"rollback failed",
				slog.Any("error", rollbackErr),
			)
		}
	}()

	removed, err := sqlcgen.New(tx).DeleteAllMarkedSentMessages(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete marked messages: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit tx: %w", err)
	}

	return removed, nil
}

// markEndOfDayMsgDeletedWithPool помечает вчерашние итоговые сообщения удалёнными через переданный пул.
func (s *SentMsgStore) markEndOfDayMsgDeletedWithPool(
	ctx context.Context,
	pool txOptsBeginner,
) error {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		s.log.ErrorContext(
			ctx,
			"begin tx failed, continue without tx",
			slog.Any("error", err),
		)

		return s.q.MarkEndOfDayMsgDeleted(ctx)
	}

	defer func() {
		if rollbackErr := tx.Rollback(
			ctx,
		); rollbackErr != nil &&
			!errors.Is(rollbackErr, pgx.ErrTxClosed) {
			s.log.ErrorContext(
				ctx,
				"rollback failed",
				slog.Any("error", rollbackErr),
			)
		}
	}()

	if err := sqlcgen.New(tx).MarkEndOfDayMsgDeleted(ctx); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// mapSentMsgToDeleteRow преобразует строку БД в отправленное сообщение для удаления.
func mapSentMsgToDeleteRow(
	row sqlcgen.LoadSentMsgsToDeleteForUpdateRow,
) models.SentMessage {
	return models.SentMessage{
		ID:           int64(row.ID),
		ChatID:       row.ChatID,
		ThreadID:     int(row.ThreadID),
		MessageID:    int(row.MessageID),
		MessageIDStr: row.MessageIDStr,
		Title:        row.Title,
		Time:         row.SentAt.Time,
		Deleted:      row.Deleted,
		ChType:       row.ChType,
	}
}
