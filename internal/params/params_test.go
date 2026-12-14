package params_test

import (
	"encoding/json"
	"testing"
	"time"

	"support_bot/internal/params"

	"github.com/stretchr/testify/require"
)

func TestValidateErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		decls []params.Decl
		raw   map[string]json.RawMessage
		want  []string
	}{
		{
			name: "unknown",
			raw:  map[string]json.RawMessage{"foo/~": json.RawMessage(`true`)},
			want: []string{"/params/foo~1~0 param_unknown"},
		},
		{
			name:  "missing",
			decls: []params.Decl{{Name: "region", Required: true}},
			want:  []string{"/params/region param_missing"},
		},
		{
			name:  "type",
			decls: []params.Decl{{Name: "limit", Type: params.TypeInteger}},
			raw:   map[string]json.RawMessage{"limit": json.RawMessage(`"1"`)},
			want:  []string{"/params/limit param_type"},
		},
		{
			name: "null is supplied but invalid",
			decls: []params.Decl{{
				Name: "region", Type: params.TypeString, Default: json.RawMessage(`"msk"`),
			}},
			raw:  map[string]json.RawMessage{"region": json.RawMessage(`null`)},
			want: []string{"/params/region param_type"},
		},
		{
			name: "enum",
			decls: []params.Decl{{
				Name: "region", Type: params.TypeString, Enum: []json.RawMessage{json.RawMessage(`"msk"`)},
			}},
			raw:  map[string]json.RawMessage{"region": json.RawMessage(`"nsk"`)},
			want: []string{"/params/region param_enum"},
		},
		{
			name: "integer range retains precision",
			decls: []params.Decl{{
				Name: "limit", Type: params.TypeInteger, Maximum: json.RawMessage(`9223372036854775806`),
			}},
			raw:  map[string]json.RawMessage{"limit": json.RawMessage(`9223372036854775807`)},
			want: []string{"/params/limit param_range"},
		},
		{
			name: "datetime range compares instants",
			decls: []params.Decl{{
				Name: "at", Type: params.TypeDateTime, Minimum: json.RawMessage(`"2025-12-01T10:00:00Z"`),
			}},
			raw:  map[string]json.RawMessage{"at": json.RawMessage(`"2025-12-01T12:00:00+03:00"`)},
			want: []string{"/params/at param_range"},
		},
		{
			name: "pattern",
			decls: []params.Decl{{
				Name: "region", Type: params.TypeString, Pattern: new(`^[a-z]+$`),
			}},
			raw:  map[string]json.RawMessage{"region": json.RawMessage(`"MSK"`)},
			want: []string{"/params/region param_pattern"},
		},
		{
			name: "invalid default is also checked",
			decls: []params.Decl{{
				Name: "region", Type: params.TypeString, Pattern: new(`^[a-z]+$`),
				Default: json.RawMessage(`"MSK"`),
			}},
			want: []string{"/params/region param_pattern"},
		},
		{
			name: "three errors",
			decls: []params.Decl{
				{Name: "region", Type: params.TypeString, Required: true},
				{Name: "limit", Type: params.TypeInteger},
			},
			raw: map[string]json.RawMessage{
				"foo":   json.RawMessage(`"msk"`),
				"limit": json.RawMessage(`"1"`),
			},
			want: []string{
				"/params/foo param_unknown",
				"/params/limit param_type",
				"/params/region param_missing",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			values, fields := params.Validate(tc.decls, tc.raw)
			snapshot, resolveFields := params.Resolve(
				tc.decls,
				tc.raw,
				params.SourceRequest,
			)
			require.Equal(t, fields, resolveFields)
			require.Equal(t, values, snapshot.Values)
			require.Empty(t, values)
			require.Empty(t, snapshot.Sources)

			keys := make([]string, 0, len(fields))

			for _, field := range fields {
				keys = append(keys, field.Path+" "+field.Code)
				require.NotEmpty(t, field.Message)
			}

			require.Equal(t, tc.want, keys)
		})
	}
}

func TestResolve(t *testing.T) {
	t.Parallel()

	decls := []params.Decl{
		{
			Name:    "region",
			Type:    params.TypeString,
			Default: json.RawMessage(`"msk"`),
		},
		{
			Name:    "limit",
			Type:    params.TypeInteger,
			Default: json.RawMessage(`9223372036854775807`),
		},
		{
			Name:    "ratio",
			Type:    params.TypeNumber,
			Default: json.RawMessage(`1.5`),
		},
		{
			Name:     "all",
			Type:     params.TypeBoolean,
			Required: true,
			Default:  json.RawMessage(`false`),
		},
		{
			Name:    "day",
			Type:    params.TypeDate,
			Default: json.RawMessage(`"2025-12-01"`),
		},
		{
			Name:    "at",
			Type:    params.TypeDateTime,
			Default: json.RawMessage(`"2025-12-01T00:00:00Z"`),
		},
		{Name: "omitted", Type: params.TypeString},
	}
	raw := map[string]json.RawMessage{"region": json.RawMessage(`"spb"`)}

	for _, tc := range []struct {
		source params.Source
		region string
	}{
		{params.SourceRequest, "spb"},
		{params.SourceDefault, "msk"},
	} {
		t.Run(string(tc.source), func(t *testing.T) {
			t.Parallel()

			snapshot, fields := params.Resolve(decls, raw, tc.source)
			midnight := time.Date(2025, time.December, 1, 0, 0, 0, 0, time.UTC)

			require.Empty(t, fields)
			require.Equal(t, params.Values{
				"region": tc.region, "limit": int64(9223372036854775807),
				"ratio": 1.5, "all": false, "day": midnight, "at": midnight,
			}, snapshot.Values)
			require.Equal(t, map[string]params.Source{
				"region": tc.source, "limit": params.SourceDefault,
				"ratio": params.SourceDefault, "all": params.SourceDefault,
				"day": params.SourceDefault, "at": params.SourceDefault,
			}, snapshot.Sources)
		})
	}
}

func TestRequiresRequest(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		decl params.Decl
		want bool
	}{
		{"optional", params.Decl{}, false},
		{"required with default", params.Decl{Required: true, Default: json.RawMessage(`false`)}, false},
		{"required without default", params.Decl{Required: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(
				t,
				tc.want,
				params.RequiresRequest([]params.Decl{tc.decl}),
			)
		})
	}
}
