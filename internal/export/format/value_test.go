package format

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestNullTextJSONRoundTrip(t *testing.T) {
	for _, input := range []string{`{}`, `{"null_text":""}`} {
		var spec Spec

		require.NoError(t, json.Unmarshal([]byte(input), &spec))

		output, err := json.Marshal(spec)
		require.NoError(t, err)
		require.JSONEq(t, input, string(output))
		require.Empty(t, FormatValue(nil, spec, nil))
	}
}

func TestFormatValue(t *testing.T) {
	for name, tt := range map[string]struct {
		got  any
		spec Spec
		want string
	}{
		"null":            {nil, Spec{NullText: new("—"), Prefix: "x"}, "—"},
		"empty text":      {"", Spec{NullText: new("—")}, ""},
		"boolean":         {false, Spec{}, "false"},
		"integer by type": {1234567, Spec{}, "1\u00a0234\u00a0567"},
		"number by type":  {1234.5, Spec{}, "1\u00a0234,50"},
		"percent":         {0.125, Spec{Kind: Percent, Decimals: new(1)}, "12,5 %"},
		"money":           {1500.5, Spec{Kind: Money, Currency: "RUB"}, "1\u00a0500,50 ₽"},
		"scale": {
			2500000,
			Spec{Kind: Number, Scale: new(ScaleMillions), Decimals: new(1), Suffix: " млн"},
			"2,5 млн",
		},
		"scaled percent": {
			1250,
			Spec{Kind: Percent, Scale: new(ScaleThousands), Decimals: new(1)},
			"125,0 %",
		},
		"round tie":     {-1.005, Spec{Kind: Number}, "-1,01"},
		"large integer": {uint64(math.MaxUint64), Spec{}, "18\u00a0446\u00a0744\u00a0073\u00a0709\u00a0500\u00a0000"},
		"Excel precision": {
			1234567.890123456, Spec{Kind: Number, Decimals: new(9)}, "1\u00a0234\u00a0567,890123450",
		},
		"large integer as text": {uint64(math.MaxUint64), Spec{Kind: Text}, "18446744073709551615"},
		"special affixes": {
			1,
			Spec{Kind: Number, Decimals: new(0), Prefix: `[a];"\\`, Suffix: " %"},
			`[a];"\\1 %`,
		},
		"text affixes": {"x", Spec{Kind: Text, Prefix: "<", Suffix: ">"}, "<x>"},
		"elapsed hours": {
			25*time.Hour + 2*time.Minute + 3*time.Second, Spec{}, "25:02:03",
		},
		"round elapsed across minute": {
			59*time.Second + 500*time.Millisecond, Spec{}, "0:01:00",
		},
		"negative elapsed":        {-25 * time.Hour, Spec{}, "-25:00:00"},
		"maximum elapsed":         {time.Duration(math.MaxInt64), Spec{}, "2562047:47:17"},
		"minimum elapsed":         {time.Duration(math.MinInt64), Spec{}, "-2562047:47:17"},
		"invalid numerical value": {math.Inf(1), Spec{Kind: Number}, "+Inf"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tt.want, FormatValue(tt.got, tt.spec, nil))
		})
	}
}

func TestFormatCalendarValue(t *testing.T) {
	utc := time.Date(2026, 1, 1, 21, 30, 0, 0, time.UTC)
	for name, tt := range map[string]struct {
		value any
		spec  Spec
		loc   *time.Location
		want  string
	}{
		"UTC": {utc, Spec{}, nil, "02.01.2026 00:30"},
		"Pacific timezone": {
			utc, Spec{Kind: DateTime}, time.FixedZone("PST", -8*60*60), "01.01.2026 13:30",
		},
		"historical Moscow": {
			"2012-01-01T21:30:00Z", Spec{Kind: DateTime}, nil, "02.01.2012 01:30",
		},
		"RFC3339": {
			"2026-01-01T21:30:00.123+01:00", Spec{Kind: DateTime}, nil, "01.01.2026 23:30",
		},
		"local ISO datetime": {
			"2026-01-01T21:30:00", Spec{Kind: DateTime}, nil, "01.01.2026 21:30",
		},
		"local space datetime": {
			"2026-01-01 21:30:00.123", Spec{Kind: DateTime}, nil, "01.01.2026 21:30",
		},
		"local ISO date": {"2026-01-02", Spec{Kind: Date}, nil, "02.01.2026"},
		"date column":    {utc, Spec{}.WithDefault(table.Date), nil, "02.01.2026"},
		"long":           {utc, Spec{Kind: Date, DateStyle: Long}, nil, "2 января 2026"},
		"month":          {utc, Spec{Kind: Date, DateStyle: Month}, nil, "Январь 2026"},
		"time": {
			utc, Spec{Kind: DateTime, DateStyle: Time, Prefix: "[", Suffix: "]"}, nil, "[00:30]",
		},
		"datetime style": {utc, Spec{Kind: Date, DateStyle: DateTime}, nil, "02.01.2026 00:30"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tt.want, FormatValue(tt.value, tt.spec, tt.loc))
		})
	}
}

func TestSpecWithDefault(t *testing.T) {
	for _, tt := range []struct {
		column table.Type
		kind   string
	}{
		{table.Integer, Integer},
		{table.Number, Number},
		{table.Date, Date},
		{table.DateTime, DateTime},
		{table.Duration, Duration},
		{table.Boolean, Text},
		{table.String, Text},
	} {
		require.Equal(
			t,
			Spec{Kind: tt.kind, Prefix: "%"},
			Spec{Prefix: "%"}.WithDefault(tt.column),
		)
	}

	require.Equal(
		t,
		Spec{Kind: Percent},
		Spec{Kind: Percent}.WithDefault(table.Number),
	)
}
