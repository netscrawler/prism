package duck_test

import (
	"context"
	"fmt"
	"testing"

	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// @D11.15.3 № 037.
func TestBase64(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	_, err = s.Materialize(ctx, "src", `SELECT * FROM (VALUES
 ('я'),('я🌐'),('  '),(''),(NULL),('~~~???'),('é'),(chr(0))) t("b""y")`)
	require.NoError(t, err)

	rule := duck.StringRule{Operation: "xf.text.base64", Column: `b"y`}
	encoded, err := s.TransformString(ctx, "encoded", "src", rule)
	require.NoError(t, err)
	require.Equal(t, `b"y_encode`, encoded.Columns[1].Name)
	require.Equal(t, [][]any{
		{"я", "0Y8="},
		{"я🌐", "0Y/wn4yQ"},
		{"  ", "ICA="},
		{"", ""},
		{nil, nil},
		{"~~~???", "fn5+Pz8/"},
		{"é", "ZcyB"},
		{"\x00", "AA=="},
	}, encoded.Rows)

	rule.Column = rule.AddedColumn()
	rule.Mode = "decode"
	require.Equal(t, `b"y_encode_decode`, rule.AddedColumn())

	rule.OutputColumn = "original"

	decoded, err := s.TransformString(ctx, "decoded", "encoded", rule)
	require.NoError(t, err)
	require.Equal(t, "original", decoded.Columns[2].Name)
	require.Len(t, decoded.Rows, len(encoded.Rows))

	for i, row := range decoded.Rows {
		require.Equal(t, encoded.Rows[i], row[:2])
		require.Equal(t, row[0], row[2])
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	_, err = s.TransformString(cancelled, "cancelled", "encoded", rule)
	require.ErrorIs(t, err, context.Canceled)
}

// @D11.15.3 № 037.
func TestBase64Invalid(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := duck.NewSession(ctx, t.TempDir(), duck.Config{})
	require.NoError(t, err)

	defer func() { require.NoError(t, s.Close()) }()

	rule := duck.StringRule{
		Operation: "xf.text.base64",
		Column:    "v",
		Mode:      "decode",
	}
	for i, bad := range []string{
		"0Y8", "AA-A", "AA_A", "a===", "Zg===", "Zg=A", "Zh==", "Zm9=",
		"AA A", "Zg==\r", "\nZg==", "Zm\r\n9v", "SECRET!!", "/w==", "wIA=",
	} {
		src := fmt.Sprintf("src%d", i)

		_, err = s.Materialize(
			ctx,
			src,
			"SELECT 'YQ==' v UNION ALL SELECT '"+bad+"'",
		)
		require.NoError(t, err)

		want := duck.ErrInvalidBase64
		if bad == "/w==" || bad == "wIA=" {
			want = duck.ErrInvalidUTF8
		}

		out, runErr := s.TransformString(ctx, "result", src, rule)
		require.ErrorIs(t, runErr, want, "%q", bad)
		require.NotContains(t, runErr.Error(), bad)
		require.Nil(t, out)
	}

	_, err = s.Materialize(ctx, "wrong", "SELECT 1 v, '{}'::JSON j WHERE false")
	require.NoError(t, err)

	for _, mode := range []string{"encode", "decode"} {
		rule.Mode = mode
		for _, column := range []string{"v", "j"} {
			rule.Column = column

			out, runErr := s.TransformString(ctx, "result", "wrong", rule)
			require.Error(t, runErr)
			require.Nil(t, out)
		}
	}

	_, err = s.Materialize(ctx, "empty", "SELECT '' j WHERE false")
	require.NoError(t, err)

	out, err := s.TransformString(ctx, "result", "empty", rule)
	require.NoError(t, err)
	require.Empty(t, out.Rows)
	require.Equal(t, "j_decode", out.Columns[1].Name)

	types, err := s.Materialize(
		ctx,
		"types",
		"SELECT typeof(first(j_decode)) FROM result",
	)
	require.NoError(t, err)
	require.Equal(t, "VARCHAR", types.Rows[0][0])
}
