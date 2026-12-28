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
