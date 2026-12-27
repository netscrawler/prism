package layout

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateCollectsDuplicateIDsAndUnknownTables(t *testing.T) {
	const properties = `{
		"title":"Отчёт","formats":["html"],
		"layout":{"page":{"orientation":"portrait"},"tabs":[
			{"id":"sales","title":"Первая","rows":[{"blocks":[
				{"id":"report","type":"table","w":12,"table":"orders"}
			]}]},
			{"id":"sales","title":"Вторая","rows":[{"blocks":[
				{"id":"report","type":"metric","w":12,"table":"private_table",
				 "field":"amount","spark":{"table":"history","x":"day","y":"amount"}}
			]}]}
		]}
	}`

	got := Validate([]byte(properties), []string{"orders"})
	require.Equal(t, []string{
		"/layout/tabs/1/id duplicate_id",
		"/layout/tabs/1/rows/0/blocks/0/id duplicate_id",
		"/layout/tabs/1/rows/0/blocks/0/spark/table unknown_table",
		"/layout/tabs/1/rows/0/blocks/0/table unknown_table",
	}, fieldIssueKeys(got))
	require.NotContains(t, fmt.Sprint(got), "private_table")
}

func TestValidateCompilesCELInItsOwnScope(t *testing.T) {
	const properties = `{
		"title":"Отчёт","formats":["html"],
		"layout":{
			"page":{"orientation":"portrait","title":"${not_a_template}",
				"header":"Итого ${sum(}",
				"footer":"Дата ${run.time} ${private_value}"},
			"rows":[
				{"blocks":[{"id":"intro","type":"heading","w":12,"text":"${row.amount}"}]},
				{"blocks":[{"id":"details","type":"text","w":12,"text":"${unknown('private expression')}"}]},
				{"blocks":[{"id":"sales","type":"table","w":12,"table":"Продажи",
					"conditional":[{"when":"price > 100","target":"row","style":"good"}],
					"on_click":{"action":"url","url":"https://example.test/${period_from}"}
				}]}
			]
		}
	}`

	got := Validate([]byte(properties), []string{"Продажи"})
	require.Equal(t, []string{
		"/layout/page/footer cel_compile",
		"/layout/page/header cel_compile",
		"/layout/rows/0/blocks/0/text cel_compile",
		"/layout/rows/1/blocks/0/text cel_compile",
		"/layout/rows/2/blocks/0/conditional/0/when cel_compile",
		"/layout/rows/2/blocks/0/on_click/url cel_compile",
	}, fieldIssueKeys(got))
	require.NotContains(t, fmt.Sprint(got), "private")
}

func TestValidateValidProperties(t *testing.T) {
	const properties = `{
		"title":"Отчёт","formats":["html","csv","text"],
		"layout":{
			"page":{"orientation":"portrait",
				"header":"Итого ${size(tables[\"Продажи\"])}",
				"footer":"Дата ${period_from} — ${run.time}"
			},
			"rows":[{"blocks":[
				{"id":"sales","type":"table","w":6,"table":"Продажи",
				 "columns":[{"field":"known_only_at_runtime"}],
				 "conditional":[{"when":"row.price > 100","target":"row","style":"good"}],
				 "on_click":{"action":"url","url":"https://example.test/${row.id}"}
				},
				{"id":"note","type":"text","w":6,"text":"${report.title}"}
			]}]
		}
	}`

	require.Empty(t, Validate([]byte(properties), []string{"Продажи"}))
}

func TestValidateRejectsDuplicateLayoutProperty(t *testing.T) {
	const properties = `{
		"title":"Отчёт","formats":["html"],
		"layout":{"tabs":[]},
		"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[
			{"id":"note","type":"text","w":12,"text":"Сводка"}
		]}]}
	}`

	require.Equal(
		t,
		[]string{"/layout schema"},
		fieldIssueKeys(Validate([]byte(properties), nil)),
	)
}

// @D05 № 147. Путь указывает на выбранный формат независимо от порядка.
func TestValidateTableFormatIndex(t *testing.T) {
	const properties = `{
		"title":"Отчёт","formats":[%s],
		"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[
			{"id":"sales","type":"table","w":12,"table":"orders"}
		]}]}
	}`

	for index, formats := range []string{`"text","csv"`, `"csv","text"`} {
		got := Validate(
			[]byte(fmt.Sprintf(properties, formats)),
			[]string{"orders"},
		)
		require.Equal(
			t,
			[]string{fmt.Sprintf("/formats/%d format_empty", index)},
			fieldIssueKeys(got),
		)
		require.Contains(t, got[0].Message, "text")
	}
}

func TestValidateFormatsWithoutSupportedBlocks(t *testing.T) {
	const properties = `{
		"title":"Отчёт","formats":["text","csv","html"],
		"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[
			{"id":"trend","type":"chart","w":12,"kind":"pie","table":"orders",
			 "label":"category","value":"amount"}
		]}]}
	}`

	got := Validate([]byte(properties), []string{"orders"})
	require.Equal(
		t,
		[]string{"/formats/0 format_empty", "/formats/1 format_empty"},
		fieldIssueKeys(got),
	)
	require.Contains(t, got[0].Message, "text")
	require.Contains(t, got[1].Message, "csv")
}

func TestValidateOnlyReturnsStructuralErrorsOnInvalidSchema(t *testing.T) {
	const properties = `{
		"title":"Отчёт","formats":["csv"],
		"layout":{"page":{"orientation":"portrait","footer":"${invalid}"},"rows":[{"blocks":[
			{"id":"trend","type":"chart","w":12,"kind":"not_supported","table":"missing"},
			{"id":"trend","type":"text","w":6,"text":"${invalid}", "a~/b":"private"}
		]}]}
	}`

	got := Validate([]byte(properties), nil)
	require.Equal(t, []string{
		"/layout/rows/0/blocks/0/kind schema",
		"/layout/rows/0/blocks/1/a~0~1b schema",
	}, fieldIssueKeys(got))
	require.NotContains(t, fmt.Sprint(got), "not_supported")
	require.NotContains(t, fmt.Sprint(got), "private")
}

func TestValidateReturnsEveryRowWidthError(t *testing.T) {
	const properties = `{
		"title":"Отчёт","formats":["html"],
		"layout":{"page":{"orientation":"portrait"},"rows":[
			{"blocks":[{"id":"a","type":"text","w":7,"text":"A"},{"id":"b","type":"text","w":6,"text":"B"}]},
			{"blocks":[{"id":"c","type":"text","w":8,"text":"C"},{"id":"d","type":"text","w":5,"text":"D"}]}
		]}
	}`

	got := Validate([]byte(properties), nil)
	require.Equal(t, []string{
		"/layout/rows/0/blocks schema",
		"/layout/rows/1/blocks schema",
	}, fieldIssueKeys(got))
}

func fieldIssueKeys(errors []FieldError) []string {
	keys := make([]string, len(errors))
	for i, issue := range errors {
		keys[i] = issue.Path + " " + issue.Code
	}

	return keys
}
