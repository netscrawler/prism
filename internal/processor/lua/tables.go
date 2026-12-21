package lua

import (
	"context"
	"errors"
	"strings"

	"prism/internal/export/table"

	lua "github.com/yuin/gopher-lua"
)

// RunTables выполняет скрипт графа с таблицами inputs и строкой params в отдельной VM.
func RunTables(
	ctx context.Context,
	script string,
	inputs map[string]*table.Table,
	parameters *table.Table,
) (map[string]*table.Table, error) {
	return runTables(ctx, script, inputs, parameters, nil)
}

const (
	// TrialMaxCells ограничивает число ячеек входа и выхода пробы по отдельности.
	TrialMaxCells = 10_000
	// TrialMaxBytes ограничивает размер запроса и ответа пробы.
	TrialMaxBytes = 256 << 10
)

var (
	// ErrTrialOutputLimit означает превышение размера выходных таблиц пробы.
	ErrTrialOutputLimit = errors.New("lua trial output too large")
	// ErrProcess означает, что process вернула ошибку вторым значением.
	ErrProcess = errors.New("process returned an error")
)

// RunTrial выполняет код в той же песочнице, ограничивая преобразование результата.
// Вызывающая сторона ограничивает вход, время через ctx и размер итогового JSON.
func RunTrial(
	ctx context.Context,
	script string,
	inputs map[string]*table.Table,
	parameters *table.Table,
) (map[string]*table.Table, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	limits := &trialBudget{
		done:  ctx.Done(),
		cells: TrialMaxCells,
		bytes: TrialMaxBytes,
	}
	outputs, err := runTables(ctx, script, inputs, parameters, limits)

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	return outputs, err
}

func runTables(
	ctx context.Context,
	script string,
	inputs map[string]*table.Table,
	parameters *table.Table,
	limits *trialBudget,
) (map[string]*table.Table, error) {
	runtime, err := NewLuaRuntime(nil)
	if err != nil {
		return nil, err
	}
	defer runtime.Close()

	vm := runtime.GetVM()
	vm.SetContext(ctx)
	vm.SetGlobal("print", lua.LNil)
	vm.SetGlobal("_printregs", lua.LNil)

	if paramsErr := setReadOnlyParams(vm, parameters); paramsErr != nil {
		return nil, paramsErr
	}

	data := tablesToLua(vm, inputs)
	vm.SetGlobal("inputs", data)

	chunk, err := vm.Load(strings.NewReader(script), "xf.lua")
	if err != nil {
		return nil, err
	}

	if err := vm.CallByParam(
		lua.P{Fn: chunk, NRet: 1, Protect: true},
	); err != nil {
		return nil, err
	}

	value := vm.Get(-1)
	if fn, ok := vm.GetGlobal("process").(*lua.LFunction); value == lua.LNil &&
		ok {
		if err := vm.CallByParam(
			lua.P{Fn: fn, NRet: 2, Protect: true},
			data,
		); err != nil {
			return nil, err
		}

		if vm.Get(-1) != lua.LNil {
			return nil, ErrProcess
		}

		value = vm.Get(-2)
	}

	return tablesFromLua(value, limits)
}
