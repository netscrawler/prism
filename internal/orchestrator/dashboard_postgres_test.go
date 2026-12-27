package orchestrator

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"

	"prism/assets"
	"prism/internal/artifact"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardVersionsAreProductionResults(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	root := t.TempDir()
	storage := artifact.NewStore(pool, root, 4<<20)
	require.NoError(t, storage.Prepare())

	o, recorder := newRunOrch(t, nil)
	o.SetArtifactStorage(storage, 24*time.Hour, 1<<20)

	report := reportFixture("true", layout.FormatHTML)

	report.ID, report.RunID = uuid.New(), uuid.New()
	report.DSL = bytes.Replace(
		report.DSL,
		[]byte(`"title":"Test"`),
		[]byte(`"title":"Original dashboard"`),
		1,
	)
	report.DSL = bytes.Replace(
		report.DSL,
		[]byte(`"table":"q1"`),
		[]byte(
			`"table":"q1","on_click":{"action":"url","url":"https://example.test/items/${row.col}"}`,
		),
		1,
	)

	_, err := pool.Exec(
		t.Context(),
		"insert into reports (id, name, dsl) values ($1,$2,$3)",
		report.ID,
		report.Name,
		report.DSL,
	)
	require.NoError(t, err)

	cron := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindCron,
		nil,
		nil,
	)
	require.Equal(t, models.RunStatusSuccess, cron.Status, cron.Error)

	var (
		path     string
		defaults bool
		period   []byte
		hashes   []string
		clicks   string
	)

	require.NoError(t, pool.QueryRow(t.Context(), `
		select html_path, defaults, period, script_hashes, click_map::text from dashboard_versions
		where report_id = $1 and node_id = 'export' and run_id = $2
	`, report.ID, cron.ID).Scan(&path, &defaults, &period, &hashes, &clicks))
	require.True(t, defaults)
	require.Contains(t, string(period), "today")

	clickDigest := sha256.Sum256([]byte(assets.DashboardClicks))
	require.Equal(
		t,
		[]string{"sha256-" + base64.StdEncoding.EncodeToString(clickDigest[:])},
		hashes,
	)
	require.JSONEq(
		t,
		`{"listing":{"action":{"action":"url"},"rows":[{"url":"https://example.test/items/val"}]}}`,
		clicks,
	)

	original, err := os.ReadFile(filepath.Join(root, path))
	require.NoError(t, err)
	require.Contains(t, string(original), "Original dashboard")
	require.Contains(t, string(original), assets.DashboardClicks)

	report.RunID = uuid.New()
	report.Period = models.PeriodYesterday
	report.DSL = bytes.Replace(
		report.DSL,
		[]byte("Original dashboard"),
		[]byte("Updated dashboard"),
		1,
	)

	manual := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindManual,
		nil,
		nil,
	)
	require.Equal(t, models.RunStatusSuccess, manual.Status, manual.Error)
	require.NoError(t, pool.QueryRow(t.Context(),
		"select defaults from dashboard_versions where run_id = $1", manual.ID,
	).Scan(&defaults))
	require.False(t, defaults)

	unchanged, err := os.ReadFile(filepath.Join(root, path))
	require.NoError(t, err)
	require.Equal(t, original, unchanged)

	for _, kind := range []models.RunKind{
		models.RunKindWeb, models.RunKindTelegram, models.RunKindTest, models.RunKindPublic,
		models.RunKindPreview, "view", "cleanup",
	} {
		report.RunID = uuid.New()
		o.generateAndDeliver(t.Context(), report, kind, nil, nil)
	}

	report.RunID = uuid.New()
	report.Dedup = true
	recorder.prevOK, recorder.prevHash = true, cron.DataHash

	duplicate := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindCron,
		nil,
		nil,
	)
	require.Equal(t, models.RunStatusSkipped, duplicate.Status, duplicate.Error)

	report.RunID = uuid.New()
	report.Dedup = false
	report.DSL = bytes.Replace(
		report.DSL,
		[]byte(`"evaluation":"true"`),
		[]byte(`"evaluation":"false"`),
		1,
	)

	skipped := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindManual,
		nil,
		nil,
	)
	require.Equal(t, models.RunStatusSkipped, skipped.Status, skipped.Error)

	report.RunID = uuid.New()
	report.DSL = bytes.Replace(
		report.DSL,
		[]byte(`"evaluation":"false"`),
		[]byte(`"evaluation":"true"`),
		1,
	)
	report.DSL = bytes.Replace(
		report.DSL,
		[]byte(`"formats":["html"]`),
		[]byte(`"formats":["html","csv"]`),
		1,
	)
	report.Recipients = []models.Recipient{smbRcpt("bad")}

	partial := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindManual,
		nil,
		nil,
	)
	require.Equal(t, models.RunStatusPartial, partial.Status, partial.Error)
	require.Equal(t, "delivery_failed", partial.ErrorCode)

	report.RunID = uuid.New()
	report.Recipients = nil
	report.DSL = bytes.Replace(
		report.DSL,
		[]byte(`"formats":["html","csv"]`),
		[]byte(`"formats":["html","pdf"]`),
		1,
	)

	renderPartial := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindCron,
		nil,
		nil,
	)
	require.Equal(
		t,
		models.RunStatusPartial,
		renderPartial.Status,
		renderPartial.Error,
	)

	var count, size int

	require.NoError(
		t,
		pool.QueryRow(t.Context(), "select count(*), coalesce(sum(size_bytes), 0)::int from dashboard_versions").
			Scan(&count, &size),
	)
	require.Equal(t, 4, count)

	var quota, artifacts int

	require.NoError(t, pool.QueryRow(t.Context(), `
		select used_bytes, (select coalesce(sum(size_bytes), 0)::int from artifacts)
		from storage_usage where id = 1
	`).Scan(&quota, &artifacts))
	require.Equal(t, quota, artifacts+size)

	t.Run("two HTML outputs without recipients", func(t *testing.T) {
		pair := reportFixture("true", layout.FormatHTML)

		pair.ID, pair.RunID = report.ID, uuid.New()
		pair.DSL = bytes.Replace(pair.DSL, []byte(`{"id":"export"`), []byte(`
			{"id":"summary","component":"snk.report","inputs":["q1"],"properties":{
				"file_name":"summary","formats":["html"],
				"layout":{"rows":[{"blocks":[{"id":"totals","type":"table","w":12,"table":"q1"}]}]}
			}},
			{"id":"export"`), 1)

		_, personal, err := o.generateFile(
			t.Context(),
			pair,
			models.RunKindWeb,
			nil,
		)
		require.NoError(t, err)
		require.Equal(
			t,
			models.RunStatusSuccess,
			personal.Status,
			personal.Error,
		)

		var files, versions int

		require.NoError(t, pool.QueryRow(t.Context(), `
			select (select count(distinct export_node) from artifacts where run_id = $1 and format = 'html'),
			       (select count(*) from dashboard_versions where run_id = $1)
		`, personal.ID).Scan(&files, &versions))
		require.Equal(t, 2, files)
		require.Zero(t, versions)

		pair.RunID = uuid.New()

		production := o.generateAndDeliver(
			t.Context(),
			pair,
			models.RunKindManual,
			nil,
			nil,
		)
		require.Equal(
			t,
			models.RunStatusSuccess,
			production.Status,
			production.Error,
		)
		require.NoError(t, pool.QueryRow(t.Context(), `
			select count(distinct node_id) from dashboard_versions where run_id = $1
		`, production.ID).Scan(&versions))
		require.Equal(t, 2, versions)
	})
}
