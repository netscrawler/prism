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

// № 037 @D11.13.4 @D11.14.1 @D11.14.2.
func TestStringFieldJournal(t *testing.T) {
	t.Parallel()

	for _, code := range []string{"duplicate_field", "field_not_found", "table_not_found", "string_failed"} {
		entry := store.RunJournalEntry{Nodes: []models.RunNodeTelemetry{
			{Component: "xf.hash", Code: code, Message: "private-marker"},
			{Component: "xf.sql", Code: code, Message: "private-marker"},
			{Component: "xf.hash", Code: "unknown", Message: "private-marker"},
			{Component: "xf.text.match", Code: code, Message: "private-marker"},
			{
				Component: "xf.text.match",
				Code:      "unknown",
				Message:   "private-marker",
			},
			{
				Component: "xf.text.replace",
				Code:      code,
				Message:   "private-marker",
			},
			{
				Component: "xf.text.replace",
				Code:      "unknown",
				Message:   "private-marker",
			},
		}}
		require.IsType(t, dto.RunViewer{}, projectRun(entry, false, ""))

		full, ok := projectRun(entry, true, "").(dto.RunFull)
		require.True(t, ok)
		require.Equal(t, code, full.Nodes[0].Code)
		require.Equal(t, "Field hashing failed", full.Nodes[0].Message)
		require.Equal(t, runFailedCode, full.Nodes[1].Code)
		require.Equal(t, runFailedCode, full.Nodes[2].Code)
		require.Equal(t, code, full.Nodes[3].Code)
		require.Equal(t, "Text search failed", full.Nodes[3].Message)
		require.Equal(t, runFailedCode, full.Nodes[4].Code)
		require.Equal(t, code, full.Nodes[5].Code)
		require.Equal(t, "Text replacement failed", full.Nodes[5].Message)
		require.Equal(t, runFailedCode, full.Nodes[6].Code)
	}
}
