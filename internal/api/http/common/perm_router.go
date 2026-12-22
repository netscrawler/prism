package common

import (
	"net/http"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

// PermRoute описывает HTTP-маршрут и требуемое разрешение.
type PermRoute struct {
	// Method HTTP-метод маршрута.
	Method string
	// Pattern шаблон пути маршрута.
	Pattern string
	// Perm разрешение, необходимое для вызова маршрута.
	Perm auth.Perm
}

// PermRouter регистрирует HTTP-маршруты с проверкой разрешений.
type PermRouter struct {
	// router маршрутизатор HTTP-запросов.
	router *httplib.Router
	// routes хранит значение routes.
	routes *[]PermRoute
}

// NewPermRouter создаёт маршрутизатор с проверкой разрешений.
func NewPermRouter(r *httplib.Router) *PermRouter {
	return &PermRouter{router: r, routes: &[]PermRoute{}}
}

// Routes возвращает копию зарегистрированных маршрутов.
func (r *PermRouter) Routes() []PermRoute {
	return append([]PermRoute(nil), (*r.routes)...)
}

// Use добавляет промежуточные обработчики к маршрутизатору.
func (r *PermRouter) Use(mw ...httplib.Middleware) { r.router.Use(mw...) }

// Group регистрирует группу маршрутов с общим префиксом.
func (r *PermRouter) Group(prefix string, fn func(*PermRouter)) {
	r.router.Group(prefix, func(child *httplib.Router) {
		fn(&PermRouter{router: child, routes: r.routes})
	})
}

// Handle регистрирует обработчик с требуемым разрешением.
func (r *PermRouter) Handle(
	method httplib.HTTPMethod,
	pattern string,
	perm auth.Perm,
	h http.Handler,
) {
	*r.routes = append(
		*r.routes,
		PermRoute{
			Method:  string(method),
			Pattern: r.router.Prefix() + pattern,
			Perm:    perm,
		},
	)
	r.router.Handle(method, pattern, httplib.Chain(h, RequirePerm(perm)))
}

// HandleFunc регистрирует функцию обработчика с требуемым разрешением.
func (r *PermRouter) HandleFunc(
	method httplib.HTTPMethod,
	pattern string,
	perm auth.Perm,
	h http.HandlerFunc,
) {
	r.Handle(method, pattern, perm, h)
}

// Get регистрирует GET-маршрут с требуемым разрешением.
func (r *PermRouter) Get(pattern string, perm auth.Perm, h http.HandlerFunc) {
	r.HandleFunc(httplib.GET, pattern, perm, h)
}

// Post регистрирует POST-маршрут с требуемым разрешением.
func (r *PermRouter) Post(pattern string, perm auth.Perm, h http.HandlerFunc) {
	r.HandleFunc(httplib.POST, pattern, perm, h)
}

// Put регистрирует PUT-маршрут с требуемым разрешением.
func (r *PermRouter) Put(pattern string, perm auth.Perm, h http.HandlerFunc) {
	r.HandleFunc(httplib.PUT, pattern, perm, h)
}

// Delete регистрирует DELETE-маршрут с требуемым разрешением.
func (r *PermRouter) Delete(
	pattern string,
	perm auth.Perm,
	h http.HandlerFunc,
) {
	r.HandleFunc(httplib.DELETE, pattern, perm, h)
}

// RequirePerm требует заданное разрешение пользователя.
func RequirePerm(perm auth.Perm) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFrom(r.Context())
			if !ok || !auth.HasPerm(p, perm) {
				ErrPermissionDenied.WriteCtx(w, r)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
