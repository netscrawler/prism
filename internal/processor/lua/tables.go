package lua

import (
	"context"
	"errors"
	"strings"

	"support_bot/internal/export/table"
	luapkg "support_bot/internal/pkg/lua"

	lua "github.com/yuin/gopher-lua"
)

// RunTables выполняет скрипт графа с таблицами inputs в отдельной VM.
func RunTables(
	ctx context.Context,
	script string,
	inputs map[string]*table.Table,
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

	data := luapkg.TablesToLua(vm, inputs)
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
			return nil, errors.New("process returned an error")
		}

		value = vm.Get(-2)
	}

	return luapkg.TablesFromLua(value)
}
