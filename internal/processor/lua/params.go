package lua

import (
	"errors"

	"support_bot/internal/export/table"
	luapkg "support_bot/internal/pkg/lua"

	lua "github.com/yuin/gopher-lua"
)

func setReadOnlyParams(vm *lua.LState, data *table.Table) error {
	values := vm.NewTable()
	if data != nil {
		if len(data.Rows) != 1 || len(data.Rows[0]) != len(data.Columns) {
			return errors.New("expected one row of report parameters")
		}

		for i, column := range data.Columns {
			value := luapkg.TableCellToLua(vm, column.Type, data.Rows[0][i])
			if value.Type() == lua.LTTable {
				return errors.New("expected scalar report parameter")
			}

			values.RawSetString(column.Name, value)
		}
	}

	proxy := vm.NewTable()
	meta := vm.NewTable()
	meta.RawSetString("__index", values)
	meta.RawSetString("__newindex", vm.NewFunction(readOnlyParams))
	meta.RawSetString("__metatable", lua.LFalse)
	vm.SetMetatable(proxy, meta)
	vm.SetGlobal("params", proxy)

	// Эти функции изменяют Lua-таблицы напрямую, без __newindex.
	vm.SetGlobal("rawset", guardParamWrite(vm, proxy, vm.GetGlobal("rawset")))

	library := vm.GetGlobal("table")
	for _, name := range []string{"insert", "remove", "sort"} {
		vm.SetField(
			library,
			name,
			guardParamWrite(vm, proxy, vm.GetField(library, name)),
		)
	}

	return nil
}

func guardParamWrite(
	vm *lua.LState,
	proxy *lua.LTable,
	original lua.LValue,
) *lua.LFunction {
	return vm.NewFunction(func(ls *lua.LState) int {
		if ls.Get(1) == proxy {
			return readOnlyParams(ls)
		}

		args := ls.GetTop()
		ls.Insert(original, 1)
		ls.Call(args, lua.MultRet)

		return ls.GetTop()
	})
}

func readOnlyParams(ls *lua.LState) int {
	ls.RaiseError("params is read-only")

	return 0
}
