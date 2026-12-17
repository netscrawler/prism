// Package evaluator_test проверяет вычисление выражений через публичный API.
package evaluator_test

import (
	"testing"
	"time"

	"support_bot/internal/evaluator"
	"support_bot/internal/export/table"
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

// TestEvaluator_EvaluateTables проверяет вычисление условий отправки по данным отчёта.
func TestEvaluator_EvaluateTables(t *testing.T) {
	t.Parallel()

	eval, err := evaluator.NewEngine()
	require.NoError(t, err)

	sheet := &table.Table{
		Columns: []table.Column{
			{Name: "total", Type: table.Integer},
			{Name: "count", Type: table.Integer},
		},
		Rows: [][]any{{int64(0), int64(5)}, {int64(10), int64(0)}},
	}

	t.Run("simple test", func(t *testing.T) {
		t.Parallel()

		report := map[string]*table.Table{"sheet1": sheet}
		fn := `report["sheet1"].all(r, r["total"] != 0)`

		allow, err := eval.EvaluateTables(t.Context(), report, fn, nil)
		require.NoError(t, err)
		assert.False(t, allow)
	})

	t.Run("none data", func(t *testing.T) {
		t.Parallel()

		report := map[string]*table.Table{}

		fn := `report["sheet1"].all(r, r["total"] != 0)`

		// Нет листа — ошибка оценки условия: запуск станет failed, а не тихо пропустится.
		allow, err := eval.EvaluateTables(t.Context(), report, fn, nil)
		require.ErrorContains(t, err, "no such key: sheet1")
		assert.False(t, allow)
	})

	t.Run("count test one sheet", func(t *testing.T) {
		t.Parallel()

		report := map[string]*table.Table{
			"sheet1": {},
		}

		fn := `size(report["sheet1"]) > 1`

		allow, err := eval.EvaluateTables(t.Context(), report, fn, nil)
		require.NoError(t, err)
		assert.False(t, allow)
	})

	t.Run("count test all sheets", func(t *testing.T) {
		t.Parallel()

		report := map[string]*table.Table{
			"sheet1": {},
			"sheet2": sheet,
		}

		fn := `report.map(k, report[k]).flatten().size() > 1`

		allow, err := eval.EvaluateTables(t.Context(), report, fn, nil)
		require.NoError(t, err)
		assert.True(t, allow)
	})

	t.Run("always expr", func(t *testing.T) {
		t.Parallel()

		ok, err := eval.EvaluateTables(t.Context(), nil, "[*]", nil)
		require.NoError(t, err)
		assert.True(t, ok)

		ok, err = eval.EvaluateTables(t.Context(), nil, "[!*]", nil)
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

// TestEngine_EvalStrWithParams_Period проверяет подстановку границ периода в строковое CEL-выражение.
func TestEngine_EvalStrWithParams_Period(t *testing.T) {
	t.Parallel()

	eval, err := evaluator.NewEngine()
	require.NoError(t, err)

	from, to, err := models.PeriodToday.Range(time.Now())
	require.NoError(t, err)

	want, err := eval.EvalStrWithParams(t.Context(), "=today()", from, to, nil)
	require.NoError(t, err)

	got, err := eval.EvalStrWithParams(
		t.Context(),
		"=period_from",
		from,
		to,
		nil,
	)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	got, err = eval.EvalStrWithParams(
		t.Context(),
		"=addDays(period_to, -1)",
		from,
		to,
		nil,
	)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	got, err = eval.EvalStrWithParams(t.Context(), "plain", from, to, nil)
	require.NoError(t, err)
	assert.Equal(t, "plain", got)
}
