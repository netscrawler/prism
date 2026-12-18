package lua

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	glua "github.com/yuin/gopher-lua"
)

func TestLuaSetContextInterruptsActiveLoop(t *testing.T) {
	const child = "PRISM_TEST_LUA_INTERRUPT_CHILD"

	if os.Getenv(child) != "1" {
		executable, err := os.Executable()
		require.NoError(t, err)

		// Kill the isolated VM if a regression leaves it spinning.
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		cmd := exec.CommandContext(
			ctx,
			executable,
			"-test.run=^TestLuaSetContextInterruptsActiveLoop$",
		)

		cmd.Env = append(os.Environ(), child+"=1")

		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)

		return
	}

	vm := glua.NewState(glua.Options{SkipOpenLibs: true})
	t.Cleanup(vm.Close)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	vm.SetContext(ctx)

	cancelledAt := make(chan time.Time, 1)
	vm.SetGlobal("started", vm.NewFunction(func(*glua.LState) int {
		time.AfterFunc(10*time.Millisecond, func() {
			cancelledAt <- time.Now()

			cancel()
		})

		return 0
	}))

	err := vm.DoString("started(); while true do end")
	require.ErrorContains(t, err, context.Canceled.Error())
	require.Len(t, cancelledAt, 1)
	require.Less(t, time.Since(<-cancelledAt), time.Second)
}
