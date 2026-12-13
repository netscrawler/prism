package document

import (
	"net/url"
	"regexp"
	"strings"
)

// MarkdownBlock содержит абзац с одним элементом или элементы списка.
type MarkdownBlock struct {
	Kind  string
	Items [][]MarkdownInline
}

// MarkdownInline содержит текст и адрес для ссылки.
type MarkdownInline struct {
	Kind string
	Text string
	URL  string
}

var (
	markdownListMarker = regexp.MustCompile(`^(?:[-+*]|\d+[.)])[ \t]+`)

	// Теги и неподдерживаемые ссылки поглощаются целиком как обычный текст.
	markdownInlineToken = regexp.MustCompile(
		`</?[A-Za-z](?:[^<>"'\r\n]|"[^"\r\n]*"|'[^'\r\n]*')*>` +
			`|!?\[[^\]\r\n]+\]\([^\s()]*(?:\([^\s()]*\)[^\s()]*)*\)` +
			`|\*\*[^*\r\n]+\*\*|\*[^*\r\n]+\*`,
	)
)

// ParseMarkdown разбирает абзацы, одноуровневые списки и ограниченную
// строчную разметку. Строки в дереве экранируются на стороне рендера.
func ParseMarkdown(text string) []MarkdownBlock {
	var blocks []MarkdownBlock

	var paragraph []string

	var listKind string

	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			blocks = appendMarkdownParagraph(blocks, paragraph)
			paragraph = paragraph[:0]
			listKind = ""

			continue
		}

		marker := markdownListMarker.FindString(line)
		if marker == "" {
			paragraph = append(paragraph, line)
			listKind = ""

			continue
		}

		blocks = appendMarkdownParagraph(blocks, paragraph)
		paragraph = paragraph[:0]

		kind := "unordered"
		if marker[0] >= '0' && marker[0] <= '9' {
			kind = "ordered"
		}

		if kind != listKind {
			blocks = append(blocks, MarkdownBlock{Kind: kind})
			listKind = kind
		}

		block := &blocks[len(blocks)-1]

		block.Items = append(
			block.Items,
			parseMarkdownInline(line[len(marker):]),
		)
	}

	return appendMarkdownParagraph(blocks, paragraph)
}

func appendMarkdownParagraph(
	blocks []MarkdownBlock,
	lines []string,
) []MarkdownBlock {
	if len(lines) == 0 {
		return blocks
	}

	return append(blocks, MarkdownBlock{
		Kind: "paragraph",
		Items: [][]MarkdownInline{
			parseMarkdownInline(strings.Join(lines, " ")),
		},
	})
}

func parseMarkdownInline(text string) []MarkdownInline {
	var nodes []MarkdownInline

	end := 0
	for _, match := range markdownInlineToken.FindAllStringIndex(text, -1) {
		start, stop := match[0], match[1]

		node, ok := markdownInlineNode(text[start:stop])
		if !ok {
			continue
		}

		if end < start {
			nodes = append(
				nodes,
				MarkdownInline{Kind: "text", Text: text[end:start]},
			)
		}

		nodes = append(nodes, node)
		end = stop
	}

	if end < len(text) {
		nodes = append(nodes, MarkdownInline{Kind: "text", Text: text[end:]})
	}

	return nodes
}

func markdownInlineNode(token string) (MarkdownInline, bool) {
	switch token[0] {
	case '*':
		if strings.HasPrefix(token, "**") {
			return MarkdownInline{
				Kind: "strong",
				Text: token[2 : len(token)-2],
			}, true
		}

		return MarkdownInline{Kind: "em", Text: token[1 : len(token)-1]}, true

	case '[':
		label, target, _ := strings.Cut(token[1:len(token)-1], "](")

		parsed, err := url.Parse(target)
		if err == nil && parsed.Hostname() != "" &&
			(parsed.Scheme == "http" || parsed.Scheme == "https") {
			return MarkdownInline{Kind: "link", Text: label, URL: target}, true
		}
	}

	return MarkdownInline{}, false
}
