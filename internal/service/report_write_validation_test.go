package service

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"support_bot/internal/connection"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/store"

	"github.com/jackc/pgx/v5"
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
		name, nodes, fields, path, code string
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
			name:  "invalid inline Lua",
			nodes: luaReportNodes(`"script":"local ="`),
			path:  "/nodes/1/properties/script", code: "lua_compile",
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

			if tt.code != "" {
				require.Equal(t, tt.code, result.Fields[0].Code)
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
				pool.ExpectQuery("LockReportConnection.*for share").WithArgs("source", []string{"postgres"}).WillReturnError(pgx.ErrNoRows)
				pool.ExpectQuery("ConnectionNameExists").WithArgs("source").
					WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))
			},
		},
		{
			name: "invalid stored cron", nodes: httpReportSource, fields: `"crons":["daily"],`,
			path: "/crons/0", code: "invalid_cron",
			expect: func(pool pgxmock.PgxPoolIface) {
				pool.ExpectQuery("LockReportCron.*for share").WithArgs("daily").
					WillReturnRows(pgxmock.NewRows([]string{"id", "cron"}).AddRow(int32(1), "not cron"))
			},
		},
		{
			name:  "invalid library script",
			nodes: luaReportNodes(`"script_name":"library"`),
			path:  "/nodes/1/properties/script_name", code: "lua_compile",
			expect: func(pool pgxmock.PgxPoolIface) {
				pool.ExpectQuery("LockReportScript.*for share").WithArgs("library").
					WillReturnRows(pgxmock.NewRows([]string{"script"}).AddRow("local ="))
			},
		},
		{
			name: "valid links", nodes: httpReportSource, fields: `"recipients":["ops"],"crons":["daily"],`,
			expect: func(pool pgxmock.PgxPoolIface) {
				expectReportRecipient(pool)
				pool.ExpectQuery("LockReportChatChannel.*for share").WithArgs(int32(12)).
					WillReturnRows(pgxmock.NewRows([]string{"ch_type"}).AddRow("tg"))
				pool.ExpectQuery("LockReportCron.*for share").WithArgs("daily").
					WillReturnRows(pgxmock.NewRows([]string{"id", "cron"}).AddRow(int32(31), "0 9 * * *"))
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
						nil,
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
				nil,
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
		WillReturnRows(pgxmock.NewRows([]string{"id", "type", "chat_id", "email_id", "remote_path"}).
			AddRow(int32(11), new("tg"), new(int32(12)), (*int32)(nil), (*string)(nil)),
		)
}

func TestReportWriteValidationConfigConnection(t *testing.T) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	pool.ExpectQuery("GetConnectionStats").
		WillReturnRows(pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(int64(0), false))

	sources, err := connection.NewProvider(t.Context(), []connection.Entry{
		{
			Kind:   connection.HTTP,
			Name:   "local",
			Config: connection.HTTPConfig{BaseURL: "https://example.test"},
		},
	}, sqlcgen.New(pool), nil, slog.Default())
	require.NoError(t, err)

	report, result, err := store.ValidateReportDSL(writeValidationDSL(
		`{"id":"data","component":"src.http","connection":"local","properties":{}}`,
		"",
	))
	require.NoError(t, err)
	require.True(t, result.Valid, "%+v", result.Fields)
	pool.ExpectBegin()
	pool.ExpectCommit()
	require.NoError(
		t,
		db.ExecTx(t.Context(), pool, func(q *sqlcgen.Queries) error {
			_, result, err = store.ValidateReportReferences(
				t.Context(),
				q,
				report,
				sources,
			)

			return err
		}),
	)
	require.True(t, result.Valid, "%+v", result.Fields)
	require.NoError(t, pool.ExpectationsWereMet())
}
