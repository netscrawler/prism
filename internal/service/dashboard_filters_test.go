package service

import (
	"encoding/json"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/dsl"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestDashboardDependentOptions(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{{ID: "a"}, {ID: "b"}},
		Items:  []dsl.DashboardItem{{Panel: "a"}, {Panel: "b"}},
		Variables: []dsl.DashboardVariable{
			{
				ID:           "store",
				Type:         "multi",
				Scope:        "panel",
				Target:       "a",
				Column:       "id",
				Source:       &dsl.DashboardSource{},
				OptionColumn: "id",
				DependsOn:    map[string]string{"city": "location"},
			},
			{
				ID:           "city",
				Type:         "single",
				Scope:        "panel",
				Target:       "a",
				Column:       "location",
				Source:       &dsl.DashboardSource{},
				OptionColumn: "city",
				DependsOn:    map[string]string{"country": "code"},
			},
			{
				ID:      "country",
				Type:    "single",
				Scope:   "panel",
				Target:  "b",
				Column:  "code",
				Options: []string{"RU", "KZ"},
			},
		},
	}
	stores := &table.Table{
		Columns: []table.Column{{Name: "location"}, {Name: "id"}},
		Rows: [][]any{
			{"Omsk", int64(1)},
			{"Perm", int64(2)},
			{"Omsk", int64(3)},
			{"Omsk", nil},
		},
	}
	cities := &table.Table{
		Columns: []table.Column{{Name: "code"}, {Name: "city"}},
		Rows: [][]any{
			{"RU", "Omsk"},
			{"RU", "Perm"},
			{"KZ", "Almaty"},
			{"RU", "Omsk"},
		},
	}
	sources := map[string]DashboardPanelResult{
		"store": {Data: stores},
		"city":  {Data: cities},
	}
	values := map[string]json.RawMessage{
		"country": []byte(`"RU"`),
		"city":    []byte(`"Omsk"`),
		"store":   []byte(`["1","3"]`),
	}
	panels := map[string]DashboardPanelResult{
		"a": {Data: stores},
		"b": {Data: cities},
	}
	options, err := filterDashboard(
		doc,
		DashboardQuery{Values: values},
		panels,
		sources,
	)
	require.NoError(t, err)
	require.Equal(
		t,
		map[string][]string{
			"country": {"RU", "KZ"},
			"city":    {"Omsk", "Perm"},
			"store":   {"1", "3"},
		},
		options,
	)
	require.Equal(
		t,
		[][]any{stores.Rows[0], stores.Rows[2]},
		panels["a"].Data.Rows,
	)

	// Повтор страны не должен сузить варианты городов до проверки общего выбора.
	panels["b"] = DashboardPanelResult{Data: cities}

	delete(values, "country")

	query := DashboardQuery{
		Values: values,
		Repeat: &DashboardRepeat{ID: "country", Value: new("KZ")},
	}

	options, err = filterDashboard(doc, query, panels, sources)
	require.NoError(t, err)
	require.Equal(t, []string{"Omsk", "Perm", "Almaty"}, options["city"])
	require.Equal(t, [][]any{cities.Rows[2]}, panels["b"].Data.Rows)
	require.Equal(
		t,
		[][]any{stores.Rows[0], stores.Rows[2]},
		panels["a"].Data.Rows,
	)

	query.Repeat = &DashboardRepeat{ID: "store", Value: new("3")}
	_, err = filterDashboard(doc, query, panels, sources)
	require.NoError(t, err)
	require.Equal(t, [][]any{stores.Rows[2]}, panels["a"].Data.Rows)

	values["country"] = []byte(`"RU"`)

	for _, repeat := range []DashboardRepeat{
		{ID: "country", Value: new("KZ")},
		{ID: "city", Value: new("Almaty")},
		{ID: "store", Value: new("2")},
		{ID: "missing", Value: new("x")},
		{ID: "country"},
	} {
		query.Repeat = &repeat
		_, err = filterDashboard(doc, query, panels, sources)

		var invalid *auth.ValidationError

		require.ErrorAs(t, err, &invalid)
		require.Equal(t, "invalid_variable", invalid.Code)
		require.Equal(t, "repeat", invalid.Field)
	}

	values["country"] = []byte(`"KZ"`)
	_, err = filterDashboard(
		doc,
		DashboardQuery{Values: values},
		panels,
		sources,
	)

	var issue *auth.ValidationError

	require.ErrorAs(t, err, &issue)
	require.Equal(t, "values/city", issue.Field)

	sources["city"] = DashboardPanelResult{Error: "secret"}
	options, err = filterDashboard(
		doc,
		DashboardQuery{Values: values},
		panels,
		sources,
	)
	require.NoError(t, err)
	require.NotContains(t, options, "store")
	require.NotContains(t, options, "city")
	require.Equal(
		t,
		DashboardPanelResult{Error: dashboardPanelError},
		panels["a"],
	)
	require.Empty(t, panels["b"].Error)

	values["city"] = []byte("1")
	_, err = filterDashboard(
		doc,
		DashboardQuery{Values: values},
		panels,
		sources,
	)
	require.ErrorAs(t, err, &issue)
	require.Equal(t, "values/city", issue.Field)
}

func TestDashboardFilterTypesAndScopes(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 1, 1, 16, 0, 0, 0, time.UTC)
	data := &table.Table{
		Columns: []table.Column{
			{Name: "name"},
			{Name: "n"},
			{Name: "day"},
			{Name: "ok"},
		},
		Rows: [][]any{
			{
				"A",
				int64(0),
				day,
				false,
			},
			{"A", 2.5, day.AddDate(0, 0, 1), false},
			{"A", int64(0), day, true},
			{"B", 0, day, false},
			{"A", -1, day, false},
			{"A", 2.5, day.AddDate(0, 0, 2), false},
		},
	}
	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{
			{ID: "a"},
			{ID: "b"},
			{ID: "c"},
			{ID: "d"},
			{ID: "e"},
			{ID: "f"},
		},
		Items: []dsl.DashboardItem{{Panel: "d"}, {Panel: "e"}, {Panel: "f"}},
		Tabs: []dsl.DashboardTab{
			{
				ID: "t",
				Items: []dsl.DashboardItem{
					{
						Group: &dsl.DashboardGroup{
							ID:     "g",
							Panels: []string{"a", "b"},
						},
					},
					{Panel: "c"},
				},
			},
		},
		Variables: []dsl.DashboardVariable{
			{
				ID:      "name",
				Type:    "text",
				Column:  "name",
				Scope:   "dashboard",
				Exclude: []string{"d"},
			},
			{
				ID:      "n",
				Type:    "range",
				Column:  "n",
				Scope:   "tab",
				Target:  "t",
				Exclude: []string{"c"},
			},
			{
				ID:     "period",
				Type:   "period",
				Column: "day",
				Scope:  "group",
				Target: "g",
			},
			{ID: "ok", Type: "toggle", Column: "ok", Scope: "tab", Target: "t"},
			{
				ID:     "day",
				Type:   "date",
				Column: "day",
				Scope:  "panel",
				Target: "a",
			},
			{
				ID:     "zero",
				Type:   "number",
				Column: "n",
				Scope:  "panel",
				Target: "e",
			},
			{
				ID:     "bad",
				Type:   "number",
				Column: "missing",
				Scope:  "panel",
				Target: "f",
			},
		},
	}
	panels := map[string]DashboardPanelResult{}

	for _, p := range doc.Panels {
		panels[p.ID] = DashboardPanelResult{Data: data}
	}

	_, err := filterDashboard(
		doc,
		DashboardQuery{Values: map[string]json.RawMessage{
			"name": []byte(
				`"A"`,
			),
			"n":      []byte(`[0,2.5]`),
			"period": []byte(`["2026-01-01","2026-01-02"]`),
			"ok":     []byte("false"),
			"day":    []byte(`"2026-01-01"`),
			"zero":   []byte("0"),
			"bad":    []byte("1"),
		}},
		panels,
		nil,
	)
	require.NoError(t, err)

	rows := data.Rows
	require.Len(t, rows, 6)
	require.Equal(t, rows[:1], panels["a"].Data.Rows)
	require.Equal(t, rows[:2], panels["b"].Data.Rows)
	require.Equal(
		t,
		[][]any{rows[0], rows[1], rows[4], rows[5]},
		panels["c"].Data.Rows,
	)
	require.Same(t, data, panels["d"].Data)
	require.Equal(t, [][]any{rows[0], rows[2]}, panels["e"].Data.Rows)
	require.Equal(
		t,
		DashboardPanelResult{Error: dashboardPanelError},
		panels["f"],
	)
}

func TestDashboardInvalidValues(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{}
	for _, kind := range []string{"text", "single", "multi", "toggle", "date", "number", "range", "period"} {
		v := dsl.DashboardVariable{ID: kind, Type: kind}
		if kind == "single" || kind == "multi" {
			v.Options = []string{"a"}
		}

		doc.Variables = append(doc.Variables, v)
	}

	for key, invalid := range map[string][]string{
		"unknown": {"1"}, "text": {"null", "1"}, "single": {`"x"`, "false"}, "multi": {`["a","x"]`, `[null]`, `"a"`}, "toggle": {"0", "null"}, "date": {`"2025-02-29"`}, "number": {`"1"`, "1e999"}, "range": {"[2,1]", "[null,1]", "[1,2,3]"}, "period": {`["2026-01-02","2026-01-01"]`, `["2026-02-29","2026-03-01"]`},
	} {
		for _, raw := range invalid {
			_, err := filterDashboard(
				doc,
				DashboardQuery{
					Values: map[string]json.RawMessage{key: []byte(raw)},
				},
				nil,
				nil,
			)

			var issue *auth.ValidationError

			require.ErrorAs(t, err, &issue)
			require.Equal(t, "values/"+key, issue.Field, raw)
		}
	}
}

func TestDashboardLargeIntegers(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ kind, raw string }{
		{"number", "9007199254740993"},
		{"range", "[9007199254740993,9007199254740994]"},
	} {
		match := dashboardPredicate(tc.kind, []byte(tc.raw), nil)
		require.NotNil(t, match)
		require.True(t, match(int64(9007199254740993)))
		require.False(t, match(int64(9007199254740992)))
	}

	require.Nil(
		t,
		dashboardPredicate(
			"range",
			[]byte("[9007199254740993,9007199254740992]"),
			nil,
		),
	)
}
