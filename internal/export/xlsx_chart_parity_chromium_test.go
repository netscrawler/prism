//go:build chromium

package export

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"golang.org/x/net/html"
)

type kitchenDrawingPosition struct {
	Col    int `xml:"col"`
	ColOff int `xml:"colOff"`
	Row    int `xml:"row"`
}

type kitchenDrawing struct {
	From  kitchenDrawingPosition `xml:"from"`
	To    kitchenDrawingPosition `xml:"to"`
	Chart struct {
		Rel string `xml:"id,attr"`
	} `xml:"graphicFrame>graphic>graphicData>chart"`
	Picture struct {
		Description string `xml:"descr,attr"`
	} `xml:"pic>nvPicPr>cNvPr"`
	ChartPart string `xml:"-"`
}

type kitchenRelationship struct {
	ID     string `xml:"Id,attr"`
	Target string `xml:"Target,attr"`
}

func kitchenTarget(
	t *testing.T,
	book *excelize.File,
	from, relationship string,
) string {
	t.Helper()

	var rels struct {
		Items []kitchenRelationship `xml:"Relationship"`
	}

	dir, file := path.Split(from)
	relPath := path.Join(dir, "_rels", file+".rels")
	require.NoError(t, xml.Unmarshal(kitchenPart(t, book, relPath), &rels))

	for _, rel := range rels.Items {
		if rel.ID == relationship {
			if absolute, ok := strings.CutPrefix(rel.Target, "/"); ok {
				return absolute
			}

			return path.Join(dir, rel.Target)
		}
	}

	t.Fatalf("missing relationship %q in %s", relationship, relPath)

	return ""
}

func kitchenDrawings(
	t *testing.T,
	book *excelize.File,
	sheet string,
) map[image.Point]kitchenDrawing {
	t.Helper()

	var workbook struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			Rel  string `xml:"id,attr"`
		} `xml:"sheets>sheet"`
	}

	const workbookPart = "xl/workbook.xml"

	require.NoError(
		t,
		xml.Unmarshal(kitchenPart(t, book, workbookPart), &workbook),
	)

	sheetIndex := slices.IndexFunc(workbook.Sheets, func(item struct {
		Name string `xml:"name,attr"`
		Rel  string `xml:"id,attr"`
	},
	) bool {
		return item.Name == sheet
	})
	require.NotEqual(t, -1, sheetIndex)

	sheetPart := kitchenTarget(
		t,
		book,
		workbookPart,
		workbook.Sheets[sheetIndex].Rel,
	)

	var worksheet struct {
		Drawing struct {
			Rel string `xml:"id,attr"`
		} `xml:"drawing"`
	}

	require.NoError(
		t,
		xml.Unmarshal(kitchenPart(t, book, sheetPart), &worksheet),
	)
	require.NotEmpty(t, worksheet.Drawing.Rel)

	drawingPart := kitchenTarget(t, book, sheetPart, worksheet.Drawing.Rel)

	var drawings struct {
		Anchors []kitchenDrawing `xml:"twoCellAnchor"`
	}

	require.NoError(
		t,
		xml.Unmarshal(kitchenPart(t, book, drawingPart), &drawings),
	)

	byPosition := make(map[image.Point]kitchenDrawing)
	for _, item := range drawings.Anchors {
		at := image.Pt(item.From.Col+1, item.From.Row+1)
		require.NotContains(t, byPosition, at)

		if item.Chart.Rel != "" {
			item.ChartPart = kitchenTarget(t, book, drawingPart, item.Chart.Rel)
		}

		byPosition[at] = item
	}

	return byPosition
}

func checkKitchenChart(
	t *testing.T,
	sheet kitchenSheet,
	geometry kitchenGeometry,
	chart *html.Node,
	title string,
	drawing kitchenDrawing,
	pages []image.Image,
) {
	t.Helper()

	require.Zero(t, drawing.From.ColOff)
	sheet.checkSpan(
		t,
		geometry.Left/geometry.RowWidth,
		0,
		float64(drawing.From.Col),
	)

	scripts := kitchenNodes(
		chart,
		func(n *html.Node) bool { return n.Data == "script" },
	)
	require.Len(t, scripts, 1)

	var options kitchenChartOptions

	require.NoError(
		t,
		json.Unmarshal([]byte(kitchenText(scripts[0])), &options),
	)
	require.NotEmpty(t, options.Series)

	kind := options.kind()
	require.Equal(t, kitchenAttr(chart.Parent, "data-block-id"), kind)

	if slices.Contains(
		[]string{"funnel", "treemap", "heatmap", "gauge", "sankey"},
		kind,
	) {
		require.Empty(t, drawing.ChartPart)
		assert.Equal(t, title, drawing.Picture.Description)
		checkKitchenPicture(t, sheet, geometry, drawing, pages)

		return
	}

	lastColumn := float64(drawing.To.Col)
	if drawing.To.ColOff != 0 {
		// Excelize stores drawing offsets in EMUs, at 9525 EMUs per pixel.
		first := drawing.To.Col + 1
		require.LessOrEqual(t, first, kitchenGrid)

		pixels := math.Round((sheet.widths[first] - sheet.widths[first-1]) * 8)

		lastColumn += float64(drawing.To.ColOff) / (9525 * pixels)
	}

	sheet.checkSpan(
		t,
		geometry.Clip.Width/geometry.RowWidth,
		float64(drawing.From.Col),
		lastColumn,
	)

	canvases := kitchenNodes(chart, kitchenClass("chart-canvas"))
	require.Len(t, canvases, 1)

	if style := kitchenAttr(canvases[0], "style"); style != "" {
		var px int
		_, err := fmt.Sscanf(style, "height: %dpx", &px)
		require.NoError(t, err)
		assert.Equal(t, int(math.Ceil(float64(px)/18)), drawing.To.Row-drawing.From.Row)
	} else {
		for class, rows := range map[string]int{"chart-s": 11, "chart-m": 16, "chart-l": 21} {
			if kitchenClass(class)(canvases[0]) {
				assert.Equal(t, rows, drawing.To.Row-drawing.From.Row)
			}
		}
	}

	require.NotEmpty(t, drawing.ChartPart)
	checkKitchenNativeChart(
		t,
		sheet.book,
		drawing.ChartPart,
		title,
		kind,
		options,
	)
}

func checkKitchenPicture(
	t *testing.T,
	sheet kitchenSheet,
	geometry kitchenGeometry,
	drawing kitchenDrawing,
	pages []image.Image,
) {
	t.Helper()

	cell, err := excelize.CoordinatesToCellName(
		drawing.From.Col+1,
		drawing.From.Row+1,
	)
	require.NoError(t, err)

	pictures, err := sheet.book.GetPictures(sheet.name, cell)
	require.NoError(t, err)
	require.Len(t, pictures, 1)

	picture, err := png.Decode(bytes.NewReader(pictures[0].File))
	require.NoError(t, err)
	require.Less(t, geometry.Page, len(pages))

	page := pages[geometry.Page]
	clip, pageClip := geometry.Clip, geometry.PageClip

	pixel := func(css float64) int { return int(math.Round(css * kitchenScale)) }
	origin := image.Pt(
		pixel(clip.X)-pixel(pageClip.X),
		pixel(clip.Y)-pixel(pageClip.Y),
	)
	bounds := image.Rectangle{
		Min: origin,
		// CDP's requested image size uses integer CSS dimensions before applying DSF.
		Max: origin.Add(
			image.Pt(
				int(clip.Width)*kitchenScale,
				int(clip.Height)*kitchenScale,
			),
		),
	}
	require.True(
		t,
		bounds.In(page.Bounds()),
		"block %v vs page %v",
		bounds,
		page.Bounds(),
	)

	crop := image.NewRGBA(image.Rectangle{Max: bounds.Size()})
	draw.Draw(crop, crop.Bounds(), page, origin, draw.Src)

	diff, difference := pagePixelDifference(picture, crop)
	t.Logf(
		"%s %s: XLSX %v / crop %v, %.3f%%",
		sheet.name,
		cell,
		picture.Bounds(),
		bounds,
		difference*100,
	)

	if difference > 0.01 {
		filename := filepath.Join(t.ArtifactDir(), "chart-diff.png")

		var data bytes.Buffer

		require.NoError(t, png.Encode(&data, diff))
		require.NoError(t, os.WriteFile(filename, data.Bytes(), 0o600))
		t.Errorf(
			"difference %.3f%% (limit 1%%), diff: %s",
			difference*100,
			filename,
		)
	}
}

type kitchenChartOptions struct {
	Palette []string `json:"color"`
	Legend  struct {
		Show  bool            `json:"show"`
		Top   json.RawMessage `json:"top"`
		Right json.RawMessage `json:"right"`
	} `json:"legend"`
	Radar struct {
		Indicator []struct {
			Name string `json:"name"`
		} `json:"indicator"`
	} `json:"radar"`
	XAxis  json.RawMessage      `json:"xAxis"`
	YAxis  json.RawMessage      `json:"yAxis"`
	Series []kitchenChartSeries `json:"series"`
}

type kitchenChartSeries struct {
	Name          string          `json:"name"`
	Type          string          `json:"type"`
	Stack         string          `json:"stack"`
	AreaStyle     json.RawMessage `json:"areaStyle"`
	Radius        json.RawMessage `json:"radius"`
	BubbleSizeMax float64         `json:"bubble_size_max"`
	YAxisIndex    int             `json:"yAxisIndex"`
	ItemStyle     struct {
		Color string `json:"color"`
	} `json:"itemStyle"`
	Data   json.RawMessage `json:"data"`
	Format json.RawMessage `json:"fmt"`
}

func (o kitchenChartOptions) kind() string {
	series := o.Series[0]

	switch {
	case slices.ContainsFunc(o.Series, func(s kitchenChartSeries) bool { return s.YAxisIndex == 1 }):
		return "combo"
	case series.AreaStyle != nil:
		return "area"
	case series.Type == "scatter" && series.BubbleSizeMax > 0:
		return "bubble"
	case series.Type == "pie" && bytes.HasPrefix(series.Radius, []byte("[")):
		return "doughnut"
	default:
		return series.Type
	}
}

type kitchenXMLNode struct {
	XMLName  xml.Name         `xml:""`
	Attrs    []xml.Attr       `xml:",any,attr"`
	Children []kitchenXMLNode `xml:",any"`
	Text     string           `xml:",chardata"`
}

func (n kitchenXMLNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}

	return ""
}

func (n kitchenXMLNode) child(names ...string) kitchenXMLNode {
	for _, name := range names {
		index := slices.IndexFunc(n.Children, func(child kitchenXMLNode) bool {
			return child.XMLName.Local == name
		})
		if index == -1 {
			return kitchenXMLNode{}
		}

		n = n.Children[index]
	}

	return n
}

func (n kitchenXMLNode) children(name string) []kitchenXMLNode {
	var children []kitchenXMLNode

	for _, child := range n.Children {
		if child.XMLName.Local == name {
			children = append(children, child)
		}
	}

	return children
}

var kitchenRangeFormula = regexp.MustCompile(
	`^'([^']+)'!\$?([A-Z]+)\$?([0-9]+)(?::\$?([A-Z]+)\$?([0-9]+))?$`,
)

func kitchenReference(
	t *testing.T,
	book *excelize.File,
	formula string,
) []string {
	t.Helper()

	parts := kitchenRangeFormula.FindStringSubmatch(formula)
	require.Len(t, parts, 6, formula)

	first, err := strconv.Atoi(parts[3])
	require.NoError(t, err)

	last := first

	if parts[5] != "" {
		require.Equal(t, parts[2], parts[4], formula)

		last, err = strconv.Atoi(parts[5])
		require.NoError(t, err)
	}

	var values []string

	for row := first; row <= last; row++ {
		value, cellErr := book.GetCellValue(
			parts[1],
			fmt.Sprintf("%s%d", parts[2], row),
		)
		require.NoError(t, cellErr)

		values = append(values, value)
	}

	return values
}

func checkKitchenNativeChart(
	t *testing.T,
	book *excelize.File,
	part, title, kind string,
	options kitchenChartOptions,
) {
	t.Helper()

	var root kitchenXMLNode

	require.NoError(t, xml.Unmarshal(kitchenPart(t, book, part), &root))

	chart := root.child("chart")
	assert.Equal(
		t,
		title,
		chart.child("title", "tx", "rich", "p", "r", "t").Text,
	)

	legend := chart.child("legend")
	if options.Legend.Show {
		position := "b"
		switch {
		case options.Legend.Right != nil:
			position = "r"
		case options.Legend.Top != nil:
			position = "t"
		}

		assert.Equal(t, position, legend.child("legendPos").attr("val"))
	} else {
		assert.Empty(t, legend.XMLName.Local)
	}

	plot := chart.child("plotArea")
	seriesOrder := make([]int, 0, len(options.Series))

	for _, graph := range plot.Children {
		for _, series := range graph.children("ser") {
			index, err := strconv.Atoi(series.child("order").attr("val"))
			require.NoError(t, err)
			require.Equal(
				t,
				strconv.Itoa(index),
				series.child("idx").attr("val"),
			)
			require.GreaterOrEqual(t, index, 0)
			require.Less(t, index, len(options.Series))

			expected := options.Series[index]

			seriesOrder = append(seriesOrder, index)

			typ := kind

			if kind == "combo" {
				typ = expected.Type
			}

			assert.Equal(t, typ+"Chart", graph.XMLName.Local)

			labels := kitchenReference(
				t,
				book,
				series.child("tx", "strRef", "f").Text,
			)
			assert.Equal(t, []string{expected.Name}, labels)

			if expected.ItemStyle.Color != "" {
				color := strings.ToUpper(
					strings.TrimPrefix(expected.ItemStyle.Color, "#"),
				)
				styling := series.child("spPr")

				switch typ {
				case "line", "radar":
					styling = styling.child("ln")

				case "scatter":
					styling = series.child("marker", "spPr")
				}

				assert.Equal(
					t,
					color,
					styling.child("solidFill", "srgbClr").attr("val"),
				)
			}

			if expected.Stack != "" {
				assert.Equal(t, "stacked", graph.child("grouping").attr("val"))
			} else {
				assert.NotEqual(
					t,
					"stacked",
					graph.child("grouping").attr("val"),
				)
			}

			switch kind {
			case "bar":
				assert.Equal(t, "bar", graph.child("barDir").attr("val"))
			case "combo":
				assert.Equal(
					t,
					"col",
					plot.child("barChart", "barDir").attr("val"),
				)

			case "scatter", "bubble":
				assert.NotEmpty(t, series.child("xVal", "numRef", "f").Text)

				if kind == "bubble" {
					assert.NotEmpty(
						t,
						series.child("bubbleSize", "numRef", "f").Text,
					)
				}

			case "pie", "doughnut":
				checkKitchenSlices(t, series, options.Palette)
			}

			checkKitchenAxisLabels(t, book, series, kind, options)
			checkKitchenAxisFormats(
				t,
				plot,
				graph,
				series,
				expected,
				kind,
				options,
			)
		}
	}

	expectedOrder := make([]int, len(options.Series))
	for i := range expectedOrder {
		expectedOrder[i] = i
	}

	assert.Equal(t, expectedOrder, seriesOrder)
}

func checkKitchenSlices(t *testing.T, series kitchenXMLNode, palette []string) {
	t.Helper()

	points := series.children("dPt")
	require.NotEmpty(t, points)

	for i, point := range points {
		assert.Equal(t, strconv.Itoa(i), point.child("idx").attr("val"))
		assert.Equal(
			t,
			strings.ToUpper(strings.TrimPrefix(palette[i%len(palette)], "#")),
			point.child("spPr", "solidFill", "srgbClr").attr("val"),
		)
	}
}

type kitchenAxis struct {
	Type   string             `json:"type"`
	Data   []string           `json:"data"`
	Format kitchenChartFormat `json:"fmt"`
}

type kitchenChartFormat struct {
	Code string `json:"code"`
}

func checkKitchenAxisLabels(
	t *testing.T,
	book *excelize.File,
	series kitchenXMLNode,
	kind string,
	options kitchenChartOptions,
) {
	t.Helper()

	var categories []string

	switch kind {
	case "radar":
		for _, indicator := range options.Radar.Indicator {
			categories = append(categories, indicator.Name)
		}

	case "pie", "doughnut":
		var points []struct {
			Name string `json:"name"`
		}

		require.NoError(t, json.Unmarshal(options.Series[0].Data, &points))

		for _, point := range points {
			categories = append(categories, point.Name)
		}

	default:
		for _, raw := range []json.RawMessage{options.XAxis, options.YAxis} {
			if bytes.HasPrefix(raw, []byte("{")) {
				var axis kitchenAxis

				require.NoError(t, json.Unmarshal(raw, &axis))

				if axis.Type == "category" {
					categories = axis.Data
				}
			}
		}
	}

	require.NotEmpty(t, categories)

	if kind == "scatter" || kind == "bubble" {
		x := kitchenReference(t, book, series.child("xVal", "numRef", "f").Text)
		expected := make([]string, len(categories))

		for i := range categories {
			expected[i] = strconv.Itoa(i + 1)
		}

		assert.Equal(t, expected, x)

		// The categorical XY exception stores the original category alongside its index.
		xRef := kitchenRangeFormula.FindStringSubmatch(
			series.child("xVal", "numRef", "f").Text,
		)
		dataRows, err := book.GetRows(xRef[1])
		require.NoError(t, err)
		require.Greater(t, len(dataRows), len(categories))

		index := slices.Index(dataRows[0], kind+" — номер X")
		require.GreaterOrEqual(t, index, 0)
		require.Greater(t, len(dataRows[0]), index+1)
		require.Equal(t, kind+" — подпись X", dataRows[0][index+1])

		for i, label := range categories {
			require.Greater(t, len(dataRows[i+1]), index+1)
			assert.Equal(
				t,
				[]string{expected[i], label},
				dataRows[i+1][index:index+2],
			)
		}

		return
	}

	assert.Equal(
		t,
		categories,
		kitchenReference(t, book, series.child("cat", "strRef", "f").Text),
	)
}

func checkKitchenAxisFormats(
	t *testing.T,
	plot, graph, series kitchenXMLNode,
	expected kitchenChartSeries,
	kind string,
	options kitchenChartOptions,
) {
	t.Helper()

	// Pie and doughnut have value labels and no axes.
	if kind == "pie" || kind == "doughnut" {
		var f kitchenChartFormat

		require.NoError(t, json.Unmarshal(expected.Format, &f))
		assert.Equal(
			t,
			f.Code,
			series.child("dLbls", "numFmt").attr("formatCode"),
		)
		require.Empty(t, graph.children("axId"))

		return
	}

	var yFormats []kitchenAxis

	valueAxis := options.YAxis
	if graph.child("barDir").attr("val") == "bar" {
		valueAxis = options.XAxis
	}

	switch {
	case kind == "radar":
		var f kitchenChartFormat

		require.NoError(t, json.Unmarshal(expected.Format, &f))

		yFormats = []kitchenAxis{{Format: f}}

	case bytes.HasPrefix(valueAxis, []byte("[")):
		require.NoError(t, json.Unmarshal(valueAxis, &yFormats))
	default:
		var y kitchenAxis

		require.NoError(t, json.Unmarshal(valueAxis, &y))

		yFormats = []kitchenAxis{y}
	}

	require.Less(t, expected.YAxisIndex, len(yFormats))

	ids := graph.children("axId")
	require.Len(t, ids, 2)

	expectedX := "@"
	if kind == "scatter" || kind == "bubble" {
		expectedX = "#,##0"
	}

	for index, code := range []string{expectedX, yFormats[expected.YAxisIndex].Format.Code} {
		at := slices.IndexFunc(plot.Children, func(axis kitchenXMLNode) bool {
			return axis.child("axId").attr("val") == ids[index].attr("val") &&
				slices.Contains([]string{"valAx", "catAx"}, axis.XMLName.Local)
		})
		require.NotEqual(t, -1, at, "axis %d", index)

		axis := plot.Children[at]
		assert.Equal(
			t,
			code,
			axis.child("numFmt").attr("formatCode"),
		)

		if kind == "combo" && index == 1 {
			position := "l"
			if expected.YAxisIndex == 1 {
				position = "r"
			}

			assert.Equal(t, position, axis.child("axPos").attr("val"))
		}
	}
}
