package expr

import (
	"testing"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/stretchr/testify/require"
)

func TestSubstEnv(t *testing.T) {
	env, err := SubstEnv(
		[]string{
			"orders",
			"Продажи за месяц",
			"tags",
			"orders",
			"params",
			"if",
			"true",
			"int",
		},
	)
	require.NoError(t, err)

	compiled, issues := env.Compile(
		`orders[0].revenue == tables["Продажи за месяц"][0].revenue
		&& size(tables["params"]) == 0
		&& params.region == "north"
		&& period_from < period_to
		&& report.title == "Продажи"
		&& run.time == period_to
		&& true`,
	)
	require.NoError(t, issues.Err())

	program, err := env.Program(compiled)
	require.NoError(t, err)

	date := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	tables := map[string][]map[string]any{
		"orders":           {{"revenue": 15}},
		"Продажи за месяц": {{"revenue": 15}},
		"params":           {},
	}

	got, _, err := program.ContextEval(t.Context(), map[string]any{
		"period_from": date.Add(-time.Hour),
		"period_to":   date,
		"params":      map[string]any{"region": "north"},
		"report":      Report{Title: "Продажи"},
		"run":         Run{Time: date},
		"orders":      tables["orders"],
		"tables":      tables,
	})
	require.NoError(t, err)
	require.Equal(t, types.True, got)

	_, issues = env.Compile(`unknown[0].revenue`)
	require.Error(t, issues.Err())

	_, issues = env.Compile(`run.invalid`)
	require.Error(t, issues.Err())
}

func TestEnvironmentScope(t *testing.T) {
	rules, err := RuleEnv()
	require.NoError(t, err)

	_, issues := rules.Compile("row.price < value && size(rows) > 0")
	require.NoError(t, issues.Err())

	_, issues = rules.Compile("price < 100")
	require.Error(t, issues.Err())

	urls, err := URLEnv()
	require.NoError(t, err)

	_, issues = urls.Compile("row.order_id")
	require.NoError(t, issues.Err())

	_, issues = urls.Compile("params.order_id")
	require.Error(t, issues.Err())

	_, issues = urls.Compile("value")
	require.Error(t, issues.Err())

	subst, err := SubstEnv(nil)
	require.NoError(t, err)

	for _, env := range []*cel.Env{rules, urls, subst} {
		_, issues := env.Compile(`env("PRISM_SECRETS_KEY")`)
		require.Error(t, issues.Err())
	}
}

func TestParseSubstitutions(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"Отчёт без подстановок", nil},
		{
			`Сводка ${size({"x": [1, 2], "brace": ["}"]}["x"])} ${report.title}`,
			[]string{
				`size({"x": [1, 2], "brace": ["}"]}["x"])`,
				"report.title",
			},
		},
		{
			`"${'quote\' and }'}" ${r"}"} ${b"}"}`,
			[]string{`'quote\' and }'`, `r"}"`, `b"}"`},
		},
		{
			"${\"\"\"\n} inside triple-quoted literal\n\"\"\"} ${1 // } inside comment\n+ 2}",
			[]string{
				"\"\"\"\n} inside triple-quoted literal\n\"\"\"",
				"1 // } inside comment\n+ 2",
			},
		},
	}

	env, err := SubstEnv(nil)
	require.NoError(t, err)

	for _, tt := range cases {
		got, err := ParseSubstitutions(tt.text)
		require.NoError(t, err, tt.text)
		require.Equal(t, tt.want, got)

		for _, expression := range got {
			_, issues := env.Compile(expression)
			require.NoError(t, issues.Err())
		}
	}
}

func TestParseSubstitutionsUnbalanced(t *testing.T) {
	for _, text := range []string{
		"${sum(}",
		"${[1, 2)}",
		"${(\"}\"",
		"${\"missing quote}",
	} {
		_, err := ParseSubstitutions(text)
		require.Error(t, err, text)
	}
}

func TestRowEngine(t *testing.T) {
	engine, err := NewRowEngine()
	require.NoError(t, err)

	const largest = "rows.all(r, r.accepted <= value)"

	require.NoError(t, engine.Compile(largest, "has(row.missing)"))
	require.Error(t, engine.Compile("value <"))

	rows := []map[string]any{{"accepted": 40}, {"accepted": 180}}
	for i, row := range rows {
		got, matchErr := engine.Match(
			t.Context(),
			largest,
			row,
			row["accepted"],
			rows,
		)
		require.NoError(t, matchErr)
		require.Equal(t, i == 1, got)
	}

	matched, err := engine.Match(
		t.Context(),
		"has(row.missing)",
		rows[0],
		nil,
		rows,
	)
	require.NoError(t, err)
	require.False(t, matched)

	for _, expression := range []string{"row.missing > 5", "value + 1"} {
		matched, err = engine.Match(t.Context(), expression, rows[0], 40, rows)
		require.Error(t, err)
		require.False(t, matched)
	}
}
