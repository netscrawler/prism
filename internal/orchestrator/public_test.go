package orchestrator

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"

	"prism/internal/export/layout"
	"prism/internal/generator"
	"prism/internal/models"

	"github.com/stretchr/testify/require"
)

func TestPublicOutputSelection(t *testing.T) {
	t.Parallel()

	const raw = `{
 "schema_version":2,"name":"daily","title":"Test","evaluation":"params.region == 'msk'",
 "parameters":[{"name":"region","type":"string","required":true,"default":"msk"}],
 "nodes":[
 {"id":"data","component":"xf.sql","properties":{"sql":"select region from _params"}},
 {"id":"first","component":"snk.report","inputs":["data"],"properties":{
 "file_name":"other","formats":["csv"],"layout":{"page":{"orientation":"portrait"},
 "rows":[{"blocks":[{"id":"a","type":"table","w":12,"table":"data"}]}]}}},
 {"id":"second","component":"snk.report","inputs":["data"],"properties":{
 "file_name":"../out","formats":["pdf","csv"],"layout":{"page":{"orientation":"portrait"},
 "rows":[{"blocks":[{"id":"b","type":"table","w":6,"table":"data"},{"id":"c","type":"table","w":6,"table":"data"}]}]}}}
 ]}`

	o := &Orchestrator{gen: newTestGenerator(t, nil)}
	report := models.Report{Name: "daily", DSL: []byte(raw), Dedup: true}
	generate := func(outputs ...models.PublicOutput) (models.Data, models.Run, error) {
		report.PublicOutputs = outputs

		return o.generateFile(t.Context(), report, models.RunKindPublic, nil)
	}
	html, run, err := generate(
		models.PublicOutput{NodeID: "second", Format: layout.FormatHTML},
	)
	require.NoError(t, err)
	require.Equal(t, models.RunStatusSuccess, run.Status)
	require.Empty(t, run.DataHash)
	require.Equal(t, "out.html", html.FileName)
	require.Contains(t, html.Data.String(), "msk")
	require.True(t, bytes.Equal([]byte(raw), report.DSL))

	single, _, err := generate(
		models.PublicOutput{NodeID: "first", Format: layout.FormatCSV},
	)
	require.NoError(t, err)
	require.Equal(t, "other_data.csv", single.FileName)
	require.Contains(t, single.Data.String(), "msk")

	pdf := models.PublicOutput{NodeID: "second", Format: layout.FormatPDF}
	csv := models.PublicOutput{NodeID: "second", Format: layout.FormatCSV}
	failed, run, err := generate(pdf)
	require.Error(t, err)
	require.Nil(t, failed.Data)
	require.Equal(t, models.RunStatusFailed, run.Status)

	files, _, err := generate(csv)
	require.NoError(t, err)
	require.Equal(t, "daily_csv.zip", files.FileName)
	checkPublicZip(
		t,
		files,
		[]string{"out_data.csv", "out_data_2.csv"},
		[]string{"msk", "msk"},
	)

	report.PublicLegacy = true

	first, run, err := generate(pdf, csv)
	require.NoError(t, err)
	require.Equal(t, models.RunStatusPartial, run.Status)
	require.Equal(t, "out_data.csv", first.FileName)
}

func TestPublicPNGPages(t *testing.T) {
	t.Parallel()

	files := []models.Data{
		models.NewArtifactData(
			layout.FormatPNG,
			"daily_p01.png",
			[]byte("first"),
		),
		models.NewArtifactData(
			layout.FormatPNG,
			"daily_p02.png",
			[]byte("second"),
		),
	}
	o := &Orchestrator{
		gen: resultGenerator{generator.Result{Approved: true, Files: files}},
	}
	report := models.Report{
		Name: "daily",
		PublicOutputs: []models.PublicOutput{
			{NodeID: "main", Format: layout.FormatPNG},
		},
	}
	data, _, err := o.generateFile(
		t.Context(),
		report,
		models.RunKindPublic,
		nil,
	)
	require.NoError(t, err)
	require.Equal(t, "daily_png.zip", data.FileName)
	checkPublicZip(
		t,
		data,
		[]string{"daily_p01.png", "daily_p02.png"},
		[]string{"first", "second"},
	)

	o.maxResultBytes = int64(data.Data.Len() - 1)

	_, run, err := o.generateFile(
		t.Context(),
		report,
		models.RunKindPublic,
		nil,
	)
	require.ErrorIs(t, err, errResultTooLarge)
	require.Equal(t, "result_too_large", run.ErrorCode)
}

func checkPublicZip(t *testing.T, data models.Data, names, contents []string) {
	t.Helper()

	archive, err := zip.NewReader(
		bytes.NewReader(data.Data.Bytes()),
		int64(data.Data.Len()),
	)
	require.NoError(t, err)
	require.Len(t, archive.File, len(names))

	for i, file := range archive.File {
		require.Equal(t, names[i], file.Name)

		f, err := file.Open()
		require.NoError(t, err)

		content, err := io.ReadAll(f)
		require.NoError(t, err)
		require.NoError(t, f.Close())
		require.Contains(t, string(content), contents[i])
	}
}
