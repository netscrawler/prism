package lua

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTrialLimits(t *testing.T) {
	t.Parallel()

	const square = `local t = {}; for i=1,100 do t[i] = {["c"..i]=i} end; `

	outputs, err := RunTrial(t.Context(), square+"return {a=t}", nil, nil)
	require.NoError(t, err)
	require.Len(t, outputs["a"].Rows, 100)
	require.Len(t, outputs["a"].Columns, 100)

	for _, script := range []string{
		square + "return {a=t, b={}}",
		square + "t[101]={}; return {a=t}",
		`local t = {}; for i=1,10001 do t[i]={} end; return {a=t}`,
		`local t = {}; for i=1,5001 do t[i]={} end
		 return {a={columns={{name="a",type="integer"},{name="b",type="string"}},rows=t}}`,
		`local s = string.rep('a',140000); return {a={{x=s},{x=s}}}`,
		`local s = string.rep('a',140000); return {a={columns={{name="x",type="string"}},rows={{s},{s}}}}`,
	} {
		outputs, err = RunTrial(t.Context(), script, nil, nil)
		require.ErrorIs(t, err, ErrTrialOutputLimit, script)
		require.Nil(t, outputs)
	}

	outputs, err = RunTables(t.Context(), square+"return {a=t, b={}}", nil, nil)
	require.NoError(t, err)
	require.Len(t, outputs, 2)
}

func TestTrialSandbox(t *testing.T) {
	t.Parallel()

	outputs, err := RunTrial(
		t.Context(),
		`assert(print==nil and io==nil and os.execute==nil)
		 return {empty={},typed={columns={},rows={}}}`,
		nil,
		nil,
	)
	require.NoError(t, err)
	require.Len(t, outputs, 2)

	_, err = RunTrial(t.Context(), `params.test=1; return {}`, nil, nil)
	require.ErrorContains(t, err, "read-only")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = RunTrial(ctx, `return {}`, nil, nil)
	require.ErrorIs(t, err, context.Canceled)
}
