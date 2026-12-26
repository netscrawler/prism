package tests

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

const (
	reportsURL     = "/api/v1/reports"
	reportsTestDSL = `{
	"schema_version":2, "name":"usage", "title":"Usage",
	"x-ui":{"hidden":"details"},
	%s
	"parameters":[
		{"name":"site", "type":"string", "title":"Site", "required":true,
		 "default":"Moscow", "pattern":"^M", "options_from":{"node":"query", "field":"site"}},
		{"name":"region", "type":"string", "enum":["all"]},
		{"name":"limit", "type":"integer", "minimum":1, "maximum":100}
	],
	"nodes":[
		{"id":"query","component":"xf.sql","properties":{"sql":"select data"}},
		{"id":"chart","component":"snk.report","properties":{
		 "title":"Chart","formats":["html","csv"],"file_name":"private",
		 "layout":{"page":{"orientation":"portrait"}}}},
		{"id":"download","component":"snk.report","properties":{"formats":["pdf"]}}
	]
}`
)

func TestReportDetail(t *testing.T) {
	t.Parallel()

	reportID, accountID := uuid.New(), uuid.New()
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

	const liveDSL = `"live":{"enabled":true,"cache_ttl_minutes":37},`

	for _, tt := range []struct {
		name         string
		role         string
		visible      bool
		want         int
		liveDSL      string
		liveMetadata string
	}{
		{"hidden viewer report", auth.RoleViewer, false, http.StatusNotFound, "", ""},
		{"viewer report without live", auth.RoleViewer, true, http.StatusOK, "", `"live_enabled":false,`},
		{
			"viewer report with explicit TTL", auth.RoleViewer, true, http.StatusOK,
			liveDSL, `"live_enabled":true,"cache_ttl_minutes":37,`,
		},
		{"editor report", auth.RoleEditor, false, http.StatusOK, liveDSL, ""},
		{"admin report", auth.RoleAdmin, false, http.StatusOK, liveDSL, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h, pool := testReportsHandler(t)
			privileged := tt.role != auth.RoleViewer
			dsl := fmt.Sprintf(reportsTestDSL, tt.liveDSL)
			pool.ExpectQuery("GetReport").
				WithArgs(pg(accountID), privileged, pg(reportID)).
				WillReturnRows(pgxmock.NewRows([]string{
					"id",
					"name",
					"dsl",
					"active",
					"archived",
					"revision",
					"updated_at",
					"updated_by_id",
					"updated_by_login",
					"all_access",
					"mask",
					"is_manager",
					"group_names",
					"groups_partial",
					"viewer_visible",
					"groups",
					"desired_revision",
					"applied_revision",
					"scheduler_state",
					"version",
				}).AddRow(
					pg(
						reportID,
					), "usage", []byte(dsl), !privileged, privileged, int64(7),
					pgtype.Timestamptz{
						Time:  now,
						Valid: true,
					}, pgtype.UUID{}, "ctl",
					false, map[bool]int32{true: 7, false: 3}[privileged], privileged, []string{}, false, tt.visible, []pgtype.UUID{}, int64(4), int64(3), "pending", int32(1),
				),
				)

			req := testReportsRequest(
				reportsURL+"/"+reportID.String(),
				accountID,
				tt.role,
			)
			req.SetPathValue(common.PathID, reportID.String())

			rec := httptest.NewRecorder()
			h.Get(rec, req)
			require.Equal(t, tt.want, rec.Code)

			if privileged {
				require.Equal(
					t,
					fmt.Sprintf(`"report:%s:7"`, reportID),
					rec.Header().Get(httplib.HeaderETag),
				)
				require.JSONEq(t, fmt.Sprintf(`{
					"actions":{"view":true,"use":true,"edit":true,"manage":true},"group_names":[],"groups_partial":false,"id":%q,"active":false,"dsl":%s,"version":1,"revision":7,"archived":true,
					"updated_at":"2026-12-15T00:00:00Z","updated_by":{"id":null,"login":"ctl"},
					"access":{"all":false,"groups":[]},
					"scheduler":{"desired_revision":4,"applied_revision":3,"state":"pending"}
				}`, reportID.String(), dsl), rec.Body.String())

				return
			}

			require.Empty(t, rec.Header().Get(httplib.HeaderETag))

			if tt.want == http.StatusNotFound {
				require.Contains(t, rec.Body.String(), `"error":"not_found"`)
				require.NotContains(t, rec.Body.String(), reportID.String())

				return
			}

			require.JSONEq(t, fmt.Sprintf(`{
				"actions":{"view":true,"use":true,"edit":false,"manage":false},"group_names":[],"groups_partial":false,"id":%q,"name":"usage","title":"Usage","active":true,"revision":7,"uses_period":true,
				"default_period":"today","period_presets":["today","yesterday","week","month"],
				%s
				"parameters":[
					{"name":"site","type":"string","title":"Site","required":true,"default":"Moscow","has_options":true},
					{"name":"region","type":"string","required":false,"enum":["all"],"has_options":false},
					{"name":"limit","type":"integer","required":false,"minimum":1,"maximum":100,"has_options":false}
				],
				"outputs":[
					{"node_id":"chart","title":"Chart","formats":["html","csv"],"dashboard":true},
					{"node_id":"download","title":"Usage","formats":["pdf"],"dashboard":false}
				]
			}`, reportID.String(), tt.liveMetadata), rec.Body.String())
		})
	}
}

func TestReportsList(t *testing.T) {
	t.Parallel()

	first, second := uuid.New(), uuid.New()
	groups := []pgtype.UUID{pg(first), pg(second)}

	reportID, accountID := uuid.New(), uuid.New()
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

	for _, tt := range []struct {
		role       string
		privileged bool
		want       string
	}{
		{auth.RoleViewer, false, `{"actions":{"view":true,"use":true,"edit":false,"manage":false},"group_names":[],"groups_partial":false,"id":%q,"name":"usage","title":"Usage","active":true,"uses_period":false}`},
		{auth.RoleAdmin, true, `{
			"actions":{"view":true,"use":true,"edit":true,"manage":true},"group_names":[],"groups_partial":false,"id":%q,"name":"usage","title":"Usage","active":true,"archived":false,
			"all":true,"groups":[],"updated_at":"2026-12-15T00:00:00Z","last_run_status":null
		}`},
	} {
		t.Run(tt.role, func(t *testing.T) {
			t.Parallel()

			h, pool := testReportsHandler(t)
			pool.ExpectQuery("CountReports").
				WithArgs(pg(accountID), false, (*bool)(nil), groups, tt.privileged, "usage").
				WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(3)))
			pool.ExpectQuery("ListReports").
				WithArgs(pg(accountID), tt.privileged, false, (*bool)(nil), groups, "usage", int64(2), int32(1)).
				WillReturnRows(pgxmock.NewRows([]string{
					"id",
					"name",
					"title",
					"uses_period",
					"active",
					"archived",
					"all_access",
					"mask",
					"is_manager",
					"group_names",
					"groups_partial",
					"updated_at",
					"groups",
					"last_run_status",
				}).AddRow(
					pg(
						reportID,
					), "usage", "Usage", false, true, false, true, map[bool]int32{true: 7, false: 3}[tt.privileged], tt.privileged, []string{}, false,
					pgtype.Timestamptz{
						Time:  now,
						Valid: true,
					}, []pgtype.UUID{}, "",
				),
				)

			req := testReportsRequest(
				reportsURL+"?limit=1&offset=2&q=usage&group_id="+first.String()+"&group_id="+second.String(),
				accountID,
				tt.role,
			)
			rec := httptest.NewRecorder()
			h.List(rec, req)
			require.Equal(t, http.StatusOK, rec.Code)
			require.JSONEq(
				t,
				`{"total":3,"items":[`+fmt.Sprintf(
					tt.want,
					reportID.String(),
				)+`]}`,
				rec.Body.String(),
			)
		})
	}
}

func TestReportListFilter(t *testing.T) {
	t.Parallel()

	h, pool := testReportsHandler(t)
	groupID, accountID := uuid.New(), uuid.New()
	groups := []pgtype.UUID{pg(groupID)}
	active := false
	pool.ExpectQuery("CountReports").
		WithArgs(pg(accountID), true, &active, groups, true, "").
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
	pool.ExpectQuery("ListReports").
		WithArgs(pg(accountID), true, true, &active, groups, "", int64(2147483648), int32(50)).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	req := testReportsRequest(
		reportsURL+"?active=false&archived=true&group_id="+groupID.String()+"&offset=2147483648",
		accountID,
		auth.RoleAdmin,
	)
	rec := httptest.NewRecorder()
	h.List(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	for _, query := range []string{
		"group_id=" + groupID.String() + "&group_id=",
		"group_id=bad&group_id=" + groupID.String(),
		"active=true&active=false", "archived=yes", "group_id=", "q=%00", "q=%ff", "q=%",
	} {
		req := testReportsRequest(
			reportsURL+"?"+query,
			accountID,
			auth.RoleAdmin,
		)
		rec := httptest.NewRecorder()
		h.List(rec, req)
		require.Equal(
			t,
			http.StatusBadRequest,
			rec.Code,
			"%s: %s",
			query,
			rec.Body.String(),
		)
	}
}

func testReportsHandler(
	t *testing.T,
) (*handlers.ReportsHandler, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	t.Cleanup(func() { require.NoError(t, pool.ExpectationsWereMet()) })

	return handlers.NewReportsHandler(
		service.NewReportReader(pool),
		nil,
		nil,
		slog.New(slog.DiscardHandler),
	), pool
}

func testReportsRequest(
	url string,
	accountID uuid.UUID,
	role string,
) *http.Request {
	req := httptest.NewRequest(http.MethodGet, url, http.NoBody)

	return req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{
		AccountID: accountID, Role: role,
	}))
}

// TestDiffVersionQuery проверяет общий контракт фильтров до чтения версий.
func TestDiffVersionQuery(t *testing.T) {
	t.Parallel()

	for name, diff := range map[string]http.HandlerFunc{
		"reports": (&handlers.ReportsHandler{}).DiffVersions,
		"scripts": (&handlers.ScriptsHandler{}).DiffVersions,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, query := range []string{
				"from=1", "to=1", "from=0&to=2", "from=1&to=2147483648",
				"from=1&from=1&to=2", "from=2&to=1&to=1", "from=1&to=2&x=3",
				"from=1&to=2&%ZZ",
			} {
				req := httptest.NewRequest(
					http.MethodGet,
					"/diff?"+query,
					http.NoBody,
				)
				req.SetPathValue(common.PathID, uuid.NewString())

				rec := httptest.NewRecorder()
				diff(rec, req)
				require.Equal(t, http.StatusBadRequest, rec.Code, query)
				require.Contains(t, rec.Body.String(), "invalid_query", query)
			}
		})
	}
}
