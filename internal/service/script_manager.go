package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"unicode/utf8"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/models"
	"support_bot/internal/processor/lua"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var scriptNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

const (
	scriptNameField = "name"
	scriptCodeField = "code"
)

// ScriptInput содержит изменяемый код, неизменяемое имя и комментарий версии.
type ScriptInput struct {
	Name    string
	Code    string
	Comment *string
}

// ScriptInUseError перечисляет зависимости, блокирующие удаление скрипта.
type ScriptInUseError struct {
	Reports []deps.ScriptUsage
	RunIDs  []uuid.UUID
}

func (e *ScriptInUseError) Error() string { return "script is in use" }

// ScriptManager управляет скриптами и их версиями для ЛК и ctl.
type ScriptManager struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
	log  *slog.Logger
}

// NewScriptManager создаёт менеджер библиотеки Lua.
func NewScriptManager(pool *pgxpool.Pool, log *slog.Logger) *ScriptManager {
	return &ScriptManager{pool: pool, q: sqlcgen.New(pool), log: log}
}

// Create сохраняет версию 1 и резервирует имя скрипта.
func (m *ScriptManager) Create(
	ctx context.Context,
	input ScriptInput,
) (Script, error) {
	var row sqlcgen.LuaScript

	const action = "script.create"

	err := m.write(ctx, action, func(q *sqlcgen.Queries) error {
		var err error

		row, err = insertScript(ctx, q, input, action)

		return err
	})
	if err != nil {
		return Script{}, err
	}

	return scriptView(row), nil
}

// SaveFromCtl создаёт скрипт и версию 1. Повтор для точного имени идемпотентен.
func (m *ScriptManager) SaveFromCtl(
	ctx context.Context,
	name, code string,
) error {
	const action = "script.save"

	if err := checkCtlActor(ctx); err != nil {
		return m.auditFailure(ctx, action, err)
	}

	if !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
		return invalidScriptName()
	}

	err := db.ExecTx(ctx, m.pool, func(q *sqlcgen.Queries) error {
		_, err := q.GetScriptByName(ctx, name)
		if err == nil {
			return nil
		}

		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read existing script: %w", err)
		}

		_, err = insertScript(
			ctx,
			q,
			ScriptInput{Name: name, Code: code},
			action,
		)
		if !errors.Is(err, models.ErrAlreadyExist) {
			return err
		}

		// Конкурентная запись могла занять то же имя после первого чтения.
		_, lookupErr := q.GetScriptByName(ctx, name)
		if lookupErr == nil {
			return nil
		}

		if !errors.Is(lookupErr, pgx.ErrNoRows) {
			return fmt.Errorf("read concurrently created script: %w", lookupErr)
		}

		return err
	})

	return m.auditFailure(ctx, action, err)
}

func insertScript(
	ctx context.Context,
	q *sqlcgen.Queries,
	input ScriptInput,
	action string,
) (sqlcgen.LuaScript, error) {
	if !scriptNamePattern.MatchString(input.Name) {
		return sqlcgen.LuaScript{}, invalidScriptName()
	}

	if err := validateScript(input.Code, input.Comment); err != nil {
		return sqlcgen.LuaScript{}, err
	}

	// Новые имена состоят из ASCII, для них simple case-fold совпадает с ToLower.
	reserved, err := q.ReserveScriptName(ctx, strings.ToLower(input.Name))
	if err != nil {
		return sqlcgen.LuaScript{}, fmt.Errorf("reserve script name: %w", err)
	}

	if reserved == 0 {
		return sqlcgen.LuaScript{}, models.ErrAlreadyExist
	}

	row, err := q.InsertScript(ctx, sqlcgen.InsertScriptParams{
		Name: input.Name, Script: input.Code, PublicID: scriptUUID(uuid.New()),
	})
	if err != nil {
		return sqlcgen.LuaScript{}, fmt.Errorf("insert script: %w", err)
	}

	return row, appendScriptVersion(ctx, q, row, action, input.Comment)
}

// Update сохраняет новый код как следующую версию при совпадении ревизии.
func (m *ScriptManager) Update(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input ScriptInput,
) (Script, error) {
	return m.saveRevision(ctx, id, revision, input, nil)
}

// Rollback сохраняет код исторической версии как новую версию.
func (m *ScriptManager) Rollback(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	version int32,
	comment *string,
) (Script, error) {
	return m.saveRevision(
		ctx,
		id,
		revision,
		ScriptInput{Comment: comment},
		&version,
	)
}

func (m *ScriptManager) saveRevision(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input ScriptInput,
	version *int32,
) (Script, error) {
	var row sqlcgen.LuaScript

	action := "script.update"
	if version != nil {
		action = "script.rollback"
	}

	err := m.write(ctx, action, func(q *sqlcgen.Queries) error {
		before, err := lockScriptRevision(ctx, q, id, revision)
		if err != nil {
			return err
		}

		if version != nil {
			old, readErr := readScriptVersion(ctx, q, id, *version)
			if readErr != nil {
				return readErr
			}

			input.Code = old.Code
		} else if input.Name != before.Name {
			return &auth.ValidationError{
				Field:   scriptNameField,
				Code:    "immutable",
				Message: "Имя Lua-скрипта нельзя изменить.",
			}
		}

		if validationErr := validateScript(
			input.Code,
			input.Comment,
		); validationErr != nil {
			return validationErr
		}

		row, err = q.UpdateScript(
			ctx,
			sqlcgen.UpdateScriptParams{ID: before.ID, Script: input.Code},
		)
		if err != nil {
			return fmt.Errorf("update script: %w", err)
		}

		return appendScriptVersion(ctx, q, row, action, input.Comment)
	})
	if err != nil {
		return Script{}, err
	}

	return scriptView(row), nil
}

// Delete удаляет скрипт и его версии, сохраняя занятое имя.
func (m *ScriptManager) Delete(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) error {
	const action = "script.delete"

	return m.write(ctx, action, func(q *sqlcgen.Queries) error {
		before, err := lockScriptRevision(ctx, q, id, revision)
		if err != nil {
			return err
		}

		usages, err := deps.ReportsUsingScript(ctx, q, []string{before.Name})
		if err != nil {
			return err
		}

		principal, _ := auth.PrincipalFrom(ctx)

		runs, runInUse, err := deps.RunsUsingScript(
			ctx,
			q,
			before.Name,
			principal.AccountID,
		)
		if err != nil {
			return err
		}

		if reports := usages[before.Name]; len(reports) > 0 || runInUse {
			return &ScriptInUseError{Reports: reports, RunIDs: runs}
		}

		if err := q.DeleteScript(ctx, before.ID); err != nil {
			return fmt.Errorf("delete script: %w", err)
		}

		return auditScript(ctx, q, before, action)
	})
}

func (m *ScriptManager) write(
	ctx context.Context,
	action string,
	change func(*sqlcgen.Queries) error,
) error {
	err := db.ExecTx(ctx, m.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermScriptsManage,
		); err != nil {
			return err
		}

		return change(q)
	})

	return m.auditFailure(ctx, action, err)
}

// AuditDenied записывает отказ на HTTP-маршруте до вызова операции.
func (m *ScriptManager) AuditDenied(ctx context.Context, action string) error {
	return m.auditFailure(ctx, action, auth.ErrPermissionDenied)
}

func (m *ScriptManager) auditFailure(
	ctx context.Context,
	action string,
	cause error,
) error {
	if cause == nil {
		return nil
	}

	event := audit.Event{Action: action, ObjectType: "script"}
	switch {
	case errors.Is(cause, auth.ErrPermissionDenied),
		errors.Is(cause, auth.ErrInvalidCredentials),
		errors.Is(cause, auth.ErrPasswordChangeRequired):
		event.Result = audit.ResultDenied
	default:
		_, revision := errors.AsType[*store.VersionConflictError](cause)
		_, inUse := errors.AsType[*ScriptInUseError](cause)

		if !revision && !inUse && !errors.Is(cause, models.ErrAlreadyExist) {
			return cause
		}

		event.Result = audit.ResultConflict
	}

	if _, ok := audit.ActorFrom(ctx); !ok {
		return cause
	}

	return audit.WriteStandalone(ctx, m.pool, m.log, event, cause)
}

func lockScriptRevision(
	ctx context.Context, q *sqlcgen.Queries, id uuid.UUID, revision int64,
) (sqlcgen.LuaScript, error) {
	row, err := q.LockScript(ctx, scriptUUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.LuaScript{}, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.LuaScript{}, fmt.Errorf("lock script: %w", err)
	}

	if row.Revision != revision {
		return sqlcgen.LuaScript{}, &store.VersionConflictError{
			Current: row.Revision,
		}
	}

	return row, nil
}

func invalidScriptName() *auth.ValidationError {
	return &auth.ValidationError{
		Field:   scriptNameField,
		Code:    "invalid_name",
		Message: "Имя Lua-скрипта должно содержать от 1 до 64 символов: латиницу, цифры, _, - или точку.",
	}
}

func validateScript(code string, comment *string) error {
	if !utf8.ValidString(code) || strings.ContainsRune(code, 0) {
		return &auth.ValidationError{
			Field:   scriptCodeField,
			Code:    "invalid_code",
			Message: "Код должен быть в UTF-8 и не может содержать NUL.",
		}
	}

	if comment != nil &&
		(!utf8.ValidString(*comment) || strings.ContainsRune(*comment, 0) ||
			utf8.RuneCountInString(*comment) > maxReportCommentLength) {
		return &auth.ValidationError{
			Field:   "comment",
			Code:    "invalid_comment",
			Message: "Комментарий должен содержать не более 1000 символов и не может содержать NUL.",
		}
	}

	return lua.Compile(code)
}

func appendScriptVersion(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.LuaScript,
	action string,
	comment *string,
) error {
	actor, _ := audit.ActorFrom(ctx)

	if err := q.AppendScriptVersion(ctx, sqlcgen.AppendScriptVersionParams{
		ScriptID: row.ID, Comment: comment, AuthorLogin: actor.Login,
		AuthorID: pgtype.UUID{Bytes: actor.ID, Valid: actor.ID != uuid.Nil},
	}); err != nil {
		return fmt.Errorf("append script version: %w", err)
	}

	return auditScript(ctx, q, row, action)
}

func auditScript(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.LuaScript,
	action string,
) error {
	return audit.Write(ctx, q, audit.Event{
		Action:     action,
		ObjectType: "script",
		ObjectKey:  row.Name,
		Result:     audit.ResultSuccess,
	})
}
