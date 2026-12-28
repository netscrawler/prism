package dataset

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/params"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestResolve(t *testing.T) {
	t.Parallel()

	root, child := uuid.New(), uuid.New()
	nested := dsl.Node{
		ID:        "first",
		Component: dsl.DatasetSource,
		Properties: []byte(fmt.Sprintf(
			`{"dataset_id":%q,"table":"orders","version":1,"references":{"id":"customer","day":"date"},"constants":{"limit":5}}`,
			child,
		)),
	}
	duplicate := nested

	duplicate.ID = "second"

	outer := dsl.Dataset{
		Nodes:   []dsl.Node{nested, duplicate},
		Outputs: []dsl.DatasetOutput{{Table: "sales"}},
		Parameters: []params.Decl{
			{
				Name:    "customer",
				Type:    params.TypeInteger,
				Default: json.RawMessage("9007199254740993"),
			},
			{
				Name:    "date",
				Type:    params.TypeDate,
				Default: json.RawMessage(`"2026-12-28"`),
			},
		},
	}
	inner := dsl.Dataset{
		Outputs: []dsl.DatasetOutput{{Table: "orders"}},
		Parameters: []params.Decl{
			{
				Name:    "id",
				Type:    params.TypeInteger,
				Minimum: json.RawMessage("1"),
			},
			{Name: "day", Type: params.TypeDate},
			{Name: "limit", Type: params.TypeInteger, Required: true},
			{
				Name:    "region",
				Type:    params.TypeString,
				Default: json.RawMessage(`"west"`),
			},
		},
	}
	versions := map[uuid.UUID]Publications{
		root:  {Latest: 3, Versions: map[int]dsl.Dataset{3: outer}},
		child: {Latest: 2, Versions: map[int]dsl.Dataset{1: inner, 2: inner}},
	}
	load := func(id uuid.UUID, _ *int) (Publications, error) { return versions[id], nil }
	src := Source{ID: root, Table: "sales"}
	p, err := Resolve(src, load)
	require.NoError(t, err)
	require.Equal(t, 3, p.Selection.Version)

	input := p.Inputs["first"]
	require.NotNil(t, input)
	require.Same(t, input, p.Inputs["second"])
	require.Equal(t, 1, input.Selection.Version)
	require.Equal(
		t,
		params.Values{
			"id":     int64(9007199254740993),
			"limit":  int64(5),
			"region": "west",
			"day":    time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC),
		},
		input.Params.Values,
	)

	src.Constants = map[string]json.RawMessage{
		"customer": json.RawMessage("9007199254740993"),
	}

	again, err := Resolve(src, load)
	require.NoError(t, err)
	require.Equal(t, p.Key, again.Key)

	src.Constants["customer"] = json.RawMessage("10")

	changed, err := Resolve(src, load)
	require.NoError(t, err)
	require.NotEqual(t, p.Key, changed.Key)

	src.Constants["customer"] = json.RawMessage("0")
	_, err = Resolve(src, load)
	require.ErrorIs(t, err, ErrInvalidQuery)

	src.Constants = nil
	src.Table = "private"
	_, err = Resolve(src, load)
	require.ErrorIs(t, err, ErrInvalidQuery)

	src.Table = "sales"
	inner.Nodes = []dsl.Node{
		{
			Component: dsl.DatasetSource,
			Properties: []byte(
				fmt.Sprintf(`{"dataset_id":%q,"table":"sales"}`, root),
			),
		},
	}
	versions[child].Versions[1] = inner
	_, err = Resolve(src, load)
	require.ErrorIs(t, err, ErrInvalidQuery)

	failure := errors.New("read error")

	_, err = Resolve(
		src,
		func(uuid.UUID, *int) (Publications, error) { return Publications{}, failure },
	)
	require.ErrorIs(t, err, failure)
}

func TestResolveNestedVersionKey(t *testing.T) {
	t.Parallel()

	root, child := uuid.New(), uuid.New()
	base := dsl.Dataset{Outputs: []dsl.DatasetOutput{{Table: "orders"}}}
	parent := base

	parent.Nodes = []dsl.Node{
		{
			ID:        "source",
			Component: dsl.DatasetSource,
			Properties: []byte(
				fmt.Sprintf(`{"dataset_id":%q,"table":"orders"}`, child),
			),
		},
	}

	latest := 1
	load := func(id uuid.UUID, _ *int) (Publications, error) {
		if id == root {
			return Publications{
				Latest:   1,
				Versions: map[int]dsl.Dataset{1: parent},
			}, nil
		}

		return Publications{
			Latest:   latest,
			Versions: map[int]dsl.Dataset{1: base, 2: base},
		}, nil
	}
	src := Source{ID: root, Table: "orders"}
	first, err := Resolve(src, load)
	require.NoError(t, err)

	latest++

	second, err := Resolve(src, load)
	require.NoError(t, err)
	require.NotEqual(t, first.Key, second.Key)
}
