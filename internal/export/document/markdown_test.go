package document

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseMarkdown(t *testing.T) {
	input := "Начало **жирный** и *курсив*\r\n" +
		"продолжение\r\n\r\n" +
		"- первый\r\n+ второй\r\n* третий\r\n" +
		"1. [справка](https://example.test/a_(b))\r\n" +
		"2. [архив](http://example.test)\r\n"

	require.Equal(t, []MarkdownBlock{
		{Kind: "paragraph", Items: [][]MarkdownInline{{
			{Kind: "text", Text: "Начало "},
			{Kind: "strong", Text: "жирный"},
			{Kind: "text", Text: " и "},
			{Kind: "em", Text: "курсив"},
			{Kind: "text", Text: " продолжение"},
		}}},
		{Kind: "unordered", Items: [][]MarkdownInline{
			{{Kind: "text", Text: "первый"}},
			{{Kind: "text", Text: "второй"}},
			{{Kind: "text", Text: "третий"}},
		}},
		{Kind: "ordered", Items: [][]MarkdownInline{
			{{
				Kind: "link",
				Text: "справка",
				URL:  "https://example.test/a_(b)",
			}},
			{{Kind: "link", Text: "архив", URL: "http://example.test"}},
		}},
	}, ParseMarkdown(input))
}

func TestParseMarkdownLiteralMarkup(t *testing.T) {
	for _, input := range []string{
		`<b title="**текст**">x</b>`,
		`[**текст**](javascript:example(1))`,
		`[почта](mailto:hello@example.test)`,
		`[относительный адрес](//example.test)`,
		`[без хоста](https:///path)`,
		`![картинка](https://example.test/image)`,
	} {
		require.Equal(t, []MarkdownBlock{
			{Kind: "paragraph", Items: [][]MarkdownInline{{
				{Kind: "text", Text: input},
			}}},
		}, ParseMarkdown(input))
	}

	require.Empty(t, ParseMarkdown(" \n\t"))
}
