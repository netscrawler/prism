package tests

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/layout"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestEditorDictionaries(t *testing.T) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	log := slog.New(slog.DiscardHandler)
	queries := sqlcgen.New(pool)

	call := editorContractClient(
		pool,
		handlers.NewEditorContractsHandler(queries, log),
	)
	for _, role := range []string{auth.RoleAdmin, auth.RoleEditor} {
		lookupSessionRole(pool, role, false)

		a, b, c := pg(uuid.UUID{1}), pg(uuid.UUID{2}), pg(uuid.UUID{3})
		rows := pgxmock.NewRows([]string{"id", "name", "kind", "display_name", "base_url"}).
			AddRow(a, "inventory", "http", "inventory", "https://service.test:8443/path").
			AddRow(b, "orders", "postgres", "orders", "").
			AddRow(c, "unmatched", "http", "unmatched", "https://other.test")

		pool.ExpectQuery("ListConnectionNames").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(rows)
		pool.ExpectQuery("GetEditorDictionaryNames").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{
				"recipients",
				"chats",
				"crons",
				"secrets",
				"secret_hosts", "secret_ids",
			}).AddRow(
				[]string{
					"finance",
				}, []string{"Operations"}, []string{"weekly"},
				[]string{"all", "port", "wrong"},
				[]string{
					"SERVICE.test",
					"service.test:8443",
					"service.test:443",
				}, []pgtype.UUID{a, b, c},
			),
			)

		pool.ExpectQuery("ListEditorScripts").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(
				pgxmock.NewRows([]string{"name", "mask", "is_owner"}).
					AddRow("join", int32(2), false),
			)

		rec := call("/api/v1/dictionaries")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		validateOpenAPIResponse(t, "GET /api/v1/dictionaries", rec)

		var fields map[string]json.RawMessage

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &fields))
		checkEditorLayout(t, fields)

		require.NotContains(t, rec.Body.String(), "service.test")
		require.NotContains(t, rec.Body.String(), "other.test")
		require.JSONEq(t, `[
			{"id":"01000000-0000-0000-0000-000000000000","name":"inventory","kind":"http","scope":"personal","display_name":"inventory"},
			{"id":"02000000-0000-0000-0000-000000000000","name":"orders","kind":"postgres","scope":"personal","display_name":"orders"},
			{"id":"03000000-0000-0000-0000-000000000000","name":"unmatched","kind":"http","scope":"personal","display_name":"unmatched"}
		]`, string(fields["connections"]))

		checkConnectionSchemas(t, fields["connection_schemas"])

		for _, key := range []string{"connections", "connection_schemas", "block_formats", "palette", "style_presets"} {
			delete(fields, key)
		}

		original, err := json.Marshal(fields)
		require.NoError(t, err)
		require.JSONEq(t, `{
			"export_formats": ["csv", "html", "pdf", "png", "text", "xlsx"],
			"recipient_types": ["email", "tg", "smb", "max"],
			"period_presets": ["today", "yesterday", "week", "month"],
			"recipients": ["finance"], "chats": ["Operations"], "crons": ["weekly"],
			"scripts": ["join"], "secrets": ["all", "port", "wrong"],
			"secret_ids": {"all":"01000000-0000-0000-0000-000000000000","port":"02000000-0000-0000-0000-000000000000","wrong":"03000000-0000-0000-0000-000000000000"},
			"script_actions": {"join":{"view":false,"use":true,"edit":false,"manage":false}},
			"http_secrets": {"inventory": ["all", "port"], "unmatched": []}
		}`, string(original))
	}

	lookupSessionRole(pool, auth.RoleViewer, false)
	require.Equal(t, http.StatusForbidden, call("/api/v1/dictionaries").Code)
	require.NoError(t, pool.ExpectationsWereMet())
}

func checkEditorLayout(t *testing.T, fields map[string]json.RawMessage) {
	t.Helper()

	var formats map[layout.BlockType][]layout.Format

	require.NoError(t, json.Unmarshal(fields["block_formats"], &formats))
	require.Len(t, formats, 6)

	for kind, actual := range formats {
		def, ok := layout.BlockDefinition(kind)
		require.True(t, ok)

		var expected []layout.Format

		for format, supported := range def.Formats {
			if supported {
				expected = append(expected, format)
			}
		}

		require.ElementsMatch(t, expected, actual, kind)
		require.Equal(
			t,
			kind == "table",
			slices.Contains(actual, layout.FormatCSV),
		)
		require.Equal(
			t,
			kind == "metric" || kind == "heading" || kind == "text",
			slices.Contains(actual, layout.FormatText),
		)
	}

	var palette []layout.PaletteColor

	require.NoError(t, json.Unmarshal(fields["palette"], &palette))
	require.Equal(t, layout.Palette, palette)

	var presets map[string]layout.StylePreset

	require.NoError(t, json.Unmarshal(fields["style_presets"], &presets))
	require.Equal(t, layout.StylePresets, presets)
}

func checkConnectionSchemas(t *testing.T, raw json.RawMessage) {
	t.Helper()

	var schemas map[connection.Kind]json.RawMessage

	require.NoError(t, json.Unmarshal(raw, &schemas))
	require.Len(t, schemas, 8)

	for kind, actual := range schemas {
		schema, ok := kind.Schema()
		require.True(t, ok)

		expected, err := json.Marshal(schema)
		require.NoError(t, err)
		require.JSONEq(t, string(expected), string(actual), kind)
	}

	var postgres connection.Schema

	require.NoError(t, json.Unmarshal(schemas[connection.Postgres], &postgres))
	require.Equal(
		t,
		connection.Schema{Type: "string", Secret: true},
		postgres.Properties["dsn"],
	)
	require.Equal(
		t,
		connection.Schema{Type: "boolean"},
		postgres.Properties["read_only"],
	)

	var prometheus connection.Schema

	require.NoError(
		t,
		json.Unmarshal(schemas[connection.Prometheus], &prometheus),
	)
	require.True(
		t,
		prometheus.Properties["basic_auth"].Properties["password"].Secret,
	)
}

func TestEditorComponents(t *testing.T) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	log := slog.New(slog.DiscardHandler)
	call := editorContractClient(
		pool,
		handlers.NewEditorContractsHandler(nil, log),
	)
	lookupSessionRole(pool, auth.RoleEditor, false)

	rec := call("/api/v1/components")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	validateOpenAPIResponse(t, "GET /api/v1/components", rec)

	var catalog []struct {
		Name       string          `json:"name"`
		Properties json.RawMessage `json:"properties_schema"`
		Inputs     json.RawMessage `json:"inputs"`
		Outputs    json.RawMessage `json:"outputs"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &catalog))

	require.Len(t, catalog, len(component.All()))

	rules := map[int]string{
		-1: `{"count":-1,"declaration":"properties.outputs"}`,
		0:  `{"count":0,"declaration":"none"}`,
		1:  `{"count":1,"declaration":"output"}`,
	}
	names := make([]string, 0, len(catalog))

	for _, entry := range catalog {
		names = append(names, entry.Name)

		def, ok := component.Lookup(entry.Name)
		require.True(t, ok)
		require.JSONEq(t, rules[def.Outputs], string(entry.Outputs), entry.Name)

		if def.Kind == component.Transform && entry.Name != "xf.lua" &&
			entry.Name != "xf.sql" {
			inputs := `{"min":1,"max":1,"ordered":false}`
			switch entry.Name {
			case "xf.join", "xf.join.cross", "xf.lookup", "xf.semi", "xf.anti":
				inputs = `{"min":2,"max":2,"ordered":false}`
			case "xf.union", "xf.unionall", "xf.intersect", "xf.except":
				inputs = `{"min":2,"max":3,"ordered":false}`
			case "xf.map":
				inputs = `{"min":1,"max":4,"ordered":false}`
			}

			require.JSONEq(t, inputs, string(entry.Inputs))

			properties, err := json.Marshal(def.Schema())
			require.NoError(t, err)
			require.JSONEq(t, string(properties), string(entry.Properties))
		}

		if entry.Name == "xf.lua" {
			require.JSONEq(t, rules[-1], string(entry.Outputs))
		}

		if entry.Name == "xf.sql" {
			require.Contains(t, string(entry.Properties), `"sql"`)
			require.JSONEq(
				t,
				`{"min":1,"max":-1,"ordered":false}`,
				string(entry.Inputs),
			)
		}
	}

	require.ElementsMatch(t, []string{
		"src.appmetrica",
		"src.dataset",
		"src.grafana_alerts",
		"src.http",
		"src.jira",
		"src.metabase",
		"src.postgres",
		"src.prometheus",
		"src.zabbix",
		"xf.project",
		"xf.dropcol",
		"xf.reorder",
		"xf.rename",
		"xf.cast",
		"xf.addcol",
		"xf.coalesce",
		"xf.compare",
		"xf.uuid",
		"xf.surrogatekey",
		"xf.filter",
		"xf.distinct",
		"xf.sort",
		"xf.topn",
		"xf.skip",
		"xf.sample",
		"xf.rank.filter",
		"xf.fill_forward",
		"xf.fill_backward",
		"xf.fill_constant",
		"xf.groupby",
		"xf.rollup",
		"xf.cube",
		"xf.aggwin",
		"xf.cumulative",
		"xf.rownum",
		"xf.rank",
		"xf.denserank",
		"xf.ntile",
		"xf.lead",
		"xf.lag",
		"xf.first",
		"xf.last",
		"xf.sessionize",
		"xf.split",
		"xf.concat",
		"xf.format",
		"xf.url.parse",
		"xf.text.similarity",
		"xf.text.base64",
		"xf.text.padding",
		"xf.text.reverse",
		"xf.dt.parse",
		"xf.dt.format",
		"xf.dt.extract",
		"xf.dt.diff",
		"xf.dt.add",
		"xf.dt.trunc",
		"xf.dt.tz",
		"xf.dt.bin",
		"xf.dt.now",
		"xf.num.round",
		"xf.num.abs",
		"xf.num.log",
		"xf.num.power",
		"xf.num.bucketize",
		"xf.num.sqrt",
		"xf.num.mod",
		"xf.dt.epoch",
		"xf.text.slug",
		"xf.text.strip_html",
		"xf.text.tocolumns",
		"xf.text.repeat",
		"xf.hash",
		"xf.regex",
		"xf.regex.extract",
		"xf.regex.match",
		"xf.text.replace",
		"xf.text.match",
		"xf.trim",
		"xf.case",
		"xf.length",
		"xf.substring",
		"xf.approx.quantile",
		"xf.count",
		"xf.join",
		"xf.join.cross",
		"xf.lookup",
		"xf.semi",
		"xf.anti",
		"xf.union",
		"xf.unionall",
		"xf.intersect",
		"xf.except",
		"xf.map",
		"xf.lua",
		"xf.sql",
		"qa.assert",
		"snk.report",
	}, names)
	lookupSessionRole(pool, auth.RoleViewer, false)
	require.Equal(t, http.StatusForbidden, call("/api/v1/components").Code)
	require.NoError(t, pool.ExpectationsWereMet())
}

func editorContractClient(
	pool pgxmock.PgxPoolIface,
	editor *handlers.EditorContractsHandler,
) func(string) *httptest.ResponseRecorder {
	log := slog.New(slog.DiscardHandler)
	deps := testWeb(log)

	deps.Sessions = auth.NewSessions(pool)
	deps.EditorContracts = editor

	srv := http2.New(
		&http2.Config{MaxBodyBytes: 1024}, &web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log), deps, log,
	)

	return func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, http.NoBody)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: gateTok})

		rec := httptest.NewRecorder()
		srv.Router().Mux().ServeHTTP(rec, req)

		return rec
	}
}
