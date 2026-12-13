package document

import (
	"testing"

	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestTableConditionalRuleOrder(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{
			{Name: "amount", Type: table.Integer},
			{Name: "label", Type: table.String},
			{Name: "hidden", Type: table.Integer},
		},
		Rows: [][]any{{20, "shown", 1}, {40, "hidden", 99}},
	}
	doc, err := resolveTableDocument(t.Context(), source, layout.TableOptions{
		Columns: []layout.Column{{Field: "amount"}, {Field: "label"}},
		Limit:   new(1),
		Conditional: []layout.Condition{
			{Target: "row", When: "true", Style: "muted"},
			{
				Target:  "cell",
				Columns: []string{"amount"},
				When:    "value == 20",
				Style:   "warning",
				Bold:    new(true),
			},
			{
				Target:  "cell",
				Columns: []string{"amount"},
				When:    "value == 20 && row.hidden == 1 && rows[1].hidden == 99",
				Style:   "good",
				BG:      "red",
				FG:      "paper",
				Bold:    new(false),
				Italic:  new(true),
			},
			{
				Target: "row",
				When:   "value == null",
				Style:  "bad",
				BG:     "blue",
				Bold:   new(true),
			},
		},
	})
	require.NoError(t, err)

	view := doc.Tabs[0].Rows[0].Blocks[0].Table
	require.Equal(
		t,
		Decoration{BG: "#B42318", FG: "#FFFFFF", Italic: true},
		view.Cells[0][0].Style,
	)

	wantRow := Decoration{BG: "#1D4ED8", FG: "#B42318", Bold: true}
	require.Equal(t, wantRow, view.Cells[0][1].Style)
	require.Equal(t, wantRow, view.AllCells[1][0].Style)
}

func TestTableScaleAndMiniBarUseAllRows(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{{Name: "amount", Type: table.Integer}},
		Rows:    [][]any{{0}, {50}, {nil}, {-100}, {200}},
	}
	doc, err := resolveTableDocument(t.Context(), source, layout.TableOptions{
		Columns: []layout.Column{{Field: "amount", Bar: &layout.MiniBar{}}},
		Limit:   new(2),
		Conditional: []layout.Condition{{Scale: &layout.ColorScale{
			Field: "amount", Stops: []string{"blue", "red"},
		}}},
	})
	require.NoError(t, err)

	view := doc.Tabs[0].Rows[0].Blocks[0].Table
	require.Equal(t, []string{"#1D4ED8"}, view.BarColors)
	require.Equal(t, "#775084", view.Cells[1][0].Style.BG)
	require.Equal(t, new(0.0), view.Cells[0][0].Bar)
	require.Equal(t, new(0.25), view.Cells[1][0].Bar)
	require.Equal(t, new(-0.5), view.AllCells[3][0].Bar)
	require.Equal(t, new(1.0), view.AllCells[4][0].Bar)
	require.Nil(t, view.AllCells[2][0].Bar)
	require.Empty(t, view.AllCells[2][0].Style.BG)
}

func TestTableScaleOrderAndClamp(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{{Name: "amount", Type: table.Integer}},
		Rows:    [][]any{{-40}, {-10}, {0}, {40}},
	}
	doc, err := resolveTableDocument(t.Context(), source, layout.TableOptions{
		Conditional: []layout.Condition{
			{
				Target: "cell", Columns: []string{"amount"}, When: "true",
				BG: "paper", FG: "teal", Bold: new(true),
			},
			{Scale: &layout.ColorScale{
				Field: "amount",
				Stops: []string{"blue", "paper", "red"},
				Min:   new(-20.),
				Max:   new(20.),
			}},
			{
				Target:  "cell",
				Columns: []string{"amount"},
				When:    "value == -10",
				BG:      "green",
			},
		},
	})
	require.NoError(t, err)

	view := doc.Tabs[0].Rows[0].Blocks[0].Table
	require.Equal(
		t,
		Decoration{BG: "#1d4ed8", FG: "#0C6B64", Bold: true},
		view.Cells[0][0].Style,
	)
	require.Equal(t, Decoration{BG: "#136732"}, view.Cells[1][0].Style)
	require.Equal(
		t,
		Decoration{BG: "#ffffff", FG: "#0C6B64", Bold: true},
		view.Cells[2][0].Style,
	)
	require.Equal(
		t,
		Decoration{BG: "#b42318", FG: "#0C6B64", Bold: true},
		view.Cells[3][0].Style,
	)
}

func TestTableConditionalErrorOutsideLimit(t *testing.T) {
	source := table.Table{
		Columns: []table.Column{{Name: "input", Type: table.String}},
		Rows:    [][]any{{"1"}, {"private-value"}},
	}
	doc, err := resolveTableDocument(t.Context(), source, layout.TableOptions{
		Limit: new(1),
		Conditional: []layout.Condition{{
			Target: "row", When: "int(row.input) > 0", Style: "good",
		}},
	})
	require.Nil(t, doc)

	var failure BlockError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, RenderFailed, failure.Code)
	require.Equal(t, "/nodes/2/properties/layout/rows/0/blocks/0", failure.Path)
	require.NotContains(t, failure.Message, "private-value")
	require.NotContains(t, failure.Message, "row.input")
}
