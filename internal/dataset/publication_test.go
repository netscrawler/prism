package dataset

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/params"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPublicationContract(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	column := table.Column{Name: "id", Type: table.Integer}
	region := table.Column{Name: "region", Type: table.String}
	old := dsl.Dataset{
		Outputs: []dsl.DatasetOutput{
			{Table: "orders", Columns: []table.Column{column}},
		},
	}

	for _, tc := range []struct {
		name    string
		columns []table.Column
		valid   bool
	}{
		{"orders", []table.Column{region, column}, true},
		{"renamed", []table.Column{column}, false},
		{"orders", nil, false},
		{"orders", []table.Column{column, column}, false},
		{"orders", []table.Column{column, {Name: "ID", Type: table.Integer}}, false},
		{"orders", []table.Column{region}, false},
		{"orders", []table.Column{{Name: "id", Type: table.String}}, false},
	} {
		next := dsl.Dataset{
			Outputs: []dsl.DatasetOutput{{Table: tc.name, Columns: tc.columns}},
		}
		require.Equal(
			t,
			tc.valid,
			ValidatePublication(id, next, &old, nil) == nil,
			"%+v",
			tc,
		)
	}
}

func TestPublicationParameters(t *testing.T) {
	t.Parallel()

	decl := func(raw string) []params.Decl {
		var d []params.Decl

		require.NoError(t, json.Unmarshal([]byte(raw), &d))

		return d
	}

	const (
		integer     = `[{"name":"n","type":"integer"}]`
		required    = `[{"name":"n","type":"integer","required":true}]`
		withDefault = `[{"name":"n","type":"integer","required":true,"default":1}]`
		small       = `[{"name":"n","type":"integer","minimum":1,"maximum":3}]`
		large       = `[{"name":"n","type":"integer","minimum":0,"maximum":4}]`
		choices     = `[{"name":"n","type":"integer","enum":[1,2]}]`
		pattern     = `[{"name":"n","type":"string","pattern":"^a"}]`
		text        = `[{"name":"n","type":"string"}]`
	)

	for _, tc := range []struct {
		old, next string
		valid     bool
	}{
		{integer, "[]", false},
		{"[]", integer, true},
		{"[]", required, false},
		{"[]", withDefault, true},
		{integer, text, false},
		{integer, required, false},
		{withDefault, required, false},
		{small, large, true},
		{large, small, false},
		{integer, small, false},
		{choices, small, true},
		{small, choices, false},
		{choices, `[{"name":"n","type":"integer","enum":[1]}]`, false},
		{pattern, text, true},
		{text, pattern, false},
	} {
		require.Equal(
			t,
			tc.valid,
			checkParameters(decl(tc.old), decl(tc.next)) == nil,
			"%+v",
			tc,
		)
	}
}

func TestPublicationDependencies(t *testing.T) {
	t.Parallel()

	a, b := uuid.New(), uuid.New()
	output := dsl.DatasetOutput{
		Table:   "orders",
		Columns: []table.Column{{Name: "id", Type: table.Integer}},
	}
	base := dsl.Dataset{Outputs: []dsl.DatasetOutput{output}}
	source := func(id uuid.UUID, extra string) dsl.Dataset {
		d := base

		d.Nodes = []dsl.Node{
			{
				Component: dsl.DatasetSource,
				Properties: []byte(
					fmt.Sprintf(
						`{"dataset_id":%q,"table":"orders"%s}`,
						id,
						extra,
					),
				),
			},
		}

		return d
	}
	versions := map[uuid.UUID]Publications{
		a: {Latest: 1, Versions: map[int]dsl.Dataset{1: base}},
		b: {
			Latest:   2,
			Versions: map[int]dsl.Dataset{1: base, 2: source(a, "")},
		},
	}
	failure := errors.New("read error")
	resolve := func(id uuid.UUID, _ *int) (Publications, error) {
		p, ok := versions[id]
		if !ok {
			return Publications{}, failure
		}

		return p, nil
	}
	validate := func(d dsl.Dataset) error { return ValidatePublication(a, d, &base, resolve) }
	require.NoError(t, validate(source(b, `,"version":1`)))
	require.ErrorIs(t, validate(source(b, "")), ErrIncompatible)
	require.ErrorIs(t, validate(source(b, `,"version":2`)), ErrIncompatible)
	require.ErrorIs(t, validate(source(b, `,"version":3`)), ErrIncompatible)
	require.ErrorIs(t, validate(source(a, `,"version":1`)), ErrIncompatible)
	require.ErrorIs(
		t,
		validate(source(b, `,"version":1,"constants":{"unknown":1}`)),
		ErrIncompatible,
	)

	versions[b].Versions[2] = source(a, `,"version":1`)
	require.NoError(t, validate(source(b, "")))

	err := ValidatePublication(a, source(uuid.New(), ""), nil, resolve)
	require.ErrorIs(t, err, failure)
	require.NotErrorIs(t, err, ErrIncompatible)
}

func TestMaterializationSource(t *testing.T) {
	t.Parallel()

	a, b := uuid.New(), uuid.New()
	out := dsl.DatasetOutput{
		Table:   "orders",
		Columns: []table.Column{{Name: "id", Type: table.Integer}},
	}
	input := &dsl.MaterializationSource{
		ID:      b,
		Table:   out.Table,
		Columns: map[string]string{"n": "id"},
	}
	target := dsl.Dataset{
		Parameters:      []params.Decl{{Name: "n", Type: params.TypeInteger}},
		Outputs:         []dsl.DatasetOutput{out},
		Materialization: &dsl.DatasetMaterialization{Dataset: input},
	}
	base := dsl.Dataset{Outputs: []dsl.DatasetOutput{out}}
	latest := base

	latest.Nodes = []dsl.Node{
		{
			ID:        "nested",
			Component: dsl.DatasetSource,
			Properties: []byte(
				fmt.Sprintf(`{"dataset_id":%q,"table":"orders"}`, a),
			),
		},
	}

	resolve := func(id uuid.UUID, _ *int) (Publications, error) {
		if id != a && id != b {
			return Publications{}, errors.New("нет доступа")
		}

		if id == a {
			return Publications{
				Latest:   1,
				Versions: map[int]dsl.Dataset{1: target},
			}, nil
		}

		return Publications{
			Latest:   2,
			Versions: map[int]dsl.Dataset{1: base, 2: latest},
		}, nil
	}
	validate := func() error { return ValidatePublication(a, target, nil, resolve) }
	require.ErrorIs(t, validate(), ErrIncompatible)

	input.Version = new(1)

	require.NoError(t, validate())

	plan, err := Resolve(Source{ID: a, Table: out.Table}, resolve)
	require.NoError(t, err)
	require.Equal(t, b, plan.Inputs[""].ID)
	require.Equal(t, 1, plan.Inputs[""].Selection.Version)

	input.Columns["n"] = "missing"

	require.ErrorIs(t, validate(), ErrIncompatible)

	input.Columns["n"] = "id"
	target.Parameters[0].Type = params.TypeString

	require.ErrorIs(t, validate(), ErrIncompatible)

	target.Parameters[0].Type = params.TypeInteger
	input.ID = a

	require.ErrorIs(t, validate(), ErrIncompatible)

	input.ID = uuid.New()

	require.EqualError(t, validate(), "нет доступа")
}
