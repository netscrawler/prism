package expr

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
)

// RowEngine компилирует и повторно использует CEL-программы правил раскраски.
type RowEngine struct {
	env *cel.Env

	mu       sync.RWMutex
	programs map[string]cel.Program
}

// NewRowEngine создаёт движок правил для одного отчёта.
func NewRowEngine() (*RowEngine, error) {
	env, err := RuleEnv()
	if err != nil {
		return nil, err
	}

	return &RowEngine{env: env, programs: make(map[string]cel.Program)}, nil
}

// Compile компилирует и сохраняет правила перед вычислением.
func (e *RowEngine) Compile(expressions ...string) error {
	for _, expression := range expressions {
		if _, err := e.program(expression); err != nil {
			return err
		}
	}

	return nil
}

// Match вычисляет правило для строки и её текущей ячейки.
func (e *RowEngine) Match(
	ctx context.Context,
	expression string,
	row map[string]any,
	value any,
	rows []map[string]any,
) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}

	program, err := e.program(expression)
	if err != nil {
		return false, err
	}

	result, _, err := program.ContextEval(ctx, map[string]any{
		rowName:   row,
		valueName: value,
		rowsName:  rows,
	})
	if err != nil {
		return false, fmt.Errorf("evaluate row rule: %w", err)
	}

	match, ok := result.(types.Bool)
	if !ok {
		return false, fmt.Errorf(
			"row rule must return bool, got %s",
			result.Type(),
		)
	}

	return bool(match), nil
}

func (e *RowEngine) program(expression string) (cel.Program, error) {
	e.mu.RLock()

	program, found := e.programs[expression]
	e.mu.RUnlock()

	if found {
		return program, nil
	}

	parsed, issues := e.env.Compile(expression)
	if err := issues.Err(); err != nil {
		return nil, fmt.Errorf("compile row rule: %w", err)
	}

	program, err := e.env.Program(parsed, cel.InterruptCheckFrequency(100))
	if err != nil {
		return nil, fmt.Errorf("prepare row rule: %w", err)
	}

	e.mu.Lock()

	e.programs[expression] = program
	e.mu.Unlock()

	return program, nil
}
