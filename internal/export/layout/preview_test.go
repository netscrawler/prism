package layout

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPreviewChart проверяет каркас и выбор поля в незавершённом графике E01.
func TestPreviewChart(t *testing.T) {
	t.Parallel()

	parse := func(block string) (*FieldError, error) {
		raw := []byte(
			`{"title":"Orders","formats":["html"],"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"type":"chart","table":"orders",` + block + `}]}]}}`,
		)
		_, issues, err := ParsePreview(raw, []string{"orders"})

		return issues["/layout/rows/0/blocks/0"], err
	}
	for _, block := range []string{`"w":1`, `"id":"trend","w":0`, `"id":"trend","w":2,"height_px":0`} {
		_, err := parse(block)
		require.Error(t, err, block)
	}

	for settings, path := range map[string]string{
		`"kind":"line","x":"paid","value":"","split_by":""`:     "/split_by",
		`"kind":"line","x":"paid","value":"","split_by":"paid"`: "/value",
		`"kind":"line","x":"paid","series":[{"field":123}]`:     "/series/0/field",
		`"kind":""`: "/kind",
	} {
		issue, err := parse(`"id":"trend","w":2,` + settings)
		require.NoError(t, err)
		require.NotNil(t, issue)
		require.Equal(t, path, issue.Path)
	}
}
