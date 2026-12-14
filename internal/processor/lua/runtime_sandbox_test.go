package lua

import (
	"testing"

	"github.com/stretchr/testify/require"
	glua "github.com/yuin/gopher-lua"
)

// TestSandboxReplacesUnexpectedGlobals проверяет удаление из песочницы опасных глобальных функций.
func TestSandboxReplacesUnexpectedGlobals(t *testing.T) {
	t.Parallel()

	runtime, err := NewLuaRuntime(nil)
	require.NoError(t, err)
	t.Cleanup(runtime.Close)

	runtime.vm.SetGlobal("os", glua.LString("unexpected"))
	runtime.setupSafeOS()

	_, ok := runtime.vm.GetGlobal("os").(*glua.LTable)
	require.True(t, ok)

	runtime.vm.SetGlobal("package", glua.LString("unexpected"))
	runtime.setupSafePackage()
	runtime.restoreAllowedModules()

	packageTable, ok := runtime.vm.GetGlobal("package").(*glua.LTable)
	require.True(t, ok)

	_, ok = packageTable.RawGetString("preload").(*glua.LTable)
	require.True(t, ok)
}

func TestSandboxModuleRegistry(t *testing.T) {
	t.Parallel()

	runtime, err := NewLuaRuntime(nil)
	require.NoError(t, err)
	t.Cleanup(runtime.Close)

	pkg, ok := runtime.vm.GetGlobal("package").(*glua.LTable)
	require.True(t, ok)

	loaded, ok := pkg.RawGetString("loaded").(*glua.LTable)
	require.True(t, ok)

	for _, name := range []string{"io", "debug", "os"} {
		require.Equal(t, glua.LNil, loaded.RawGetString(name))
	}

	require.Equal(t, glua.LNil, runtime.vm.GetGlobal("io"))
	require.Equal(t, glua.LNil, runtime.vm.GetGlobal("debug"))
}

func TestRunTablesDisablesDirectLogging(t *testing.T) {
	t.Parallel()

	outputs, err := RunTables(t.Context(), `
   assert(print == nil and _printregs == nil)
   return {}
 `, nil, nil)
	require.NoError(t, err)
	require.Empty(t, outputs)
}
