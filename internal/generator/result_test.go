package generator

import (
	"testing"

	"prism/internal/export/table"
	"prism/internal/pipeline"
)

func TestResultDataHash(t *testing.T) {
	t.Parallel()

	tables := map[string]*table.Table{"orders": {
		Columns: []table.Column{{Name: "amount", Type: table.Integer}},
		Rows:    [][]any{{int64(1)}},
	}}

	result := Result{Pipeline: &pipeline.Result{FinalTables: tables}}

	if got, want := result.DataHash(), pipeline.HashFinal(
		tables,
	); got == "" ||
		got != want {
		t.Fatalf("v2 hash = %q, want %q", got, want)
	}
}
