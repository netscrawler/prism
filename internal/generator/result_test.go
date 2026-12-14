package generator

import (
	"testing"

	"support_bot/internal/export/table"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"
)

func TestResultDataHash(t *testing.T) {
	t.Parallel()

	result := Result{Dataset: models.Dataset{"orders": {{"amount": 1}}}}
	legacy := result.Dataset.Hash()

	if got := result.DataHash(); got != legacy {
		t.Fatalf("legacy hash = %q, want %q", got, legacy)
	}

	tables := map[string]*table.Table{"orders": {
		Columns: []table.Column{{Name: "amount", Type: table.Integer}},
		Rows:    [][]any{{int64(1)}},
	}}

	result.Pipeline = &pipeline.Result{FinalTables: tables}

	if got, want := result.DataHash(), pipeline.HashFinal(
		tables,
	); got == "" || got == legacy ||
		got != want {
		t.Fatalf("v2 hash = %q, want %q", got, want)
	}
}
