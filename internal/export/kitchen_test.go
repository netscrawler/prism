package export

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/render/html"
	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func kitchenInput(t *testing.T) Input {
	t.Helper()

	properties, err := os.ReadFile("testdata/kitchen/report.json")
	require.NoError(t, err)

	rawTables, err := os.ReadFile("testdata/kitchen/tables.json")
	require.NoError(t, err)

	var report layout.Report

	var tables map[string]table.Table

	require.NoError(t, json.Unmarshal(properties, &report))
	require.NoError(t, json.Unmarshal(rawTables, &tables))
	require.Empty(
		t,
		layout.Validate(properties, slices.Sorted(maps.Keys(tables))),
	)

	const ordersPerRegion = 16

	orders := tables["orders"]
	seeds := orders.Rows

	orders.Rows = make([][]any, 0, len(seeds)*ordersPerRegion)
	// По 16 заказов на регион дают таблицу длиннее листа A4.
	for _, seed := range seeds {
		for i := range ordersPerRegion {
			row := slices.Clone(seed)

			row[0] = fmt.Sprintf("%s %02d", seed[0], i+1)
			orders.Rows = append(orders.Rows, row)
		}
	}

	tables["orders"] = orders

	return Input{
		Tables:      tables,
		Layout:      report.Layout,
		Formats:     report.Formats,
		PageContext: document.PageContext{Title: report.Title},
		FileName:    report.FileName,
	}
}

func TestKitchenFixture(t *testing.T) {
	t.Parallel()

	in := kitchenInput(t)
	require.Len(t, in.Layout.Tabs, 2)

	blockTypes := make(map[layout.BlockType]bool)
	chartKinds := make(map[layout.ChartKind]bool)
	blockIDs := make(map[string]bool)

	for _, tab := range in.Layout.Tabs {
		for _, row := range tab.Rows {
			for _, block := range row.Blocks {
				require.False(
					t,
					blockIDs[block.ID],
					"duplicate block ID: %s",
					block.ID,
				)

				blockIDs[block.ID] = true
				blockTypes[block.Type] = true

				if block.Type == layout.BlockTypeChart {
					chartKinds[block.Kind] = true
				}
			}
		}
	}

	var schema struct {
		Defs struct {
			Block struct {
				Properties struct {
					Type struct {
						Enum []layout.BlockType `json:"enum"`
					} `json:"type"`
				} `json:"properties"`
				OneOf []struct {
					Then struct {
						Properties struct {
							Kind struct {
								Enum []layout.ChartKind `json:"enum"`
							} `json:"kind"`
						} `json:"properties"`
					} `json:"then"`
				} `json:"oneOf"`
			} `json:"block"`
		} `json:"$defs"`
	}

	require.NoError(t, json.Unmarshal(layout.JSONSchema(), &schema))
	require.ElementsMatch(
		t,
		schema.Defs.Block.Properties.Type.Enum,
		slices.Collect(maps.Keys(blockTypes)),
	)

	var registeredKinds []layout.ChartKind

	for _, branch := range schema.Defs.Block.OneOf {
		registeredKinds = append(
			registeredKinds,
			branch.Then.Properties.Kind.Enum...)
	}

	require.ElementsMatch(
		t,
		registeredKinds,
		slices.Collect(maps.Keys(chartKinds)),
	)

	doc, err := document.Resolve(
		t.Context(),
		in.Tables,
		in.Layout,
		in.PageContext,
	)
	require.NoError(t, err)

	markup, err := html.Render(doc)
	require.NoError(t, err)

	rendered := string(markup.HTML)
	require.Equal(t, len(chartKinds), strings.Count(rendered, " data-chart>"))
	require.Equal(
		t,
		len(in.Tables["orders"].Rows),
		strings.Count(rendered, `class="table-row"`),
	)

	for _, attribute := range []string{
		` cell-bold"`,
		`class="mini-bar negative"`,
		`class="table-group"`,
		`class="table-totals"`,
		`style="background-color:`,
	} {
		require.Contains(t, rendered, attribute)
	}
}
