package pipeline_test

import (
	"crypto/sha256"
	"fmt"
	"math"
	"testing"
	"time"

	"support_bot/internal/export/table"
	"support_bot/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestHashFinalIncludesTableSchemaAndOrder(t *testing.T) {
	t.Parallel()

	orders := table.Table{
		Columns: []table.Column{
			{Name: "amount", Type: table.Integer},
			{Name: "city", Type: table.String},
		},
		Rows: [][]any{{int64(1), "Казань"}, {nil, "Москва"}},
	}
	other := numbered(5)
	hash := pipeline.HashFinal(
		map[string]*table.Table{"orders": &orders, "other": other},
	)

	require.Len(t, hash, 64)
	require.Equal(
		t,
		hash,
		pipeline.HashFinal(
			map[string]*table.Table{"other": other, "orders": &orders},
		),
	)

	changed := orders

	changed.Rows = [][]any{orders.Rows[1], orders.Rows[0]}
	require.NotEqual(
		t,
		hash,
		pipeline.HashFinal(
			map[string]*table.Table{"orders": &changed, "other": other},
		),
	)

	changed.Columns = []table.Column{orders.Columns[1], orders.Columns[0]}
	changed.Rows = [][]any{{"Казань", int64(1)}, {"Москва", nil}}
	require.NotEqual(
		t,
		hash,
		pipeline.HashFinal(
			map[string]*table.Table{"orders": &changed, "other": other},
		),
	)

	changed.Columns = []table.Column{
		{Name: "amount", Type: table.Number},
		orders.Columns[1],
	}
	changed.Rows = [][]any{{float64(1), "Казань"}, orders.Rows[1]}
	require.NotEqual(
		t,
		hash,
		pipeline.HashFinal(
			map[string]*table.Table{"orders": &changed, "other": other},
		),
	)
}

func TestHashFinalCanonicalCellValues(t *testing.T) {
	t.Parallel()

	instant := time.Date(
		2026,
		12,
		14,
		14,
		30,
		0,
		123,
		time.FixedZone("test", 3*60*60),
	)
	data := &table.Table{
		Columns: []table.Column{
			{Name: "amount", Type: table.Number},
			{Name: "time", Type: table.DateTime},
			{Name: "duration", Type: table.Duration},
		},
		Rows: [][]any{
			{1e20, instant, time.Second},
			{math.Inf(1), nil, nil},
			{math.Inf(-1), nil, nil},
			{math.NaN(), nil, nil},
			{nil, nil, nil},
		},
	}
	tables := map[string]*table.Table{"orders": data}
	canonical := `{"orders":{"columns":[{"name":"amount","type":"number"},{"name":"time","type":"datetime"},{"name":"duration","type":"duration"}],"rows":[[1e+20,"2026-12-14T11:30:00.000000123Z",1000000000],["+Inf",null,null],["-Inf",null,null],["NaN",null,null],[null,null,null]]}}`
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))

	require.Equal(t, want, pipeline.HashFinal(tables))

	data.Rows[0][1] = instant.UTC()

	require.Equal(t, want, pipeline.HashFinal(tables))
}
