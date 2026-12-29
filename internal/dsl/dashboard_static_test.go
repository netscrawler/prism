package dsl_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"testing"

	"prism/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestDashboardStatic(t *testing.T) {
	t.Parallel()

	var b bytes.Buffer

	picture := func(width int) string {
		b.Reset()
		require.NoError(
			t,
			png.Encode(&b, image.NewGray(image.Rect(0, 0, width, 1))),
		)

		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(
			b.Bytes(),
		)
	}
	valid := picture(2048)

	const (
		imageStart = `"static":{"kind":"image","label":"PNG","content":"`
		linkStart  = `"static":{"kind":"link","label":"Справка","content":"`
		divider    = `"static":{"kind":"divider"}`
	)

	for _, tc := range []struct{ fields, path string }{
		{divider, ""},
		{`"static":{"kind":"text","content":"<script>\\nПример"}`, ""},
		{`"static":{"kind":"markdown","content":"**Важно**"}`, ""},
		{imageStart + valid + `"}`, ""},
		{linkStart + `https://example.org/a?b=1#c"}`, ""},
		{linkStart + `http://example.org"}`, ""},
		{`"static":{"kind":"divider","content":""}`, "/static/content"},
		{`"static":{"kind":"markdown","label":"Title","content":"Hi"}`, "/static/label"},
		{`"static":{"kind":"text"}`, "/static/content"},
		{`"static":{"kind":"link","label":" ","content":"https://example.org"}`, "/static/label"},
		{`"static":{"kind":"image","content":"` + valid + `"}`, "/static/label"},
		{divider + `,"visualization":{"kind":"table"}`, "/static"},
		{divider + `,"source":{"scope":"local","node":"sales","table":"sales"}`, "/static"},
		{imageStart + `data:image/svg+xml;base64,QQ=="}`, "/static/content"},
		{imageStart + valid[:len(valid)-4] + `"}`, "/static/content"},
		{imageStart + picture(2049) + `"}`, "/static/content"},
		{linkStart + `javascript:alert(1)"}`, "/static/content"},
		{linkStart + `https://abc@example.org/"}`, "/static/content"},
		{linkStart + `//example.org/"}`, "/static/content"},
		{linkStart + `https://:80"}`, "/static/content"},
		{linkStart + `http:///example.org"}`, "/static/content"},
	} {
		raw := `{"schema_version":2,"panels":[{"id":"a",` + tc.fields + `}],"items":[{"panel":"a"}]}`
		d, r := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
		p, l := dsl.ValidateLibraryPanel([]byte("{" + tc.fields + "}"))

		if tc.path == "" {
			require.True(t, r.Valid, r.Fields)
			require.True(t, l.Valid, l.Fields)
			require.NotNil(t, p.Static)
			require.Equal(t, p.Static, d.Panels[0].Static)

			continue
		}

		require.NotEmpty(t, r.Fields, tc.fields)
		require.NotEmpty(t, l.Fields, tc.fields)
		require.Equal(t, "/panels/0"+tc.path, r.Fields[0].Path, tc.fields)
		require.Equal(t, tc.path, l.Fields[0].Path, tc.fields)
	}

	b.Reset()

	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	require.NoError(
		t,
		encoder.Encode(&b, image.NewGray(image.Rect(0, 0, 1024, 1024))),
	)
	require.Greater(t, b.Len(), 1<<20)

	oversized := "data:image/png;base64," + base64.StdEncoding.EncodeToString(
		b.Bytes(),
	)
	_, r := dsl.ValidateLibraryPanel(
		[]byte(`{` + imageStart + oversized + `"}}`),
	)
	require.NotEmpty(t, r.Fields)
	require.Equal(t, "/static/content", r.Fields[0].Path)
}
