package exploration

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestReadFile(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	workbook := excelize.NewFile()

	defer workbook.Close()

	require.NoError(
		t,
		workbook.SetSheetRow("Sheet1", "A1", &[]string{"code", "name"}),
	)
	require.NoError(
		t,
		workbook.SetSheetRow("Sheet1", "A2", &[]string{"001", "Иван"}),
	)

	buf, err := workbook.WriteToBuffer()
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "example.parquet")
	data := &table.Table{
		Columns: []table.Column{
			{Name: "code", Type: table.String},
			{Name: "name", Type: table.String},
		},
		Rows: [][]any{{"001", "Иван"}},
	}
	require.NoError(t, duck.WriteParquet(ctx, path, data))

	parquet, err := os.ReadFile(path)
	require.NoError(t, err)

	limits := auth.EffectiveLimits{
		Rows:        1,
		TempBytes:   1 << 20,
		MemoryBytes: 64 << 20,
	}
	for format, body := range map[string][]byte{
		"csv":     []byte("\ufeffcode,name\r\n001,Иван\r\n"),
		"tsv":     []byte("code\tname\r\n001\tИван\r\n"),
		"xlsx":    buf.Bytes(),
		"json":    []byte(`[{"code":"001","name":"Иван"}]`),
		"parquet": parquet,
	} {
		limits.FileBytes = int64(len(body))

		got, readErr := readFile(
			ctx,
			dir,
			format,
			bytes.NewReader(body),
			limits,
		)
		require.NoError(t, readErr, format)
		require.Equal(t, data, got, format)

		limits.FileBytes--

		_, readErr = readFile(ctx, dir, format, bytes.NewReader(body), limits)
		require.ErrorIs(t, readErr, ErrFileTooLarge, format)
	}

	limits.FileBytes = 1024
	for _, tt := range []struct {
		format, body string
		want         error
	}{
		{"json", `[1]`, ErrInvalidSQL},
		{"json", `[{"x":1}]{}`, ErrInvalidSQL},
		{"csv", "a,A\n1,2", ErrInvalidSQL},
		{"csv", "a,b\n1", ErrInvalidSQL},
		{"xlsx", "bad", ErrInvalidSQL},
		{"parquet", "invalid", ErrInvalidSQL},
		{"tsv", "a\n1\n2", ErrLimit},
		{"json", `[{"a":1},{"a":2}]`, ErrLimit},
	} {
		_, err = readFile(
			ctx,
			dir,
			tt.format,
			bytes.NewBufferString(tt.body),
			limits,
		)
		require.ErrorIs(t, err, tt.want, tt.format)
	}

	pasted, err := readFile(
		ctx,
		dir,
		"tsv",
		bytes.NewBufferString("a\tb\r\n\"x\ty\"\t\"y\nz\""),
		limits,
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"x\ty", "y\nz"}}, pasted.Rows)

	limits.MemoryBytes = 1
	limits.FileBytes = 3
	_, err = readFile(ctx, dir, "csv", bytes.NewBufferString("a\n1"), limits)
	require.ErrorIs(t, err, ErrLimit)

	_, err = readFile(ctx, dir, "csv", bytes.NewBufferString("a\n12"), limits)
	require.ErrorIs(t, err, ErrFileTooLarge)

	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, files)
}

func TestImportMemory(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	limits := auth.EffectiveLimits{Rows: 10, FileBytes: 1024, MemoryBytes: 256}
	dir := t.TempDir()

	for _, body := range []string{"a,b,c\n", "a,b\n1,2,3\n"} {
		_, err := readFile(ctx, dir, "csv", bytes.NewBufferString(body), limits)
		require.ErrorIs(t, err, ErrLimit)
	}

	_, err := readFile(
		ctx,
		dir,
		"csv",
		bytes.NewBufferString("a,b\n1,\"x,y\n,,z\""),
		limits,
	)
	require.NoError(t, err)

	shared := []string{strings.Repeat("x", 100)}
	records := [][]string{{"n"}, shared, shared, shared}

	_, err = readCells(ctx, limits, func() ([]string, error) {
		if len(records) == 0 {
			return nil, io.EOF
		}

		row := records[0]

		records = records[1:]

		return row, nil
	})
	require.ErrorIs(t, err, ErrLimit)

	path := filepath.Join(dir, "dense.parquet")

	const columns = 128

	data := &table.Table{Rows: make([][]any, 8193)}

	for i := range columns {
		data.Columns = append(
			data.Columns,
			table.Column{Name: "n" + strconv.Itoa(i), Type: table.Integer},
		)
	}

	empty := make([]any, columns)
	for i := range data.Rows {
		data.Rows[i] = empty
	}

	require.NoError(t, duck.WriteParquet(ctx, path, data))

	_, err = duck.ImportParquet(ctx, path, 16<<20, int64(len(data.Rows)))
	require.ErrorIs(t, err, duck.ErrImportLimit)
}

func TestTruncatedWorksheet(t *testing.T) {
	t.Parallel()

	book := excelize.NewFile()

	defer book.Close()

	sheet := []byte("<worksheet><sheetData><row/></sheetData>")
	book.Pkg.Store("xl/worksheets/sheet1.xml", sheet)
	require.False(t, validWorkbookXML(t.Context(), book))
}
