package layout

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChartDefinitions(t *testing.T) {
	tests := map[ChartKind]struct {
		fields string
		native bool
	}{
		"line":     {"x stacked horizontal", true},
		"area":     {"x stacked horizontal", true},
		"bar":      {"x stacked horizontal", true},
		"combo":    {"x series", true},
		"scatter":  {"x y split_by", true},
		"bubble":   {"x y size split_by", true},
		"pie":      {"label value", true},
		"doughnut": {"label value", true},
		"funnel":   {"label value", false},
		"treemap":  {"label value parent", false},
		"heatmap":  {"x y value", false},
		"gauge":    {"value min max thresholds", false},
		"radar":    {"label series", true},
		"sankey":   {"source target value", false},
	}

	require.Len(t, chartDefs, len(tests))

	for kind, want := range tests {
		t.Run(string(kind), func(t *testing.T) {
			def, found := ChartDefinition(kind)
			require.True(t, found)
			require.Equal(t, want.native, def.Native)
			require.Equal(
				t,
				strings.Fields(want.fields),
				fieldNames(def.Fields),
			)
		})
	}

	for _, kind := range []ChartKind{"line", "area", "bar"} {
		def, _ := ChartDefinition(kind)
		require.Len(t, def.Alternatives, 2)
		require.Equal(t, []string{"series"}, fieldNames(def.Alternatives[0]))
		require.Equal(
			t,
			[]string{"split_by", "value"},
			fieldNames(def.Alternatives[1]),
		)
	}
}

func fieldNames(fields []Field) []string {
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.Name
	}

	return names
}

func TestBlockFormats(t *testing.T) {
	base := []Format{FormatHTML, FormatPDF, FormatPNG, FormatXLSX}
	extra := map[BlockType]Format{
		BlockTypeTable:   FormatCSV,
		BlockTypeChart:   "",
		BlockTypeMetric:  FormatText,
		BlockTypeText:    FormatText,
		BlockTypeHeading: FormatText,
		BlockTypeDivider: "",
	}

	require.Len(t, blockDefs, len(extra))

	for kind, format := range extra {
		t.Run(string(kind), func(t *testing.T) {
			def, found := BlockDefinition(kind)
			require.True(t, found)

			expected := len(base)
			if format != "" {
				expected++

				require.True(t, def.Formats[format])
			}

			require.Len(t, def.Formats, expected)

			for _, defaultFormat := range base {
				require.True(t, def.Formats[defaultFormat])
			}
		})
	}
}

func TestStylePresetContrast(t *testing.T) {
	colors := make(map[string]string, len(Palette))
	hexValues := make(map[string]bool, len(Palette))

	for _, color := range Palette {
		require.NotContains(t, colors, color.Name)
		require.NotContains(t, hexValues, strings.ToLower(color.Hex))

		colors[color.Name] = color.Hex
		hexValues[strings.ToLower(color.Hex)] = true
	}

	require.GreaterOrEqual(t, len(colors), 10)
	require.NotEmpty(t, StylePresets)

	for name, preset := range StylePresets {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, colors, preset.BG)
			require.Contains(t, colors, preset.FG)

			bg := luminance(t, colors[preset.BG])
			fg := luminance(t, colors[preset.FG])
			contrast := (max(bg, fg) + 0.05) / (min(bg, fg) + 0.05)

			require.GreaterOrEqual(t, contrast, 4.5)
		})
	}
}

func luminance(t *testing.T, hex string) float64 {
	t.Helper()

	require.Regexp(t, `^#[0-9A-Fa-f]{6}$`, hex)

	rgb, err := strconv.ParseUint(hex[1:], 16, 24)
	require.NoError(t, err)

	return 0.2126*linearChannel(rgb>>16) +
		0.7152*linearChannel(rgb>>8) +
		0.0722*linearChannel(rgb)
}

func linearChannel(bits uint64) float64 {
	normalized := float64(bits&0xff) / 255
	if normalized <= 0.04045 {
		return normalized / 12.92
	}

	return math.Pow((normalized+0.055)/1.055, 2.4)
}
