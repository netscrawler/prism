package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

const (
	httpReportSource = `{"id":"data","component":"src.http","properties":{"card_uuid":"https://example.test/data"}}`
)

func luaReportNodes(scriptProperty string) string {
	return strings.Replace(httpReportSource, `"id":"data"`, `"id":"http"`, 1) +
		`,{"id":"data","component":"xf.lua","inputs":["http"],"properties":{"outputs":[{"name":"data"}],` +
		scriptProperty + `}}`
}

func writeValidationDSL(nodes, fields string) []byte {
	return fmt.Appendf(
		nil,
		`{"schema_version":2,"name":"report","title":"Report","evaluation":"true",%s
		"nodes":[%s,{"id":"output","component":"snk.report","inputs":["data"],"properties":{
		"title":"Report","formats":["csv"],"layout":{"page":{"orientation":"portrait"},
			"rows":[{"blocks":[{"id":"data","type":"table","w":12,"table":"data"}]}]}}}]}`,
		fields,
		nodes,
	)
}

func TestReportWriteValidationBeforeTransaction(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, nodes, fields, path, code, message string
	}{
		{
			name:  "HTTP URL with userinfo",
			nodes: strings.Replace(httpReportSource, "example.test", "user:pass@example.test", 1),
			path:  "/nodes/0/properties/card_uuid", code: "invalid_schema",
		},
		{
			name: "required parameter with cron", nodes: httpReportSource,
			fields: `"crons":["daily"],"parameters":[{"name":"region","type":"string","required":true}],`,
			path:   "/params/region", code: "param_missing",
		},
		{
			name: "unknown default period", nodes: httpReportSource,
			fields: `"default_period":"weak",`,
			path:   "/default_period", code: "invalid_schema",
		},
		{
			name:  "empty inline Lua",
			nodes: luaReportNodes(`"script":""`),
			path:  "/nodes/1/properties/script", code: "invalid_schema",
			message: "Введите код Lua.",
		},
		{
			name:  "invalid inline Lua syntax",
			nodes: luaReportNodes(`"script":"local private_marker =\n)"`),
			path:  "/nodes/1/properties/script", code: "lua_compile",
			message: "Ошибка синтаксиса Lua, строка 2. Проверьте код.",
		},
		{
			name:  "invalid inline Lua jump",
			nodes: luaReportNodes(`"script":"local x = 1\ngoto private_marker"`),
			path:  "/nodes/1/properties/script", code: "lua_compile",
			message: "Ошибка компиляции Lua, строка 2. Проверьте код.",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, result, err := store.ValidateReportDSL(
				writeValidationDSL(tt.nodes, tt.fields),
			)
			require.NoError(t, err)
			require.False(t, result.Valid)
			require.Len(t, result.Fields, 1)
			require.Equal(t, tt.path, result.Fields[0].Path)
			require.Equal(t, tt.code, result.Fields[0].Code)

			if tt.message != "" {
				require.Equal(t, tt.message, result.Fields[0].Message)
			}
		})
	}

	raw := writeValidationDSL(httpReportSource, "")

	raw = []byte(
		strings.Replace(
			string(raw),
			`"evaluation":"true"`,
			`"evaluation":"undeclared()"`,
			1,
		),
	)

	_, result, err := store.ValidateReportDSL(raw)
	require.NoError(t, err)
	require.Len(t, result.Fields, 1)
	require.Equal(t, "/evaluation", result.Fields[0].Path)
	require.Equal(t, "cel_compile", result.Fields[0].Code)
}

func TestReportWriteParameterDefaults(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		fields, period string
	}{
		{
			fields: `"parameters":[{"name":"region","type":"string","required":true}],`,
			period: "today",
		},
		{
			fields: `"crons":["daily"],"default_period":"yesterday",
				"parameters":[{"name":"region","type":"string","required":true,"default":"msk"}],`,
			period: "yesterday",
		},
	} {
		report, result, err := store.ValidateReportDSL(
			writeValidationDSL(httpReportSource, tt.fields),
		)
		require.NoError(t, err)
		require.True(t, result.Valid, "%+v", result.Fields)
		require.Equal(t, tt.period, report.DefaultPeriod)
	}
}

func TestReportWriteValidationReferences(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, nodes, fields, path, code string
		expect                          func(pgxmock.PgxPoolIface)
		refs                            store.ReportReferences
	}{
		{
			name: "deleted recipient", nodes: httpReportSource, fields: `"recipients":["ops"],`,
			path: "/recipients/0", code: "recipient_not_found",
			expect: func(pool pgxmock.PgxPoolIface) {
				pool.ExpectQuery("LockReportRecipient.*for share").WithArgs("ops").WillReturnError(pgx.ErrNoRows)
			},
		},
		{
			name: "recipient chat mismatch", nodes: httpReportSource, fields: `"recipients":["ops"],`,
			path: "/recipients/0", code: "recipient_chat_mismatch",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectReportRecipient(pool)
				pool.ExpectQuery("LockReportChatChannel.*for share").WithArgs(int32(12)).
					WillReturnRows(pgxmock.NewRows([]string{"ch_type"}).AddRow("max"))
			},
		},
		{
			name:  "connection kind mismatch",
			nodes: `{"id":"data","component":"src.postgres","connection":"source","properties":{"query":"select 1"}}`,
			path:  "/nodes/0/connection", code: "connection_kind_mismatch",
			expect: func(pool pgxmock.PgxPoolIface) {
				pool.ExpectQuery("LockReportConnection.*for share").WithArgs("source").
					WillReturnRows(pgxmock.NewRows([]string{"id", "kind", "grafana", "http_secret_name"}).AddRow(pgtype.UUID{Valid: true}, "http", "", (*string)(nil)))
				pool.ExpectQuery("CanUseReportSource").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
					WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))
			},
		},
		{
			name: "invalid stored cron", nodes: httpReportSource, fields: `"crons":["daily"],`,
			path: "/crons/0", code: "invalid_cron",
			expect: func(pool pgxmock.PgxPoolIface) {
				pool.ExpectQuery("LockReportCron.*for share").WithArgs("daily").
					WillReturnRows(pgxmock.NewRows([]string{"id", "cron", "public_id"}).AddRow(int32(1), "not cron", pgtype.UUID{}))
				pool.ExpectQuery("CheckDeliveryUse").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).WillReturnRows(pgxmock.NewRows([]string{"allowed"}).AddRow(true))
			},
		},
		{
			name:  "invalid library script",
			nodes: luaReportNodes(`"script_name":"library"`),
			path:  "/nodes/1/properties/script_name", code: "lua_compile",
			expect: func(pool pgxmock.PgxPoolIface) {
				pool.ExpectQuery("LockReportScript.*for share").WithArgs("library").
					WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(int32(12)))
				pool.ExpectQuery("GetReportScriptForUse").WithArgs(int32(12), pgxmock.AnyArg()).
					WillReturnRows(pgxmock.NewRows([]string{"script"}).AddRow("local private_marker =\n)"))
			},
		},
		{
			name: "valid links", nodes: httpReportSource, fields: `"recipients":["ops"],"crons":["daily"],`,
			expect: func(pool pgxmock.PgxPoolIface) {
				expectReportRecipient(pool)
				pool.ExpectQuery("LockReportChatChannel.*for share").WithArgs(int32(12)).
					WillReturnRows(pgxmock.NewRows([]string{"ch_type"}).AddRow("tg"))
				pool.ExpectQuery("LockReportCron.*for share").WithArgs("daily").
					WillReturnRows(pgxmock.NewRows([]string{"id", "cron", "public_id"}).AddRow(int32(31), "0 9 * * *", pgtype.UUID{}))
				pool.ExpectQuery("CheckDeliveryUse").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).WillReturnRows(pgxmock.NewRows([]string{"allowed"}).AddRow(true))
			},
			refs: store.ReportReferences{RecipientIDs: []int32{11}, CronIDs: []int32{31}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool, err := pgxmock.NewPool()
			require.NoError(t, err)
			t.Cleanup(pool.Close)
			pool.ExpectBegin()
			tt.expect(pool)
			pool.ExpectCommit()

			report, result, err := store.ValidateReportDSL(
				writeValidationDSL(tt.nodes, tt.fields),
			)
			require.NoError(t, err)
			require.True(t, result.Valid, "%+v", result.Fields)

			var refs store.ReportReferences

			require.NoError(
				t,
				db.ExecTx(t.Context(), pool, func(q *sqlcgen.Queries) error {
					refs, result, err = store.ValidateReportReferences(
						t.Context(),
						q,
						report,
						uuid.New(),
					)

					return err
				}),
			)
			require.Equal(
				t,
				tt.refs.RecipientIDs,
				append([]int32(nil), refs.RecipientIDs...),
			)
			require.Equal(
				t,
				tt.refs.CronIDs,
				append([]int32(nil), refs.CronIDs...),
			)

			if tt.code == "" {
				require.True(t, result.Valid, "%+v", result.Fields)
			} else {
				require.False(t, result.Valid)
				require.Len(t, result.Fields, 1)
				require.Equal(t, tt.path, result.Fields[0].Path)
				require.Equal(t, tt.code, result.Fields[0].Code)

				if tt.code == "lua_compile" {
					require.Equal(
						t,
						"Недопустимый скрипт Lua.",
						result.Fields[0].Message,
					)
				}
			}

			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestReportWriteValidationDoesNotExecute(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}),
	)
	t.Cleanup(server.Close)

	nodes := strings.Replace(luaReportNodes(`"script":"error('must not run')"`),
		"https://example.test", server.URL, 1)
	raw := writeValidationDSL(nodes, "")

	raw = []byte(
		strings.Replace(
			string(raw),
			`"evaluation":"true"`,
			`"evaluation":"int('must not run') > 0"`,
			1,
		),
	)

	report, result, err := store.ValidateReportDSL(raw)
	require.NoError(t, err)
	require.True(t, result.Valid, "%+v", result.Fields)

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	pool.ExpectBegin()
	pool.ExpectCommit()
	require.NoError(
		t,
		db.ExecTx(t.Context(), pool, func(q *sqlcgen.Queries) error {
			_, result, err = store.ValidateReportReferences(
				t.Context(),
				q,
				report,
				uuid.New(),
			)

			return err
		}),
	)
	require.True(t, result.Valid, "%+v", result.Fields)
	require.NoError(t, pool.ExpectationsWereMet())
	require.Zero(t, calls.Load())
}

func expectReportRecipient(pool pgxmock.PgxPoolIface) {
	pool.ExpectQuery("LockReportRecipient.*for share").WithArgs("ops").
		WillReturnRows(pgxmock.NewRows([]string{"id", "type", "chat_id", "email_id", "remote_path", "public_id"}).
			AddRow(int32(11), new("tg"), new(int32(12)), (*int32)(nil), (*string)(nil), pgtype.UUID{}),
		)
	pool.ExpectQuery("CheckDeliveryUse").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"allowed"}).AddRow(true))
}
