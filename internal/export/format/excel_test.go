package format

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExcelNumFmt(t *testing.T) {
	for name, tt := range map[string]struct {
		spec Spec
		want string
	}{
		"number":   {Spec{Kind: Number}, "#,##0.00"},
		"integer":  {Spec{Kind: Integer}, "#,##0"},
		"percent":  {Spec{Kind: Percent}, `#,##0" "%`},
		"rubles":   {Spec{Kind: Money, Currency: "RUB"}, `#,##0.00" ₽"`},
		"dollars":  {Spec{Kind: Money, Currency: "USD"}, `#,##0.00" $"`},
		"euros":    {Spec{Kind: Money, Currency: "EUR"}, `#,##0.00" €"`},
		"date":     {Spec{Kind: Date}, "[$-419]dd.mm.yyyy"},
		"short":    {Spec{Kind: DateTime, DateStyle: Short}, "[$-419]dd.mm.yyyy"},
		"long":     {Spec{Kind: Date, DateStyle: Long}, "[$-419]d mmmm yyyy"},
		"month":    {Spec{Kind: Date, DateStyle: Month}, "[$-419]mmmm yyyy"},
		"time":     {Spec{Kind: DateTime, DateStyle: Time}, "[$-419]hh:mm"},
		"datetime": {Spec{Kind: DateTime}, "[$-419]dd.mm.yyyy hh:mm"},
		"duration": {Spec{Kind: Duration}, "[h]:mm:ss"},
		"text":     {Spec{Kind: Text}, "@"},
		"affixes": {
			Spec{Kind: Text, Prefix: `("a"; `, Suffix: ")"},
			`"("\""a"\""; "@")"`,
		},
		"scaled thousands": {
			Spec{Kind: Number, Scale: new(ScaleThousands), Decimals: new(0)},
			"#,##0,",
		},
		"scaled millions": {
			Spec{
				Kind: Number, Scale: new(ScaleMillions), Decimals: new(1),
				Suffix: " млн",
			},
			`#,##0.0,," млн"`,
		},
		"percent scale": {
			Spec{Kind: Percent, Scale: new(ScalePercent), Decimals: new(1)},
			`#,##0.0" "%`,
		},
		"scaled percent": {
			Spec{Kind: Percent, Scale: new(ScaleThousands), Decimals: new(1)},
			`#,##0.0," "%`,
		},
		"invalid scale": {Spec{Kind: Number, Scale: new(0.5)}, ""},
		"invalid style": {Spec{Kind: Date, DateStyle: "iso"}, ""},
		"huge decimals": {Spec{Kind: Number, Decimals: new(1 << 30)}, ""},
		"long affix": {
			Spec{Kind: Text, Prefix: strings.Repeat("ё", MaxCodeLength)},
			"",
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tt.want, ExcelNumFmt(tt.spec))
		})
	}
}
