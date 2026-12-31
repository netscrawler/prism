package handlers

import (
	"net/http/httptest"
	"testing"

	"prism/internal/export/layout"
	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/require"
)

func TestPublicViewMobileReading(t *testing.T) {
	w := httptest.NewRecorder()
	require.NoError(t, writePublicView(w, []layout.Format{layout.FormatPDF}))

	body := w.Body.String()
	require.Contains(t, body, `src="?content=html#prism-phone"`)
	require.Contains(
		t,
		body,
		`sandbox="allow-scripts" referrerpolicy="no-referrer"`,
	)
	require.Contains(t, body, `Вписать лист`)
	require.Contains(t, body, `href="?download=pdf"`)
	require.NotContains(t, body, "?download=csv")
	require.NotContains(t, body, "<script")
	require.Contains(
		t,
		w.Header().Get(httplib.ContentSecurityPolicy),
		"default-src 'none'; frame-src 'self'",
	)
}
