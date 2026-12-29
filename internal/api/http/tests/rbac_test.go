package tests

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/web"

	"github.com/stretchr/testify/require"
)

const (
	editorDelivery = "editor+manage_delivery"
	editorPublish  = "editor+publish_reports"
)

var deliveryWriteRoles = map[string]bool{
	auth.RoleAdmin: true,
	editorDelivery: true,
}

var explorationRoles = map[string]bool{
	auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
}

// routeRoles задаёт ожидания для защищённых маршрутов по §4.1 ТЗ ЛК.
var routeRoles = map[string]map[string]bool{
	"GET /api/v1/exploration-draft":                                explorationRoles,
	"PUT /api/v1/exploration-draft":                                explorationRoles,
	"GET /api/v1/explorations":                                     explorationRoles,
	"POST /api/v1/explorations":                                    explorationRoles,
	"GET /api/v1/explorations/{exploration_id}":                    explorationRoles,
	"PUT /api/v1/explorations/{exploration_id}":                    explorationRoles,
	"POST /api/v1/explorations/{exploration_id}/copy":              explorationRoles,
	"GET /api/v1/explorations/{exploration_id}/versions":           explorationRoles,
	"GET /api/v1/explorations/{exploration_id}/versions/{version}": explorationRoles,
	"GET /api/v1/explorations/{exploration_id}/access":             explorationRoles,
	"PUT /api/v1/explorations/{exploration_id}/access":             explorationRoles,
	"GET /api/v1/exploration-sql-library":                          explorationRoles,
	"POST /api/v1/exploration-sql-library":                         explorationRoles,
	"GET /api/v1/exploration-history":                              explorationRoles,
	"GET /api/v1/exploration-history/{execution_id}/result":        explorationRoles,
	"POST /api/v1/exploration-sessions":                            explorationRoles,
	"GET /api/v1/exploration-catalog":                              explorationRoles,
	"POST /api/v1/exploration-sessions/{session_id}/resume":        explorationRoles,
	"POST /api/v1/exploration-sessions/{session_id}/sql":           explorationRoles,
	"POST /api/v1/exploration-sessions/{session_id}/execute":       explorationRoles,
	"POST /api/v1/exploration-sessions/{session_id}/files":         explorationRoles,
	"DELETE /api/v1/exploration-sessions/{session_id}":             explorationRoles,

	"GET /api/v1/explorations/{exploration_id}/versions/{version}/comments":  explorationRoles,
	"POST /api/v1/explorations/{exploration_id}/versions/{version}/comments": explorationRoles,

	"GET /api/v1/audit/filter-options":          {auth.RoleAdmin: true},
	"GET /api/v1/audit":                         {auth.RoleAdmin: true},
	"GET /api/v1/system/status":                 {auth.RoleAdmin: true},
	"GET /api/v1/exploration-limits":            {auth.RoleAdmin: true},
	"PUT /api/v1/exploration-limits":            {auth.RoleAdmin: true},
	"GET /api/v1/integrations/{channel}":        {auth.RoleAdmin: true},
	"PUT /api/v1/integrations/{channel}":        {auth.RoleAdmin: true},
	"POST /api/v1/integrations/{channel}/check": {auth.RoleAdmin: true},
	"GET /api/v1/library-panels": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/library-panels": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/library-panels/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"PUT /api/v1/library-panels/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/library-panels/{id}/versions": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/library-panels/{id}/access": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"PUT /api/v1/library-panels/{id}/access": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/dashboards": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/dashboards/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/dashboards/{id}/export": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/dashboards/{id}/view": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/dashboards/{id}/delivery": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"PUT /api/v1/dashboards/{id}/delivery": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"DELETE /api/v1/dashboards/{id}/delivery": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/dashboards/{id}/links": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/dashboards/{id}/links": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"DELETE /api/v1/dashboards/{id}/links/{link_id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/dashboards/{id}/preview": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/dashboards/{id}/publish": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/dashboards/{id}/duplicate": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/dashboards/{id}/versions/{version}/rollback": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/dashboards/{id}/versions": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/dashboards/{id}/versions/{version}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/dashboards/{id}/compare": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/dashboards/{id}/archive": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/dashboards": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/dashboards/{id}/draft": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"PUT /api/v1/dashboards/{id}/draft": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/dashboards/{id}/access": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"PUT /api/v1/dashboards/{id}/access": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/dashboards/{id}/sources/check": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"PUT /api/v1/dashboards/{id}/connections/{connection_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"DELETE /api/v1/dashboards/{id}/connections/{connection_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"PUT /api/v1/dashboards/{id}/datasets/{dataset_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"DELETE /api/v1/dashboards/{id}/datasets/{dataset_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/datasets": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/datasets/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/datasets/{id}/consumers": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/datasets/{id}/query": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/datasets/{id}/results": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/datasets/{id}/results/{result_id}/restore": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/datasets/{id}/refresh": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/datasets/{id}/archive": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"DELETE /api/v1/datasets/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/datasets": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/datasets/{id}/draft": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"PUT /api/v1/datasets/{id}/draft": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/datasets/{id}/publish": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/datasets/{id}/rollback": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/datasets/{id}/source": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/datasets/{id}/versions": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/datasets/{id}/versions/{version}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/datasets/{id}/access": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"PUT /api/v1/datasets/{id}/access": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"PUT /api/v1/datasets/{id}/connections/{connection_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"DELETE /api/v1/datasets/{id}/connections/{connection_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/scripts": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/scripts/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/scripts/{id}/versions": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/scripts/{id}/versions/{version}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/scripts/{id}/diff": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/scripts": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"PUT /api/v1/scripts/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"DELETE /api/v1/scripts/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/scripts/{id}/rollback": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/scripts/{id}/access": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"PUT /api/v1/scripts/{id}/access": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/schema/report": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/editor/lua": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/editor/lua/trial": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/editor/postgres/completions": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/dictionaries": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/components": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/home": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/home/visits": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"PUT /api/v1/home/pin": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/reports": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/reports/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/reports/{id}/view-status": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/reports/{id}/params/{name}/options": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/reports/{id}/outputs/{node_id}/view": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/reports/{id}/outputs/{node_id}/view/{result_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/reports/{id}/dashboards/{node_id}/live": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/reports/{id}/dashboards/{node_id}/live/{result_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/reports/{id}/dashboards/{node_id}/click": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/reports/{id}/dashboards/{node_id}/versions": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/reports/{id}/dashboards/{node_id}/versions/{run_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/reports": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/reports/{id}/delivery-version": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/reports/{id}/runs": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/reports/{id}/links": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/reports/{id}/links": {
		auth.RoleAdmin: true,
		editorPublish:  true,
	},
	"DELETE /api/v1/links/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/runs/filter-options": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/runs": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/runs/test": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/runs/{id}/preview/render": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/runs/preview": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/runs/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/runs/{id}/artifacts/{artifact_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"PUT /api/v1/reports/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/reports/validate": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/reports/{id}/validate": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/reports/{id}/versions": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/reports/{id}/versions/{version}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/reports/{id}/diff": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/reports/{id}/rollback": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/reports/{id}/archive": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/reports/{id}/restore": {auth.RoleAdmin: true},
	"DELETE /api/v1/reports/{id}":       {auth.RoleAdmin: true},
	"POST /api/v1/reports/{id}/datasets": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/reports/{id}/extract-dataset": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/reports/{id}/copy": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/reports/{id}/access": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"PUT /api/v1/reports/{id}/access": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/auth/me": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
		auth.RoleViewer: true,
	},
	"GET /api/v1/auth/sessions": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
		auth.RoleViewer: true,
	},
	"DELETE /api/v1/auth/sessions/{session_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/auth/tokens": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/auth/tokens": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/auth/telegram-link": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"DELETE /api/v1/auth/telegram-link": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"DELETE /api/v1/auth/tokens/{token_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/auth/password": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/users/{user_id}/reset-password": {
		auth.RoleAdmin: true,
	},
	"GET /api/v1/ldap-tombstones":         {auth.RoleAdmin: true},
	"DELETE /api/v1/ldap-tombstones/{id}": {auth.RoleAdmin: true},
	"GET /api/v1/ldap-mappings":           {auth.RoleAdmin: true},
	"POST /api/v1/ldap-mappings":          {auth.RoleAdmin: true},
	"GET /api/v1/ldap-mappings/{id}":      {auth.RoleAdmin: true},
	"PUT /api/v1/ldap-mappings/{id}":      {auth.RoleAdmin: true},
	"DELETE /api/v1/ldap-mappings/{id}":   {auth.RoleAdmin: true},
	"POST /api/v1/ldap-mappings/preview":  {auth.RoleAdmin: true},

	"GET /api/v1/connections/{connection_id}/access": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/secrets/{id}/access": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"PUT /api/v1/connections/{connection_id}/access": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"PUT /api/v1/secrets/{id}/access": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/connections": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/connections/{connection_id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/connections": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/connections/test": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/connections/{connection_id}/test": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"PUT /api/v1/connections/{connection_id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"DELETE /api/v1/connections/draft": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"DELETE /api/v1/connections/{connection_id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/secrets": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/secrets/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/secrets": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"PUT /api/v1/secrets/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"DELETE /api/v1/secrets/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/recipients": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/recipients/{id}/access":  deliveryWriteRoles,
	"PUT /api/v1/recipients/{id}/access":  deliveryWriteRoles,
	"GET /api/v1/chats/{id}/access":       deliveryWriteRoles,
	"PUT /api/v1/chats/{id}/access":       deliveryWriteRoles,
	"GET /api/v1/crons/{id}/access":       deliveryWriteRoles,
	"PUT /api/v1/crons/{id}/access":       deliveryWriteRoles,
	"GET /api/v1/alert-rules/{id}/access": deliveryWriteRoles,
	"PUT /api/v1/alert-rules/{id}/access": deliveryWriteRoles,
	"GET /api/v1/recipients/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/recipients":        deliveryWriteRoles,
	"PUT /api/v1/recipients/{id}":    deliveryWriteRoles,
	"DELETE /api/v1/recipients/{id}": deliveryWriteRoles,
	"GET /api/v1/alert-rules": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/alert-rules/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/alert-rules":        deliveryWriteRoles,
	"PUT /api/v1/alert-rules/{id}":    deliveryWriteRoles,
	"DELETE /api/v1/alert-rules/{id}": deliveryWriteRoles,
	"GET /api/v1/chats": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/chats/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/chats/{id}/topics": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/chats/{id}/topics": deliveryWriteRoles,
	"PUT /api/v1/chats/{id}":         deliveryWriteRoles,
	"DELETE /api/v1/chats/{id}":      deliveryWriteRoles,
	"GET /api/v1/crons": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/crons/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/crons/preview": deliveryWriteRoles,
	"POST /api/v1/crons":         deliveryWriteRoles,
	"PUT /api/v1/crons/{id}":     deliveryWriteRoles,
	"DELETE /api/v1/crons/{id}":  deliveryWriteRoles,
	"GET /api/v1/users": {
		auth.RoleAdmin: true,
	},
	"POST /api/v1/users": {
		auth.RoleAdmin: true,
	},
	"GET /api/v1/users/{user_id}": {
		auth.RoleAdmin: true,
	},
	"PUT /api/v1/users/{user_id}": {
		auth.RoleAdmin: true,
	},
	"DELETE /api/v1/users/{user_id}": {
		auth.RoleAdmin: true,
	},
	"POST /api/v1/users/{user_id}/unlock": {
		auth.RoleAdmin: true,
	},
	"DELETE /api/v1/users/{user_id}/telegram-link": {
		auth.RoleAdmin: true,
	},
	"DELETE /api/v1/users/{user_id}/sessions": {
		auth.RoleAdmin: true,
	},
	"GET /api/v1/users/{user_id}/tokens": {
		auth.RoleAdmin: true,
	},
	"DELETE /api/v1/users/{user_id}/tokens/{token_id}": {
		auth.RoleAdmin: true,
	},
	"GET /api/v1/groups": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/groups":                          {auth.RoleAdmin: true},
	"GET /api/v1/groups/{group_id}/removal-impact": {auth.RoleAdmin: true},
	"GET /api/v1/groups/{group_id}":                {auth.RoleAdmin: true},
	"PUT /api/v1/groups/{group_id}":                {auth.RoleAdmin: true},
	"DELETE /api/v1/groups/{group_id}":             {auth.RoleAdmin: true},
}

// newServer строит сервер с включённым веб-доступом — как в openapi_test.
func newServer() *http2.Server {
	log := slog.New(slog.DiscardHandler)

	return http2.New(
		&http2.Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log),
		testWeb(log),
		log,
	)
}

// Реестр: у каждого маршрута право непустое, известное матрице, и есть
// строка в таблице ожиданий.
func TestPermRegistry(t *testing.T) {
	routes := newServer().PermRoutes()
	if len(routes) == 0 {
		t.Fatal("реестр маршрутов с правом пуст")
	}

	for _, rt := range routes {
		key := rt.Method + " " + rt.Pattern

		if rt.Perm == "" {
			t.Errorf("%s: пустое право", key)
		}

		if !auth.Known(rt.Perm) {
			t.Errorf("%s: право %q неизвестно матрице", key, rt.Perm)
		}

		if _, ok := routeRoles[key]; !ok {
			t.Errorf("%s: нет строки в таблице ожиданий матрицы", key)
		}
	}
}

// TestRoutes_RoleMatrix проверяет каждый маршрут OpenAPI для сценария A04.
// Для вошедших пользователей заглушка проверяет допуск до обработчика,
// а запросы без учётных данных проходят через настоящий сервер.
func TestRoutes_RoleMatrix(t *testing.T) {
	server := newServer()
	router := httplib.NewRouter()
	roleRouter := common.NewPermRouter(router)

	for _, route := range server.PermRoutes() {
		roleRouter.HandleFunc(
			httplib.HTTPMethod(route.Method),
			route.Pattern,
			route.Perm,
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
		)
	}

	publicStatus := map[string]int{
		"POST /api/v1/public/dashboards/{token}/export": http.StatusNotFound,
		"POST /api/v1/public/dashboards/{token}/view":   http.StatusNotFound,
		"GET /api/v1/openapi.yaml":                      http.StatusOK,
		"GET /api/v1/public/report/{token}":             http.StatusNotFound,
		"POST /api/v1/auth/login":                       http.StatusBadRequest,
		"POST /api/v1/auth/logout":                      http.StatusNoContent,
	}
	personas := []struct {
		name  string
		role  string
		grant string
	}{
		{name: auth.RoleAdmin, role: auth.RoleAdmin},
		{name: auth.RoleEditor, role: auth.RoleEditor},
		{name: editorDelivery, role: auth.RoleEditor, grant: "manage_delivery"},
		{name: editorPublish, role: auth.RoleEditor, grant: "publish_reports"},
		{name: auth.RoleViewer, role: auth.RoleViewer},
		{name: "anonymous"},
	}
	operations := documentedRoutes(t)
	require.Len(
		t,
		operations,
		len(routeRoles)+len(publicStatus),
		"строки матрицы A04 должны совпадать с OpenAPI",
	)

	for _, operation := range operations {
		roles, protected := routeRoles[operation]
		public, isPublic := publicStatus[operation]
		require.NotEqual(
			t,
			protected,
			isPublic,
			"операция %s должна иметь одну строку матрицы",
			operation,
		)

		for _, persona := range personas {
			t.Run(operation+"/"+persona.name, func(t *testing.T) {
				request := matrixRequest(t, operation)
				if persona.role != "" {
					principal := auth.Principal{
						Role: persona.role,
						Permissions: auth.EffectivePermissions(
							persona.role,
							[]string{persona.grant},
						),
					}

					request = request.WithContext(
						auth.WithPrincipal(request.Context(), principal),
					)
				}

				handler := server.Router().Mux()
				status, code := public, ""

				switch {
				case protected && persona.role == "":
					status, code = http.StatusUnauthorized, "unauthorized"
				case protected:
					handler = router.Mux()
					status = http.StatusNoContent

					if !roles[persona.role] && !roles[persona.name] {
						status, code = http.StatusForbidden, "permission_denied"
					}
				}

				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, request)
				require.Equal(t, status, rec.Code, rec.Body.String())

				if code != "" {
					require.Contains(t, rec.Body.String(), `"error":"`+code+`"`)
				}
			})
		}
	}
}

var matrixPathParameter = regexp.MustCompile(`\{[^}]+\}`)

// matrixRequest проходит проверку тела и параметров перед аутентификацией.
func matrixRequest(t *testing.T, operation string) *http.Request {
	t.Helper()

	method, pattern, _ := strings.Cut(operation, " ")
	path := matrixPathParameter.ReplaceAllString(
		pattern,
		"00000000-0000-0000-0000-000000000001",
	)
	body := `{}`

	switch operation {
	case "GET /api/v1/public/report/{token}":
		path = strings.ReplaceAll(pattern, "{token}", strings.Repeat("A", 43))
	case "DELETE /api/v1/dashboards/{id}/links/{link_id}",
		"POST /api/v1/explorations/{exploration_id}/copy",
		"DELETE /api/v1/dashboards/{id}/delivery",
		"POST /api/v1/auth/login",
		"POST /api/v1/dashboards/{id}/archive",
		"POST /api/v1/dashboards/{id}/publish",
		"POST /api/v1/dashboards/{id}/duplicate",
		"POST /api/v1/dashboards/{id}/versions/{version}/rollback",
		"PUT /api/v1/dashboards/{id}/connections/{connection_id}",
		"DELETE /api/v1/dashboards/{id}/connections/{connection_id}",
		"PUT /api/v1/dashboards/{id}/datasets/{dataset_id}",
		"DELETE /api/v1/dashboards/{id}/datasets/{dataset_id}",
		"POST /api/v1/datasets/{id}/publish",
		"POST /api/v1/datasets/{id}/refresh",
		"POST /api/v1/datasets/{id}/archive",
		"DELETE /api/v1/datasets/{id}":
		body = ""
	case "POST /api/v1/home/visits":
		body = `{"report_id":"00000000-0000-0000-0000-000000000001"}`
	case "PUT /api/v1/home/pin":
		body = `{"report_id":"00000000-0000-0000-0000-000000000001","pinned":true}`
	case "POST /api/v1/reports/{id}/rollback",
		"POST /api/v1/datasets/{id}/rollback":
		body = `{"version":1}`
	case "POST /api/v1/reports/{id}/copy":
		body = `{"name":"Copy"}`
	case "PUT /api/v1/reports/{id}/access":
		body = `{"group_ids":[]}`
	case "POST /api/v1/reports/{id}/links":
		body = `{"confirm":true,"expires_at":null}`
	case "POST /api/v1/reports/{id}/runs":
		body = `{"mode":"file","report_revision":1}`
	}

	req := httptest.NewRequestWithContext(
		t.Context(),
		method,
		path,
		strings.NewReader(body),
	)
	req.Header.Set(httplib.ContentType, "application/json")
	req.Header.Set(httplib.IdempotencyKey, "a04-test-request")

	return req
}

// TestPostgresA04SessionOnly verifies the authentication method gates at the API boundary.
func TestPostgresA04SessionOnly(t *testing.T) {
	fixture := newWebRunFixture(t, 2)
	_, token := fixture.account(t, auth.RoleAdmin)

	for _, operation := range []string{
		"POST /api/v1/auth/tokens",
		"POST /api/v1/auth/telegram-link",
		"DELETE /api/v1/auth/telegram-link",
		"GET /api/v1/auth/sessions",
		"DELETE /api/v1/auth/sessions/{session_id}",
		"POST /api/v1/auth/password",
		"POST /api/v1/users/{user_id}/reset-password",
		"DELETE /api/v1/users/{user_id}/sessions",
		"DELETE /api/v1/users/{user_id}/telegram-link",
	} {
		t.Run(operation, func(t *testing.T) {
			request := matrixRequest(t, operation)
			request.Header.Set(httplib.Authorization, "Bearer "+token)

			rec := httptest.NewRecorder()
			fixture.mux.ServeHTTP(rec, request)
			require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), `"error":"session_required"`)
		})
	}
}

// roleStub кладёт в контекст Principal с ролью из заголовка X-Test-Role.
func roleStub(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := r.Header.Get(httplib.XTestRole)

		var grants []string

		if r.Header.Get(httplib.XTestManageDelivery) == "true" {
			grants = []string{string(auth.PermManageDelivery)}
		}

		r = r.WithContext(auth.WithPrincipal(
			r.Context(),
			auth.Principal{
				Role:        role,
				Permissions: auth.EffectivePermissions(role, grants),
			},
		))
		next.ServeHTTP(w, r)
	})
}

// deniedWithPermission — ответ 403 с телом {"error":"permission_denied"}.
func deniedWithPermission(rec *httptest.ResponseRecorder) bool {
	var body struct {
		// Error — сведения об ошибке HTTP-ответа.
		Error string `json:"error"`
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		return false
	}

	return rec.Code == http.StatusForbidden && body.Error == "permission_denied"
}

func TestSharedEntityCreateRequiresManageDelivery(t *testing.T) {
	t.Parallel()

	mux := httplib.NewRouter()
	http2.RegisterSharedEntityRoutes(
		common.NewPermRouter(mux),
		handlers.NewSharedEntitiesHandler(
			nil, 1024, slog.New(slog.DiscardHandler), time.UTC, nil,
		),
	)

	for _, tc := range []struct {
		granted bool
		want    int
	}{
		{false, http.StatusForbidden},
		{true, http.StatusBadRequest},
	} {
		req := httptest.NewRequest(http.MethodPost, "/recipients", http.NoBody)
		req.Header.Set(httplib.XTestRole, auth.RoleEditor)

		if tc.granted {
			req.Header.Set(httplib.XTestManageDelivery, "true")
		}

		rec := httptest.NewRecorder()
		roleStub(mux.Mux()).ServeHTTP(rec, req)

		if rec.Code != tc.want {
			t.Fatalf(
				"editor with manage_delivery=%t: got %d, want %d",
				tc.granted,
				rec.Code,
				tc.want,
			)
		}

		if !tc.granted && !deniedWithPermission(rec) {
			t.Fatalf("editor without permission: %s", rec.Body.String())
		}
	}
}
