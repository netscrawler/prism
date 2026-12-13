package format

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestExcelEquivalenceNumbers(t *testing.T) {
	file := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, file.Close()) })

	localize := strings.NewReplacer(",", "\u00a0", ".", ",")
	for _, base := range []Spec{
		{Kind: Number},
		{Kind: Integer},
		{Kind: Money, Currency: "RUB"},
		{Kind: Money, Currency: "USD"},
		{Kind: Money, Currency: "EUR"},
	} {
		for _, options := range []struct {
			decimals *int
			scale    *float64
			prefix   string
			suffix   string
		}{
			{},
			{decimals: new(0)},
			{decimals: new(3)},
			{scale: new(1.0)},
			{scale: new(ScaleThousands)},
			{scale: new(ScaleMillions)},
			{decimals: new(2), scale: new(ScaleThousands), prefix: "<", suffix: " ед.>"},
		} {
			spec := base

			spec.Decimals = options.decimals
			spec.Scale = options.scale
			spec.Prefix = options.prefix
			spec.Suffix = options.suffix

			code := ExcelNumFmt(spec)

			for _, value := range []float64{0, -9876.5, 1500.5, 1_234_567_890.125} {
				excel := formatExcelCell(t, file, value, code)
				number := strings.TrimSuffix(excel, options.suffix)

				require.Equal(
					t,
					localize.Replace(number)+options.suffix,
					FormatValue(
						value,
						spec,
						nil,
					),
					"code %s, value %v",
					code,
					value,
				)
			}
		}
	}
}

func TestExcelEquivalenceOtherValues(t *testing.T) {
	file := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, file.Close()) })

	loc, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)

	midnight := time.Date(2026, 1, 1, 21, 30, 18, 0, time.UTC)
	duration := 49*time.Hour + time.Minute + 2500*time.Millisecond

	for _, test := range []struct {
		spec       Spec
		value      any
		excelValue any
	}{
		{Spec{Kind: Date}, midnight, midnight.In(loc)},
		{Spec{Kind: DateTime}, midnight, midnight.In(loc)},
		{Spec{Kind: DateTime, DateStyle: Short}, midnight, midnight.In(loc)},
		{Spec{Kind: DateTime, DateStyle: Time}, midnight, midnight.In(loc)},
		{Spec{Kind: Duration}, 0 * time.Second, 0.0},
		{Spec{Kind: Duration}, duration, float64(duration) / float64(24*time.Hour)},
		{Spec{Kind: Text}, "готово", "готово"},
		{Spec{Kind: Text, Prefix: "<", Suffix: ">"}, "готово", "готово"},
	} {
		code := ExcelNumFmt(test.spec)
		require.Equal(t, formatExcelCell(t, file, test.excelValue, code),
			FormatValue(test.value, test.spec, loc), "code %s", code)
	}

	// Для null_text Excel получает текст-заполнитель как обычную строку.
	empty := FormatValue(nil, Spec{Kind: Number, NullText: new("—")}, nil)
	require.Equal(t, formatExcelCell(t, file, "—", "@"), empty)
}

// Эталоны сверены в Calc и с документированным пределом в 15 цифр в Excel.
func TestExcelFormatReferences(t *testing.T) {
	raw, err := os.ReadFile("testdata/excel-format-reference.json")
	require.NoError(t, err)

	var expected map[string]string

	require.NoError(t, json.Unmarshal(raw, &expected))

	date := time.Date(2026, 1, 2, 0, 30, 0, 0, time.UTC)
	lastSecond := time.Date(
		2026,
		1,
		1,
		20,
		59,
		59,
		600*int(time.Millisecond),
		time.UTC,
	)
	cases := map[string]struct {
		spec  Spec
		value any
	}{
		"percent": {Spec{Kind: Percent, Decimals: new(1)}, 0.125},
		"percent_negative": {
			Spec{Kind: Percent, Scale: new(ScalePercent), Prefix: "Доля: "},
			-0.125,
		},
		"percent_scaled": {
			Spec{
				Kind:     Percent,
				Scale:    new(ScaleThousands),
				Decimals: new(1),
				Suffix:   " роста",
			},
			125.0,
		},
		"long_date": {Spec{Kind: Date, DateStyle: Long}, date},
		"month":     {Spec{Kind: Date, DateStyle: Month}, date},
		"quoted_literals": {
			Spec{Kind: Text, Prefix: "x;#.,%[", Suffix: "]"},
			"text",
		},
		"numeric_precision": {
			Spec{Kind: Number, Decimals: new(9)},
			1234567.890123456,
		},
		"last_second": {Spec{Kind: DateTime}, lastSecond},
	}
	require.Len(t, expected, len(cases))

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			want, ok := expected[name]
			require.True(t, ok)
			require.Equal(t, want, FormatValue(test.value, test.spec, nil))
		})
	}
}

func formatExcelCell(
	t *testing.T,
	file *excelize.File,
	value any,
	code string,
) string {
	t.Helper()

	const cell = "A1"

	sheet := file.GetSheetName(0)
	style, err := file.NewStyle(&excelize.Style{CustomNumFmt: &code})
	require.NoError(t, err)
	require.NoError(t, file.SetCellValue(sheet, cell, value))
	require.NoError(t, file.SetCellStyle(sheet, cell, cell, style))

	result, err := file.GetCellValue(sheet, cell)
	require.NoError(t, err)

	return result
}
