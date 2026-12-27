package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"unicode/utf8"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/models"
	"prism/internal/processor/lua"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var scriptNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

const (
	scriptObjectType = "script"
	scriptNameField  = "name"
	scriptCodeField  = "code"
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

// ScriptManager управляет скриптами и их версиями.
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
		if !scriptNamePattern.MatchString(input.Name) {
			return invalidScriptName()
		}

		if err := validateScript(input.Code, input.Comment); err != nil {
			return err
		}

		// Новые имена состоят из ASCII, для них simple case-fold совпадает с ToLower.
		reserved, err := q.ReserveScriptName(ctx, strings.ToLower(input.Name))
		if err != nil {
			return fmt.Errorf("reserve script name: %w", err)
		}

		if reserved == 0 {
			return models.ErrAlreadyExist
		}

		row, err = q.InsertScript(ctx, sqlcgen.InsertScriptParams{
			Name:     input.Name,
			Script:   input.Code,
			PublicID: accessUUID(uuid.New()),
		})
		if err != nil {
			return fmt.Errorf("insert script: %w", err)
		}

		if err := q.CreateScriptAccess(
			ctx,
			sqlcgen.CreateScriptAccessParams{
				ScriptID: row.ID,
				Actor:    accessActor(ctx),
			},
		); err != nil {
			return fmt.Errorf("create script access: %w", err)
		}

		return appendScriptVersion(ctx, q, row, action, input.Comment, nil)
	})
	if err != nil {
		return Script{}, err
	}

	return scriptView(row, input.Comment, auth.NewObjectActions(7, true)), nil
}

// Update создаёт версию при изменении кода или комментария с текущей ревизии.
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
	var (
		row     sqlcgen.LuaScript
		actions auth.ObjectActions
	)

	action := "script.update"

	if version != nil {
		action = "script.rollback"
	}

	err := m.write(ctx, action, func(q *sqlcgen.Queries) error {
		before, allowed, err := lockScriptRevision(ctx, q, id, revision, false)
		if err != nil {
			return err
		}

		actions = allowed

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

		if version == nil && input.Code == before.Script {
			comment, readErr := q.GetScriptComment(
				ctx,
				sqlcgen.GetScriptCommentParams{
					ScriptID: before.ID, Revision: before.Revision,
				},
			)
			if readErr != nil {
				return fmt.Errorf("read script comment: %w", readErr)
			}

			if scriptComment(comment) == scriptComment(input.Comment) {
				row, input.Comment = before, comment

				return nil
			}
		}

		row, err = q.UpdateScript(
			ctx,
			sqlcgen.UpdateScriptParams{ID: before.ID, Script: input.Code},
		)
		if err != nil {
			return fmt.Errorf("update script: %w", err)
		}

		return appendScriptVersion(ctx, q, row, action, input.Comment, version)
	})
	if err != nil {
		return Script{}, err
	}

	return scriptView(row, input.Comment, actions), nil
}

// Delete удаляет скрипт и его версии, сохраняя занятое имя.
func (m *ScriptManager) Delete(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) error {
	const action = "script.delete"

	return m.write(ctx, action, func(q *sqlcgen.Queries) error {
		before, _, err := lockScriptRevision(ctx, q, id, revision, true)
		if err != nil {
			return err
		}

		usages, reportInUse, err := deps.ReportsUsingScript(
			ctx,
			q,
			[]string{before.Name},
		)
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

		if reports := usages[before.Name]; reportInUse || runInUse {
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

	event := audit.Event{Action: action, ObjectType: scriptObjectType}
	switch {
	case errors.Is(cause, auth.ErrPermissionDenied),
		errors.Is(cause, auth.ErrInvalidCredentials),
		errors.Is(cause, auth.ErrPasswordChangeRequired):
		event.Result = audit.ResultDenied
	default:
		_, revision := errors.AsType[*models.VersionConflictError](cause)
		_, inUse := errors.AsType[*ScriptInUseError](cause)

		if !revision && !inUse && !errors.Is(cause, models.ErrAlreadyExist) {
			return cause
		}

		event.Result = audit.ResultConflict
		if conflict, ok := errors.AsType[*scriptRevisionConflictError](
			cause,
		); ok &&
			action == "script.update" {
			event.ObjectKey = conflict.name
		}
	}

	if _, ok := audit.ActorFrom(ctx); !ok {
		return cause
	}

	return audit.WriteStandalone(ctx, m.pool, m.log, event, cause)
}

type scriptRevisionConflictError struct {
	*models.VersionConflictError

	name string
}

func (e *scriptRevisionConflictError) Unwrap() error { return e.VersionConflictError }

func lockScriptRevision(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	revision int64,
	deleting bool,
) (sqlcgen.LuaScript, auth.ObjectActions, error) {
	row, policy, err := lockScriptAccess(ctx, q, id)
	if err != nil {
		return sqlcgen.LuaScript{}, auth.ObjectActions{}, err
	}

	actions := auth.NewObjectActions(policy.Mask, policy.CanManage)
	if !actions.Edit || deleting && !actions.Manage {
		return sqlcgen.LuaScript{}, auth.ObjectActions{}, auth.ErrPermissionDenied
	}

	if row.Revision != revision {
		return sqlcgen.LuaScript{}, auth.ObjectActions{}, &scriptRevisionConflictError{
			VersionConflictError: &models.VersionConflictError{
				Current: row.Revision,
			},
			name: row.Name,
		}
	}

	return row, actions, nil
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

	err := lua.CompileLibraryScript(code)
	if errors.Is(err, lua.ErrEmptyScript) {
		return &auth.ValidationError{
			Field:   scriptCodeField,
			Code:    "empty_code",
			Message: "Добавьте код Lua. Одних пробелов и комментариев недостаточно.",
		}
	}

	return err
}

func scriptComment(comment *string) string {
	if comment == nil {
		return ""
	}

	return *comment
}

func appendScriptVersion(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.LuaScript,
	action string,
	comment *string,
	rollbackFrom *int32,
) error {
	actor, _ := audit.ActorFrom(ctx)

	if err := q.AppendScriptVersion(ctx, sqlcgen.AppendScriptVersionParams{
		ScriptID: row.ID, Comment: comment, AuthorLogin: actor.Login,
		RollbackFrom: rollbackFrom,
		AuthorID:     pgtype.UUID{Bytes: actor.ID, Valid: actor.ID != uuid.Nil},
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
		ObjectType: scriptObjectType,
		ObjectKey:  row.Name,
		Result:     audit.ResultSuccess,
	})
}
