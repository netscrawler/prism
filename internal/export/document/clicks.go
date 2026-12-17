package document

import (
	"context"
	"slices"
	"time"

	"support_bot/internal/export/expr"
	"support_bot/internal/export/format"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
)

const (
	clickURL = "url"
)

// ClickMap сопоставляет ID блока с действием и значениями показанных строк.
type ClickMap map[string]ClickBlock

// ClickBlock хранит описание действия и значения по индексу строки.
type ClickBlock struct {
	Action layout.OnClick   `json:"action"`
	Rows   []map[string]any `json:"rows"`
}

// ClickMap возвращает действия разрешённого документа.
func (d *Doc) ClickMap() (ClickMap, error) {
	if d.clickErr != nil {
		return nil, d.clickErr
	}

	result := make(ClickMap)
	for _, tab := range d.Tabs {
		for _, row := range tab.Rows {
			for _, block := range row.Blocks {
				if block.Click != nil {
					result[block.ID] = *block.Click
				}
			}
		}
	}

	return result, nil
}

// PDFLinks возвращает готовые адреса по ID блока и исходному индексу строки.
func (d *Doc) PDFLinks() (map[string][]string, error) {
	if d.linkErr != nil {
		return nil, d.linkErr
	}

	var result map[string][]string

	for _, tab := range d.Tabs {
		for _, row := range tab.Rows {
			for _, block := range row.Blocks {
				if block.Click == nil ||
					block.Click.Action.Action != clickURL ||
					len(block.Click.Rows) == 0 {
					continue
				}

				if result == nil {
					result = make(map[string][]string)
				}

				links := make([]string, len(block.Click.Rows))
				for index, values := range block.Click.Rows {
					if address, ok := values[clickURL].(string); ok {
						links[index] = address
					}
				}

				result[block.ID] = links
			}
		}
	}

	return result, nil
}

func resolveClickBlock(
	ctx context.Context,
	action layout.OnClick,
	columns []table.Column,
	rows [][]any,
	location *time.Location,
	visible []bool,
) (*ClickBlock, error) {
	click := &ClickBlock{
		Action: action,
		Rows:   make([]map[string]any, len(rows)),
	}
	if action.Action == clickURL {
		click.Action.URL = ""

		err := resolveClickURLs(
			ctx,
			action.URL,
			columns,
			rows,
			location,
			click.Rows,
			visible,
		)

		return click, err
	}

	fields := make(map[string]int)
	for _, field := range action.Params {
		fields[field] = -1
	}

	if action.Action == "filter" {
		fields[action.Field] = -1
	}

	for field := range fields {
		index := slices.IndexFunc(
			columns,
			func(col table.Column) bool { return col.Name == field },
		)
		if index < 0 {
			return nil, blockFailure(
				"Поле действия отсутствует во входной таблице.",
			)
		}

		fields[field] = index
	}

	for i, row := range rows {
		if i < len(visible) && !visible[i] {
			continue
		}

		if err := ctx.Err(); err != nil {
			return nil, err
		}

		values := make(map[string]any, len(fields))
		for name, index := range fields {
			value := row[index]
			if date, ok := value.(time.Time); ok &&
				columns[index].Type == table.Date {
				value = date.Format(time.DateOnly)
			}

			values[name] = value
		}

		click.Rows[i] = values
	}

	return click, nil
}

func resolveClickURLs(
	ctx context.Context,
	template string,
	columns []table.Column,
	rows [][]any,
	location *time.Location,
	results []map[string]any,
	visible []bool,
) error {
	env, err := expr.URLEnv()
	if err != nil {
		return err
	}

	input, err := tableCELRows(ctx, columns, rows)
	if err != nil {
		return err
	}

	programs := make(map[string]cel.Program)
	for i, row := range input {
		if i < len(visible) && !visible[i] {
			continue
		}

		link, err := expr.Interpolate(
			template,
			func(source string) (string, error) {
				program, ok := programs[source]
				if !ok {
					ast, issues := env.Compile(source)
					if compileErr := issues.Err(); compileErr != nil {
						return "", compileErr
					}

					prepared, programErr := env.Program(
						ast,
						cel.InterruptCheckFrequency(100),
					)
					if programErr != nil {
						return "", programErr
					}

					program, programs[source] = prepared, prepared
				}

				value, _, evalErr := program.ContextEval(
					ctx,
					map[string]any{"row": row},
				)
				if evalErr != nil || value == types.NullValue {
					return "", evalErr
				}

				return format.FormatValue(
					value.Value(),
					format.Spec{},
					location,
				), nil
			},
		)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}

			return blockFailure("Не удалось вычислить адрес действия.")
		}

		if !layout.IsClickURL(link) {
			return blockFailure("Адрес действия должен быть HTTP или HTTPS.")
		}

		results[i] = map[string]any{clickURL: link}
	}

	return ctx.Err()
}

func visibleChartRows(chart *ChartView, count int) []bool {
	if chart == nil || chart.Gauge != nil {
		return nil
	}

	visible := make([]bool, count)
	for _, series := range chart.Series {
		for _, point := range series.Points {
			if chart.XType == "time" && point.X == nil {
				continue
			}

			switch chart.Kind {
			case layout.ChartKindTreemap:
				visible[point.RowIndex] = true
			case layout.ChartKindHeatmap,
				layout.ChartKindSankey,
				layout.ChartKindPie,
				layout.ChartKindDoughnut,
				layout.ChartKindFunnel:
				visible[point.RowIndex] = point.Value != nil
			default:
				visible[point.RowIndex] = visible[point.RowIndex] ||
					point.Y != nil
			}
		}
	}

	return visible
}
