// Package evaluator_test проверяет вычисление выражений через публичный API.
package evaluator_test

import (
	"testing"
	"time"

	"support_bot/internal/evaluator"
	"support_bot/internal/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvaluatorRunParameters(t *testing.T) {
	t.Parallel()

	engine, err := evaluator.NewEngine()
	require.NoError(t, err)

	values := map[string]any{"region": "msk"}
	text, err := engine.EvalStrWithParams(
		t.Context(), "=params.region", time.Time{}, time.Time{}, values,
	)
	require.NoError(t, err)
	require.Equal(t, "msk", text)

	ok, err := engine.EvaluateTables(
		t.Context(),
		nil,
		`params.region == "msk"`,
		values,
	)
	require.NoError(t, err)
	require.True(t, ok)
}

// TestEvaluator_Evaluate проверяет вычисление условий отправки по данным отчёта.
func TestEvaluator_Evaluate(t *testing.T) {
	t.Parallel()

	eval, err := evaluator.NewEngine()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("simple test", func(t *testing.T) {
		t.Parallel()

		report := map[string][]map[string]any{
			"sheet1": {
				{"total": 0, "count": 5},
				{"total": 10, "count": 0},
			},
		}

		fn := `report["sheet1"].all(r, r["total"] != 0)`

		allow, err := eval.Evaluate(t.Context(), report, fn)
		require.NoError(t, err)
		assert.False(t, allow)
	})

	t.Run("none data", func(t *testing.T) {
		t.Parallel()

		report := map[string][]map[string]any{}

		fn := `report["sheet1"].all(r, r["total"] != 0)`

		// Нет листа — ошибка оценки условия: запуск станет failed, а не тихо пропустится.
		allow, err := eval.Evaluate(t.Context(), report, fn)
		require.ErrorContains(t, err, "no such key: sheet1")
		assert.False(t, allow)
	})

	t.Run("count test one sheet", func(t *testing.T) {
		t.Parallel()

		report := map[string][]map[string]any{
			"sheet1": {},
		}

		fn := `size(report["sheet1"]) > 1`

		allow, err := eval.Evaluate(t.Context(), report, fn)
		require.NoError(t, err)
		assert.False(t, allow)
	})

	t.Run("count test all sheets", func(t *testing.T) {
		t.Parallel()

		report := map[string][]map[string]any{
			"sheet1": {},
			"sheet2": {
				{"total": 0, "count": 5},
				{"total": 10, "count": 0},
			},
		}

		fn := `report.map(k, report[k]).flatten().size() > 1`

		allow, err := eval.Evaluate(t.Context(), report, fn)
		require.NoError(t, err)
		assert.True(t, allow)
	})

	t.Run("always expr", func(t *testing.T) {
		t.Parallel()

		ok, err := eval.Evaluate(t.Context(), nil, "[*]")
		require.NoError(t, err)
		assert.True(t, ok)

		ok, err = eval.Evaluate(t.Context(), nil, "[!*]")
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

// TestEngine_EvalStr_Period проверяет подстановку границ периода в строковое CEL-выражение.
func TestEngine_EvalStr_Period(t *testing.T) {
	t.Parallel()

	eval, err := evaluator.NewEngine()
	require.NoError(t, err)

	from, to, err := models.PeriodToday.Range(time.Now())
	require.NoError(t, err)

	want, err := eval.EvalStr(t.Context(), "=today()", from, to)
	require.NoError(t, err)

	got, err := eval.EvalStr(t.Context(), "=period_from", from, to)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	got, err = eval.EvalStr(t.Context(), "=addDays(period_to, -1)", from, to)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	got, err = eval.EvalStr(t.Context(), "plain", from, to)
	require.NoError(t, err)
	assert.Equal(t, "plain", got)
}
