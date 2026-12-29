package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"prism/internal/auth"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardDelivery(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)
	_, url := f.dashboardViewer(
		t,
		owner,
		`{"name":"Sales","definition":{"schema_version":2,
"panels":[{"id":"note","static":{"kind":"text","content":"План"}}],"items":[{"panel":"note"}]}}`,
	)
	endpoint := url + "/delivery"
	cron, recipient := uuid.New(), uuid.New()
	_, err := f.pool.Exec(t.Context(), `
		insert into crons (name, cron, public_id, is_active) values ('daily', '0 9 * * *', $1,true)
	`, cron)
	require.NoError(t, err)

	_, err = f.pool.Exec(t.Context(), `
		insert into recipients (name, type, remote_path, public_id) values ('outbox', 'smb', 'reports', $1)
	`, recipient)
	require.NoError(t, err)

	body := fmt.Sprintf(
		`{"cron_id":%q,"recipient_id":%q,"snapshot":{"version":1,"format":"html","theme":"light","device":"desktop"}}`,
		cron,
		recipient,
	)
	read := func() string {
		t.Helper()

		return f.call(
			t,
			owner,
			http.MethodGet,
			endpoint,
			"",
			"",
			200,
		).Body.String()
	}

	require.JSONEq(t, "null", read())
	f.call(t, viewer, http.MethodPut, endpoint, body, "", 403)
	f.call(t, owner, http.MethodPut, endpoint, body, "", 403)

	_, err = f.pool.Exec(
		t.Context(),
		"update delivery_access set owner_id=$1 where id in ($2,$3)",
		ownerID,
		cron,
		recipient,
	)
	require.NoError(t, err)

	f.call(
		t,
		owner,
		http.MethodPut,
		endpoint,
		strings.Replace(body, "html", "csv", 1),
		"",
		422,
	)
	require.JSONEq(t, "null", read())
	f.call(t, owner, http.MethodPut, endpoint, body, "", 204)
	require.JSONEq(t, body, read())
	f.call(t, owner, http.MethodDelete, endpoint, "{}", "", 400)
	f.call(t, owner, http.MethodDelete, endpoint, "", "", 204)
	require.JSONEq(t, "null", read())

	var events []string

	err = f.pool.QueryRow(t.Context(), `select array_agg(action || '/' || result order by action, result)
        from audit_events where action like 'dashboard.delivery.%'`).
		Scan(&events)
	require.NoError(t, err)
	require.ElementsMatch(
		t,
		[]string{
			"dashboard.delivery.set/denied",
			"dashboard.delivery.set/success",
			"dashboard.delivery.delete/success",
		},
		events,
	)
}
