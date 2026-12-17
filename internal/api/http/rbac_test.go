package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"support_bot/internal/api/http/authmw"
	"support_bot/internal/api/http/handlers"
	"support_bot/internal/auth"
	"support_bot/internal/lk"
	"support_bot/internal/pkg/httplib"
)

// Матрица «маршрут × роль» захардкожена по ТЗ 4.1, а не читается из кода
// internal/auth: self.manage — все роли, users.manage — только admin.
var routeRoles = map[string]map[string]bool{
	"GET /api/v1/lk/audit":         {auth.RoleAdmin: true},
	"GET /api/v1/lk/system/status": {auth.RoleAdmin: true},
	"GET /api/v1/lk/scripts": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/scripts/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/scripts/{id}/versions": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/scripts/{id}/versions/{version}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/scripts/{id}/diff": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/scripts":               {auth.RoleAdmin: true},
	"PUT /api/v1/lk/scripts/{id}":           {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/scripts/{id}":        {auth.RoleAdmin: true},
	"POST /api/v1/lk/scripts/{id}/rollback": {auth.RoleAdmin: true},
	"GET /api/v1/lk/schema/report": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/lk/dictionaries": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/lk/components": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/lk/reports": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/lk/reports/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/lk/reports/{id}/params/{name}/options": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/lk/reports/{id}/dashboards/{node_id}/live": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/lk/reports/{id}/dashboards/{node_id}/live/{result_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/lk/reports/{id}/dashboards/{node_id}/click": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/lk/reports/{id}/dashboards/{node_id}/versions": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/lk/reports/{id}/dashboards/{node_id}/versions/{run_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/lk/reports": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/reports/{id}/runs": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/lk/reports/{id}/links": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/reports/{id}/links": {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/links/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/runs": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"POST /api/v1/lk/runs/preview": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/runs/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"GET /api/v1/lk/runs/{id}/artifacts/{artifact_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true, auth.RoleViewer: true,
	},
	"PUT /api/v1/lk/reports/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/reports/validate": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/reports/{id}/validate": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/reports/{id}/versions": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/reports/{id}/versions/{version}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/reports/{id}/diff": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/reports/{id}/rollback": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/reports/{id}/archive": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/lk/reports/{id}/restore": {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/reports/{id}":       {auth.RoleAdmin: true},
	"POST /api/v1/lk/reports/{id}/copy": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"PUT /api/v1/lk/reports/{id}/access": {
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
	"POST /api/v1/lk/users/{user_id}/reset-password": {
		auth.RoleAdmin: true,
	},
	"GET /api/v1/lk/ldap-tombstones":         {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/ldap-tombstones/{id}": {auth.RoleAdmin: true},
	"GET /api/v1/lk/ldap-mappings":           {auth.RoleAdmin: true},
	"POST /api/v1/lk/ldap-mappings":          {auth.RoleAdmin: true},
	"GET /api/v1/lk/ldap-mappings/{id}":      {auth.RoleAdmin: true},
	"PUT /api/v1/lk/ldap-mappings/{id}":      {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/ldap-mappings/{id}":   {auth.RoleAdmin: true},
	"POST /api/v1/lk/ldap-mappings/preview":  {auth.RoleAdmin: true},
	"GET /api/v1/lk/connections": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/lk/connections/{connection_id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/connections":                      {auth.RoleAdmin: true},
	"POST /api/v1/lk/connections/test":                 {auth.RoleAdmin: true},
	"POST /api/v1/lk/connections/{connection_id}/test": {auth.RoleAdmin: true},
	"PUT /api/v1/lk/connections/{connection_id}":       {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/connections/{connection_id}":    {auth.RoleAdmin: true},
	"GET /api/v1/lk/secrets": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/secrets/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/secrets":        {auth.RoleAdmin: true},
	"PUT /api/v1/lk/secrets/{id}":    {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/secrets/{id}": {auth.RoleAdmin: true},
	"GET /api/v1/lk/recipients": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/lk/recipients/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/lk/recipients":        {auth.RoleAdmin: true},
	"PUT /api/v1/lk/recipients/{id}":    {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/recipients/{id}": {auth.RoleAdmin: true},
	"GET /api/v1/lk/alert-rules": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"GET /api/v1/lk/alert-rules/{id}": {
		auth.RoleAdmin: true, auth.RoleEditor: true,
	},
	"POST /api/v1/lk/alert-rules":        {auth.RoleAdmin: true},
	"PUT /api/v1/lk/alert-rules/{id}":    {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/alert-rules/{id}": {auth.RoleAdmin: true},
	"GET /api/v1/lk/chats": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/lk/chats/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/lk/chats":        {auth.RoleAdmin: true},
	"PUT /api/v1/lk/chats/{id}":    {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/chats/{id}": {auth.RoleAdmin: true},
	"GET /api/v1/lk/crons": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"GET /api/v1/lk/crons/{id}": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/lk/crons":        {auth.RoleAdmin: true},
	"PUT /api/v1/lk/crons/{id}":    {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/crons/{id}": {auth.RoleAdmin: true},
	"GET /api/v1/lk/users": {
		auth.RoleAdmin: true,
	},
	"POST /api/v1/lk/users": {
		auth.RoleAdmin: true,
	},
	"GET /api/v1/lk/users/{user_id}": {
		auth.RoleAdmin: true,
	},
	"PUT /api/v1/lk/users/{user_id}": {
		auth.RoleAdmin: true,
	},
	"DELETE /api/v1/lk/users/{user_id}": {
		auth.RoleAdmin: true,
	},
	"POST /api/v1/lk/users/{user_id}/unlock": {
		auth.RoleAdmin: true,
	},
	"DELETE /api/v1/lk/users/{user_id}/telegram-link": {
		auth.RoleAdmin: true,
	},
	"DELETE /api/v1/lk/users/{user_id}/sessions": {
		auth.RoleAdmin: true,
	},
	"GET /api/v1/lk/users/{user_id}/tokens": {
		auth.RoleAdmin: true,
	},
	"DELETE /api/v1/lk/users/{user_id}/tokens/{token_id}": {
		auth.RoleAdmin: true,
	},
	"GET /api/v1/lk/groups": {
		auth.RoleAdmin:  true,
		auth.RoleEditor: true,
	},
	"POST /api/v1/lk/groups":              {auth.RoleAdmin: true},
	"GET /api/v1/lk/groups/{group_id}":    {auth.RoleAdmin: true},
	"PUT /api/v1/lk/groups/{group_id}":    {auth.RoleAdmin: true},
	"DELETE /api/v1/lk/groups/{group_id}": {auth.RoleAdmin: true},
}

// matrixRoles перечисляет роли для проверки матрицы доступа.
var matrixRoles = []string{
	auth.RoleAdmin, auth.RoleEditor, auth.RoleViewer,
}

// newServer строит сервер с включённым lk — как в openapi_test.
func newServer() *Server {
	log := slog.New(slog.DiscardHandler)

	return New(
		&Config{MaxBodyBytes: 1024},
		&lk.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log),
		testLK(log),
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

// Маршрут каждой роли отвечает по матрице — основа приёмки A04. Собирается
// минимальный сервер из реестра реального сервера: те же маршруты и права,
// заглушки вместо обработчиков; роль подкладывается в контекст через
// auth.WithPrincipal, Authenticate в проверке не участвует.
func TestRoutes_RoleMatrix(t *testing.T) {
	routes := newServer().PermRoutes()

	mux := http.NewServeMux()
	pr := authmw.NewPermRouter(httplib.NewRouterWithMux(mux))

	for _, rt := range routes {
		pr.Handle(
			httplib.HTTPMethod(rt.Method),
			rt.Pattern,
			rt.Perm,
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			}),
		)
	}

	h := roleStub(mux)

	for _, rt := range routes {
		key := rt.Method + " " + rt.Pattern

		allowed, ok := routeRoles[key]
		if !ok {
			t.Fatalf("%s: нет строки в таблице ожиданий матрицы", key)
		}

		for _, role := range matrixRoles {
			req := httptest.NewRequest(rt.Method, rt.Pattern, http.NoBody)
			req.Header.Set("X-Test-Role", role)

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if allowed[role] && rec.Code == http.StatusForbidden {
				t.Errorf("%s: роли %q отвечено 403", key, role)

				continue
			}

			if !allowed[role] && !deniedWithPermission(rec) {
				t.Errorf(
					"%s: роли %q статус %d, want 403 permission_denied",
					key, role, rec.Code,
				)
			}
		}
	}
}

// roleStub кладёт в контекст Principal с ролью из заголовка X-Test-Role.
func roleStub(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := r.Header.Get("X-Test-Role")

		var grants []string

		if r.Header.Get("X-Test-Manage-Delivery") == "true" {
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
	registerSharedEntityRoutes(
		authmw.NewPermRouter(mux),
		handlers.NewSharedEntitiesHandler(
			nil, 1024, slog.New(slog.DiscardHandler), time.UTC,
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
		req.Header.Set("X-Test-Role", auth.RoleEditor)

		if tc.granted {
			req.Header.Set("X-Test-Manage-Delivery", "true")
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
