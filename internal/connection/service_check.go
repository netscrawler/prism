package connection

import (
	"context"
	"errors"
	"time"

	"prism/internal/audit"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
)

// CheckResult содержит время проверки и безопасный код сбоя источника.
type CheckResult struct {
	LatencyMS int64
	Code      CheckError
}

// TestSaved проверяет текущее подключение из активного источника.
func (s *Service) TestSaved(
	ctx context.Context,
	id uuid.UUID,
) (CheckResult, error) {
	row, err := managedConnection(ctx, s.source.store.q, id)
	if err != nil {
		return CheckResult{}, err
	}

	if row.Mask&2 == 0 || !row.LinkAllowed {
		return CheckResult{}, ErrForbidden
	}

	entry, err := s.source.store.decodeEntry(row.Connection)
	if err != nil {
		return CheckResult{}, err
	}

	return s.testConnection(ctx, id.String(), entry.Kind, entry.Config)
}

// TestUnsaved проверяет переданные настройки без сохранения подключения.
func (s *Service) TestUnsaved(
	ctx context.Context,
	input WriteInput,
) (CheckResult, error) {
	if err := checkEditor(ctx, s.source.store.q); err != nil {
		return CheckResult{}, err
	}

	cfg, err := prepareConnectionInput(input, nil, func(name string) error {
		return checkGrafana(ctx, s.source.store.q, name)
	})
	if err != nil {
		return CheckResult{}, err
	}

	return s.testConnection(ctx, "", input.Kind, cfg)
}

func (s *Service) testConnection(
	ctx context.Context,
	objectKey string,
	kind Kind,
	cfg any,
) (CheckResult, error) {
	if _, ok := audit.ActorFrom(ctx); !ok {
		return CheckResult{}, errCheckAudit
	}

	start := time.Now()
	err := kind.Test(ctx, cfg, s.source)
	result := CheckResult{LatencyMS: time.Since(start).Milliseconds()}
	event := audit.Event{
		Action:     "connection.test",
		ObjectType: "connection",
		ObjectKey:  objectKey,
		Result:     audit.ResultSuccess,
		Details: map[string]any{
			"kind":       kind,
			"latency_ms": result.LatencyMS,
		},
	}

	if err != nil {
		code, classified := errors.AsType[CheckError](err)
		if !classified {
			code = ErrCheckBadResponse
		}

		result.Code = code
		event.Result = audit.ResultFailed
		event.Details["code"] = code
	}

	// Завершённая проверка аудируется даже при отключении клиента.
	auditCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		5*time.Second,
	)
	defer cancel()

	if err := audit.Write(auditCtx, sqlcgen.New(s.pool), event); err != nil {
		return CheckResult{}, errCheckAudit
	}

	return result, nil
}

var errCheckAudit = errors.New("connection test audit failed")
