package xlsx

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"

	"support_bot/internal/export/document"
	"support_bot/internal/export/layout"

	"github.com/xuri/excelize/v2"
)

var (
	chartSeriesXML = regexp.MustCompile(
		`<ser><idx val="(\d+)"></idx><order val="\d+"></order>`,
	)
	chartXRefXML = regexp.MustCompile(
		`<(xVal|cat)><strRef>([^<]*(?:<f>[^<]*</f>)?)</strRef></[^>]+>`,
	)
	categoryOnlyAxisXML = regexp.MustCompile(
		`<(auto|lblAlgn|lblOffset|noMultiLvlLbl|tickLblSkip) [^>]+></[^>]+>`,
	)
	dateCategoryOnlyXML = regexp.MustCompile(
		`<(lblAlgn|noMultiLvlLbl|tickLblSkip) [^>]+></[^>]+>`,
	)
	radarColorXML = regexp.MustCompile(
		`<ser>(.*?)<spPr><a:solidFill>(.*?)</a:solidFill></spPr>`,
	)
	horizontalBarAxesXML = regexp.MustCompile(
		`(<catAx>.*?<axPos val=")b(".*?</catAx><valAx>.*?<axPos val=")l(")`,
	)
)

func finalizeChartXML(
	book *excelize.File,
	part string,
	view *document.ChartView,
	order []int,
	onlySecondary bool,
) error {
	data, found := book.Pkg.Load(part)
	raw, ok := data.([]byte)

	if !found || !ok ||
		!bytes.Contains(
			raw,
			[]byte(
				`<chartSpace xmlns="http://schemas.openxmlformats.org/drawingml/2006/chart"`,
			),
		) {
		return errors.New("xlsx chart XML is unavailable")
	}

	if view.Kind == layout.ChartKindLine && view.Stacked {
		// Excelize has no LineStacked enum. The line chart schema accepts stacked grouping.
		raw = bytes.Replace(
			raw,
			[]byte(`<grouping val="standard"></grouping>`),
			[]byte(`<grouping val="stacked"></grouping>`),
			1,
		)
	}

	if view.Kind == layout.ChartKindCombo {
		raw = renumberChartSeries(raw, order)
		if onlySecondary {
			raw = bytes.Replace(
				raw,
				[]byte(`<axPos val="l"></axPos>`),
				[]byte(`<axPos val="r"></axPos>`),
				1,
			)
			raw = bytes.Replace(
				raw,
				[]byte(`<crosses val="autoZero"></crosses>`),
				[]byte(`<crosses val="max"></crosses>`),
				1,
			)
		}
	}

	if view.Kind == layout.ChartKindBar && view.Horizontal {
		raw = horizontalBarAxesXML.ReplaceAll(raw, []byte(`${1}l${2}b${3}`))
	}

	if isXYChart(view.Kind) {
		raw = chartXRefXML.ReplaceAll(
			raw,
			[]byte(`<$1><numRef>$2</numRef></$1>`),
		)
		// Excelize writes the XY X axis with catAx-only children under valAx.
		raw = categoryOnlyAxisXML.ReplaceAll(raw, nil)
		if view.XType != chartTime {
			raw = bytes.Replace(
				raw,
				[]byte("</valAx>"),
				[]byte(`<majorUnit val="1"></majorUnit></valAx>`),
				1,
			)
		}
	}

	if view.XType == chartTime && !isXYChart(view.Kind) {
		raw = chartXRefXML.ReplaceAll(
			raw,
			[]byte(`<$1><numRef>$2</numRef></$1>`),
		)
		raw = dateCategoryOnlyXML.ReplaceAll(raw, nil)
		raw = bytes.ReplaceAll(raw, []byte("<catAx>"), []byte("<dateAx>"))
		raw = bytes.ReplaceAll(raw, []byte("</catAx>"), []byte("</dateAx>"))
	}

	if view.Kind == layout.ChartKindRadar {
		// Radar strokes use the line fill, which Excelize omits for this chart kind.
		raw = radarColorXML.ReplaceAll(
			raw,
			[]byte(
				`<ser>$1<spPr><a:solidFill>$2</a:solidFill><a:ln><a:solidFill>$2</a:solidFill></a:ln></spPr>`,
			),
		)
	}

	book.Pkg.Store(part, raw)

	return nil
}

func renumberChartSeries(raw []byte, order []int) []byte {
	return chartSeriesXML.ReplaceAllFunc(raw, func(match []byte) []byte {
		groups := chartSeriesXML.FindSubmatch(match)
		old, err := strconv.Atoi(string(groups[1]))

		if err != nil || old >= len(order) {
			return match
		}

		index := strconv.Itoa(order[old])

		return []byte(
			`<ser><idx val="` + index + `"></idx><order val="` + index + `"></order>`,
		)
	})
}
