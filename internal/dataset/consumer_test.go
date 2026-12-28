package dataset

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"prism/internal/dsl"
	"prism/internal/params"
)

func TestSelectOutput(t *testing.T) {
	old := dsl.DatasetOutput{Node: "old", Table: "Заказы"}
	current := dsl.DatasetOutput{Node: "current", Table: "Заказы"}
	publications := Publications{Latest: 2, Versions: map[int]dsl.Dataset{
		1: {
			Outputs: []dsl.DatasetOutput{old, {Node: "old", Table: "Архив"}},
			Parameters: []params.Decl{
				{Name: "id", Type: params.TypeInteger, Required: true},
			},
		},
		2: {Outputs: []dsl.DatasetOutput{current}},
	}}
	consumer := Consumer{Table: "Заказы"}
	got, err := publications.Select(consumer, nil)

	if err != nil ||
		!reflect.DeepEqual(got, Selection{Version: 2, Output: current}) {
		t.Fatalf("latest: %+v, %v", got, err)
	}

	consumer.Version = new(1)
	_, err = publications.Select(consumer, nil)

	if err == nil || !strings.Contains(err.Error(), "id") {
		t.Fatalf("pinned parameter: %v", err)
	}

	consumer.Constants = map[string]json.RawMessage{"id": json.RawMessage("0")}
	got, err = publications.Select(consumer, nil)

	if err != nil ||
		!reflect.DeepEqual(got, Selection{Version: 1, Output: old}) {
		t.Fatalf("pinned: %+v, %v", got, err)
	}

	for _, tc := range []struct {
		name         string
		publications Publications
		consumer     Consumer
	}{
		{"unpublished", Publications{}, Consumer{Table: "Заказы"}},
		{"missing pin", publications, Consumer{Table: "Заказы", Version: new(3)}},
		{"empty", publications, Consumer{}},
		{"internal", publications, Consumer{Table: "current"}},
		{"other version", publications, Consumer{Table: "Архив"}},
		{"case", publications, Consumer{Table: "заказы"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.publications.Select(tc.consumer, nil); err == nil {
				t.Fatal("expected selection error")
			}
		})
	}
}

func TestConsumerBindings(t *testing.T) {
	report := []params.Decl{
		{Name: "area", Type: params.TypeString},
		{Name: "amount", Type: params.TypeNumber},
	}
	decls := []params.Decl{
		{Name: "region", Type: params.TypeString, Required: true},
		{
			Name:    "limit",
			Type:    params.TypeInteger,
			Maximum: json.RawMessage("9007199254740992"),
			Default: json.RawMessage("10"),
		},
		{
			Name:     "date",
			Type:     params.TypeDate,
			Required: true,
			Default:  json.RawMessage(`"2026-12-28"`),
		},
		{Name: "note", Type: params.TypeString},
	}

	err := (Consumer{}).validateBindings(decls, report)
	if err == nil || !strings.Contains(err.Error(), "region") {
		t.Fatalf("missing required binding: %v", err)
	}

	for _, tc := range []struct{ name, target, ref, value, want string }{
		{"mixed", "limit", "", "5", ""},
		{"defaults", "", "", "", ""},
		{"unknown constant", "extra", "", "1", "extra"},
		{"unknown reference target", "extra", "area", "", "extra"},
		{"unknown report parameter", "limit", "missing", "", "limit"},
		{"different numeric types", "limit", "amount", "", "limit"},
		{"conflict", "region", "area", `"west"`, "region"},
		{"wrong type", "limit", "", `"5"`, "limit"},
		{"above maximum", "limit", "", "9007199254740993", "limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Consumer{References: map[string]string{"region": "area"}}

			if tc.ref != "" {
				c.References[tc.target] = tc.ref
			}

			if tc.value != "" {
				c.Constants = map[string]json.RawMessage{
					tc.target: json.RawMessage(tc.value),
				}
			}

			got := c.validateBindings(decls, report)
			if tc.want == "" {
				if got != nil {
					t.Fatal(got)
				}

				return
			}

			if got == nil || !strings.Contains(got.Error(), tc.want) {
				t.Fatalf("want error for %q, got %v", tc.want, got)
			}
		})
	}
}

func TestInvalidDefault(t *testing.T) {
	decls := []params.Decl{
		{
			Name:    "limit",
			Type:    params.TypeInteger,
			Maximum: json.RawMessage("5"),
			Default: json.RawMessage("6"),
		},
	}
	err := (Consumer{}).validateBindings(decls, nil)

	if err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("invalid default: %v", err)
	}
}
