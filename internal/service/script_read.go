package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/dsl"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Script содержит публичный UUID, ревизию, код и места использования.
type Script struct {
	ID       uuid.UUID
	Name     string
	Code     string
	Revision int64
	Usage    []deps.ScriptUsage
	Actions  auth.ScriptActions
}

func scriptView(row sqlcgen.LuaScript, actions auth.ScriptActions) Script {
	return Script{
		ID:       uuid.UUID(row.PublicID.Bytes),
		Name:     row.Name,
		Code:     row.Script,
		Revision: row.Revision,
		Actions:  actions,
	}
}

func scriptUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func scriptActor(ctx context.Context) pgtype.UUID {
	principal, _ := auth.PrincipalFrom(ctx)

	return scriptUUID(principal.AccountID)
}

func checkScriptRead(ctx context.Context) error {
	principal, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return auth.ErrInvalidCredentials
	}

	if !auth.HasPerm(principal, auth.PermScriptsRead) {
		return auth.ErrPermissionDenied
	}

	return nil
}

// List читает страницу библиотеки с местами использования и без исходного кода.
func (m *ScriptManager) List(
	ctx context.Context,
	query string,
	limit int32,
	offset int64,
) ([]Script, int, error) {
	if err := checkScriptRead(ctx); err != nil {
		return nil, 0, err
	}

	total, err := m.q.CountScripts(
		ctx,
		sqlcgen.CountScriptsParams{Q: query, Actor: scriptActor(ctx)},
	)
	if err != nil {
		return nil, 0, fmt.Errorf("count scripts: %w", err)
	}

	rows, err := m.q.ListScripts(
		ctx,
		sqlcgen.ListScriptsParams{
			Actor:  scriptActor(ctx),
			Q:      query,
			Limit:  limit,
			Offset: offset,
		},
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list scripts: %w", err)
	}

	result := make([]Script, 0, len(rows))
	if len(rows) == 0 {
		return result, int(total), nil
	}

	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.Name
	}

	usages, err := deps.ReportsUsingScript(ctx, m.q, names)
	if err != nil {
		return nil, 0, err
	}

	for _, row := range rows {
		result = append(result, Script{
			ID: uuid.UUID(
				row.PublicID.Bytes,
			),
			Name:     row.Name,
			Revision: row.Revision,
			Usage:    usages[row.Name],
			Actions:  auth.NewScriptActions(row.Mask, row.IsOwner),
		})
	}

	return result, int(total), nil
}

// Get читает код скрипта и отчёты, которые его используют.
func (m *ScriptManager) Get(ctx context.Context, id uuid.UUID) (Script, error) {
	if err := checkScriptRead(ctx); err != nil {
		return Script{}, err
	}

	row, err := m.q.GetScript(
		ctx,
		sqlcgen.GetScriptParams{
			PublicID: scriptUUID(id),
			Actor:    scriptActor(ctx),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Script{}, models.ErrNotFound
	}

	if err != nil {
		return Script{}, fmt.Errorf("get script: %w", err)
	}

	usages, err := deps.ReportsUsingScript(
		ctx,
		m.q,
		[]string{row.LuaScript.Name},
	)
	if err != nil {
		return Script{}, err
	}

	result := scriptView(
		row.LuaScript,
		auth.NewScriptActions(row.Mask, row.IsOwner),
	)

	result.Usage = usages[result.Name]

	return result, nil
}

// ListVersions читает страницу метаданных версий скрипта.
func (m *ScriptManager) ListVersions(
	ctx context.Context, id uuid.UUID, limit int32, offset int64,
) ([]sqlcgen.ListScriptVersionsRow, int, error) {
	if err := checkScriptRead(ctx); err != nil {
		return nil, 0, err
	}

	scriptID := scriptUUID(id)

	total, err := m.q.CountScriptVersions(
		ctx,
		sqlcgen.CountScriptVersionsParams{
			PublicID: scriptID,
			Actor:    scriptActor(ctx),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, models.ErrNotFound
	}

	if err != nil {
		return nil, 0, fmt.Errorf("count script versions: %w", err)
	}

	rows, err := m.q.ListScriptVersions(ctx, sqlcgen.ListScriptVersionsParams{
		PublicID: scriptID,
		Actor:    scriptActor(ctx),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list script versions: %w", err)
	}

	return rows, int(total), nil
}

// Version читает конкретную версию скрипта.
func (m *ScriptManager) Version(
	ctx context.Context,
	id uuid.UUID,
	version int32,
) (sqlcgen.GetScriptVersionRow, error) {
	if err := checkScriptRead(ctx); err != nil {
		return sqlcgen.GetScriptVersionRow{}, err
	}

	return readScriptVersion(ctx, m.q, id, version)
}

func readScriptVersion(
	ctx context.Context, q *sqlcgen.Queries, id uuid.UUID, version int32,
) (sqlcgen.GetScriptVersionRow, error) {
	row, err := q.GetScriptVersion(
		ctx,
		sqlcgen.GetScriptVersionParams{
			PublicID: scriptUUID(id),
			Version:  version,
			Actor:    scriptActor(ctx),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.GetScriptVersionRow{}, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.GetScriptVersionRow{}, fmt.Errorf(
			"get script version: %w",
			err,
		)
	}

	return row, nil
}

// Diff сравнивает код двух версий через JSON Pointer /code.
func (m *ScriptManager) Diff(
	ctx context.Context,
	id uuid.UUID,
	from, to int32,
) ([]dsl.Change, error) {
	if err := checkScriptRead(ctx); err != nil {
		return nil, err
	}

	old, err := readScriptVersion(ctx, m.q, id, from)
	if err != nil {
		return nil, err
	}

	current, err := readScriptVersion(ctx, m.q, id, to)
	if err != nil {
		return nil, err
	}

	oldCode, err := json.Marshal(map[string]string{scriptCodeField: old.Code})
	if err != nil {
		return nil, fmt.Errorf("encode old script code: %w", err)
	}

	currentCode, err := json.Marshal(
		map[string]string{scriptCodeField: current.Code},
	)
	if err != nil {
		return nil, fmt.Errorf("encode current script code: %w", err)
	}

	return dsl.Diff(oldCode, currentCode), nil
}
