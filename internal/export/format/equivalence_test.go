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

type formatCase struct {
	spec  Spec
	value any
}

func excelNumberCases() []formatCase {
	bases := []Spec{
		{Kind: Number},
		{Kind: Integer},
		{Kind: Money, Currency: "RUB"},
		{Kind: Money, Currency: "USD"},
		{Kind: Money, Currency: "EUR"},
	}
	variants := []struct {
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
		{
			decimals: new(2),
			scale:    new(ScaleThousands),
			prefix:   "<",
			suffix:   " ед.>",
		},
	}
	values := []float64{0, -9876.5, 1500.5, 1_234_567_890.125}

	cases := make([]formatCase, 0, len(bases)*len(variants)*len(values))
	for _, base := range bases {
		for _, options := range variants {
			spec := base

			spec.Decimals = options.decimals
			spec.Scale = options.scale
			spec.Prefix = options.prefix
			spec.Suffix = options.suffix

			for _, value := range values {
				cases = append(cases, formatCase{spec, value})
			}
		}
	}

	return cases
}

func TestExcelEquivalenceNumbers(t *testing.T) {
	file := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, file.Close()) })

	localize := strings.NewReplacer(",", "\u00a0", ".", ",")
	for _, test := range excelNumberCases() {
		code := ExcelNumFmt(test.spec)
		excel := formatExcelCell(t, file, test.value, code)
		number := strings.TrimSuffix(excel, test.spec.Suffix)

		require.Equal(
			t,
			localize.Replace(number)+test.spec.Suffix,
			FormatValue(
				test.value,
				test.spec,
				nil,
			),
			"code %s, value %v",
			code,
			test.value,
		)
	}
}

func excelOtherCases() []formatCase {
	midnight := time.Date(2026, 1, 1, 21, 30, 18, 0, time.UTC)
	duration := 49*time.Hour + time.Minute + 2500*time.Millisecond

	return []formatCase{
		{Spec{Kind: Date}, midnight},
		{Spec{Kind: DateTime}, midnight},
		{Spec{Kind: DateTime, DateStyle: Short}, midnight},
		{Spec{Kind: DateTime, DateStyle: Time}, midnight},
		{Spec{Kind: Duration}, 0 * time.Second},
		{Spec{Kind: Duration}, duration},
		{Spec{Kind: Text}, "готово"},
		{Spec{Kind: Text, Prefix: "<", Suffix: ">"}, "готово"},
		{Spec{Kind: Number, NullText: new("—")}, nil},
	}
}

func TestExcelEquivalenceOtherValues(t *testing.T) {
	file := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, file.Close()) })

	loc, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)

	for _, test := range excelOtherCases() {
		code := ExcelNumFmt(test.spec)
		excelValue := test.value

		switch value := test.value.(type) {
		case time.Time:
			excelValue = value.In(loc)
		case time.Duration:
			excelValue = float64(value) / float64(24*time.Hour)
		case nil:
			// Для null_text Excel получает текст-заполнитель как обычную строку.
			code, excelValue = "@", *test.spec.NullText
		}

		require.Equal(t, formatExcelCell(t, file, excelValue, code),
			FormatValue(test.value, test.spec, loc), "code %s", code)
	}
}

func excelReferenceCases() map[string]formatCase {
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

	return map[string]formatCase{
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
}

// Эталоны сверены в Calc и с документированным пределом в 15 цифр в Excel.
func TestExcelFormatReferences(t *testing.T) {
	raw, err := os.ReadFile("testdata/excel-format-reference.json")
	require.NoError(t, err)

	var expected map[string]string

	require.NoError(t, json.Unmarshal(raw, &expected))

	cases := excelReferenceCases()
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
