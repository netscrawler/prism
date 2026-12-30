package handlers

import (
	"testing"

	"prism/internal/api/http/dto"
	"prism/internal/models"
	"prism/internal/store"

	"github.com/stretchr/testify/require"
)

// № 037 @D11.11.
func TestCrossJoinLimitJournal(t *testing.T) {
	t.Parallel()

	const (
		component = "xf.join.cross"
		code      = "cross_join_limit"
		message   = "Число пар (101 × 1000) превышает 100 000 строк. Сократите входные таблицы."
	)

	entry := store.RunJournalEntry{Nodes: []models.RunNodeTelemetry{
		{Component: component, Code: code, Message: message},
		{Component: component, Code: code, Message: message + "\nsecret"},
		{
			Component: component,
			Code:      code,
			Message:   "Число пар (secret × 1000) превышает 100 000 строк. Сократите входные таблицы.",
		},
		{Component: "xf.sql", Code: code, Message: message},
		{Component: component, Code: "unknown", Message: message},
	}}

	require.IsType(t, dto.RunViewer{}, projectRun(entry, false, ""))

	full, ok := projectRun(entry, true, "").(dto.RunFull)
	require.True(t, ok)
	require.Len(t, full.Nodes, len(entry.Nodes))
	require.Equal(t, entry.Nodes[0], full.Nodes[0])

	for _, node := range full.Nodes[1:] {
		require.Equal(t, runFailedCode, node.Code)
		require.Equal(t, "Report execution failed", node.Message)
	}
}

// № 037 @D11.13.4 @D11.14.1 @D11.14.2 @D11.14.3.
func TestStringFieldJournal(t *testing.T) {
	t.Parallel()

	for component, message := range map[string]string{
		"xf.text.padding":    "Text padding failed",
		"xf.text.reverse":    "Text reversal failed",
		"xf.dt.parse":        "Date and time parsing failed",
		"xf.dt.format":       "Date and time formatting failed",
		"xf.dt.add":          "Date shift failed",
		"xf.dt.trunc":        "Date truncation failed",
		"xf.dt.now":          "Calculation timestamp failed",
		"xf.num.round":       "Numeric rounding failed",
		"xf.num.log":         "Numeric logarithm failed",
		"xf.num.power":       "Numeric power failed",
		"xf.num.bucketize":   "Numeric bucketization failed",
		"xf.num.sqrt":        "Numeric square root failed",
		"xf.num.abs":         "Numeric absolute value failed",
		"xf.num.mod":         "Numeric remainder failed",
		"xf.dt.epoch":        "Unix time conversion failed",
		"xf.dt.bin":          "Time binning failed",
		"xf.dt.tz":           "Time zone conversion failed",
		"xf.dt.diff":         "Date difference failed",
		"xf.dt.extract":      "Date part extraction failed",
		"xf.text.slug":       "Slug conversion failed",
		"xf.text.strip_html": "HTML tag removal failed",
		"xf.text.tocolumns":  "Text to columns failed",
		"xf.text.repeat":     "Text repetition failed",
		"xf.text.base64":     "Base64 conversion failed",
		"xf.text.similarity": "Text similarity failed",
		"xf.url.parse":       "URL parsing failed",
		"xf.hash":            "Field hashing failed",
		"xf.text.match":      "Text search failed",
		"xf.text.replace":    "Text replacement failed",
		"xf.regex":           "Regex replacement failed",
		"xf.regex.extract":   "Regex extraction failed",
		"xf.regex.match":     "Regex search failed",
	} {
		codes := []string{
			"duplicate_field",
			"field_not_found",
			"table_not_found",
			"string_failed",
		}
		if component == "xf.dt.now" {
			codes = []string{
				"duplicate_field",
				"table_not_found",
				"expression_failed",
			}
		}

		if component == "xf.text.base64" {
			codes = append(codes, "invalid_base64", "invalid_utf8")
		}

		if component == "xf.num.mod" {
			codes = append(codes, "precision_loss", "zero_divisor")
		}

		for _, code := range codes {
			entry := store.RunJournalEntry{Nodes: []models.RunNodeTelemetry{
				{Component: component, Code: code, Message: "private-marker"},
				{Component: "xf.sql", Code: code, Message: "private-marker"},
				{
					Component: component,
					Code:      "unknown",
					Message:   "private-marker",
				},
			}}
			require.IsType(t, dto.RunViewer{}, projectRun(entry, false, ""))

			full, ok := projectRun(entry, true, "").(dto.RunFull)
			require.True(t, ok)
			require.Len(t, full.Nodes, 3)
			require.Equal(t, code, full.Nodes[0].Code, component)
			require.Equal(t, message, full.Nodes[0].Message)

			for _, node := range full.Nodes[1:] {
				require.Equal(t, runFailedCode, node.Code)
				require.Equal(t, "Report execution failed", node.Message)
			}
		}
	}
}
