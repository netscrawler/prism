package httplib

import (
	"net/http"
	"slices"
)

// HTTPMethod задаёт метод HTTP-маршрута.
type HTTPMethod string

// Методы задают поддерживаемые способы обращения к HTTP-маршруту.
const (
	// GET — чтение ресурса.
	GET HTTPMethod = "GET"
	// POST — создание ресурса или запуск действия.
	POST HTTPMethod = "POST"
	// PUT — полная замена ресурса.
	PUT HTTPMethod = "PUT"
	// PATCH — частичное обновление ресурса.
	PATCH HTTPMethod = "PATCH"
	// DELETE — удаление ресурса.
	DELETE HTTPMethod = "DELETE"
	// HEAD — получение заголовков ресурса.
	HEAD HTTPMethod = "HEAD"
)

// Middleware оборачивает HTTP-обработчик и может использоваться в [Router.Use].
type Middleware func(http.Handler) http.Handler

// Chain wraps h with mw so that mw[0] runs first, then mw[1], ..., then h.
func Chain(h http.Handler, mw ...Middleware) http.Handler {
	for _, m := range slices.Backward(mw) {
		h = m(h)
	}

	return h
}

// Router регистрирует маршруты в общем HTTP-мультиплексоре. Группы [Router.Group]
// наследуют префикс и цепочку middleware на момент создания.
type Router struct {
	// mux — общий HTTP-мультиплексор.
	mux *http.ServeMux
	// prefix — префикс маршрутов группы.
	prefix string
	// middlewares — промежуточные обработчики группы.
	middlewares []Middleware
	// routes — общий список зарегистрированных маршрутов.
	routes *[]Route // shared with groups
}

// Route описывает зарегистрированный путь с префиксом группы; пустой [Route.Method]
// означает обработку запросов с любым HTTP-методом.
type Route struct {
	// Method — HTTP-метод маршрута.
	Method string
	// Pattern — полный шаблон пути маршрута.
	Pattern string
}

// NewRouter создаёт маршрутизатор с новым HTTP-мультиплексором.
func NewRouter() *Router {
	return NewRouterWithMux(http.NewServeMux())
}

// NewRouterWithMux создаёт маршрутизатор поверх переданного HTTP-мультиплексора.
func NewRouterWithMux(mux *http.ServeMux) *Router {
	return &Router{mux: mux, routes: &[]Route{}}
}

// Routes returns a copy of all routes registered on the router and its groups.
func (r *Router) Routes() []Route {
	return append([]Route(nil), *r.routes...)
}

// Mux returns the underlying mux, e.g. to wrap it in global middleware
// (logging/recover/trace) that must also cover unmatched routes.
func (r *Router) Mux() *http.ServeMux {
	return r.mux
}

// Prefix returns the full prefix of the router, group prefixes included.
func (r *Router) Prefix() string {
	return r.prefix
}

// Use appends middlewares applied to every route registered on this router,
// and inherited by any group derived from it, from this point on.
func (r *Router) Use(mw ...Middleware) {
	r.middlewares = append(r.middlewares, mw...)
}

// Group creates a scoped router sharing the same mux, with prefix and
// middleware chain inherited from the parent at the time Group is called.
func (r *Router) Group(prefix string, fn func(r *Router)) {
	child := &Router{
		mux:         r.mux,
		prefix:      r.prefix + prefix,
		middlewares: append([]Middleware(nil), r.middlewares...),
		routes:      r.routes,
	}
	fn(child)
}

// Handle регистрирует маршрут с методом, префиксом группы и её middleware.
func (r *Router) Handle(
	method HTTPMethod,
	pattern string,
	handler http.Handler,
) {
	pattern = r.prefix + pattern
	*r.routes = append(*r.routes, Route{string(method), pattern})

	if method != "" { // empty method registers a pattern matching any method
		pattern = string(method) + " " + pattern
	}

	r.mux.Handle(pattern, Chain(handler, r.middlewares...))
}

// HandleFunc регистрирует функцию обработки HTTP-маршрута.
func (r *Router) HandleFunc(
	method HTTPMethod,
	pattern string,
	handler http.HandlerFunc,
) {
	r.Handle(method, pattern, handler)
}

// Get регистрирует обработчик GET-запроса.
func (r *Router) Get(pattern string, handler http.HandlerFunc) {
	r.HandleFunc(GET, pattern, handler)
}

// Post регистрирует обработчик POST-запроса.
func (r *Router) Post(pattern string, handler http.HandlerFunc) {
	r.HandleFunc(POST, pattern, handler)
}

// Put регистрирует обработчик PUT-запроса.
func (r *Router) Put(pattern string, handler http.HandlerFunc) {
	r.HandleFunc(PUT, pattern, handler)
}

// Patch регистрирует обработчик PATCH-запроса.
func (r *Router) Patch(pattern string, handler http.HandlerFunc) {
	r.HandleFunc(PATCH, pattern, handler)
}

// Delete регистрирует обработчик DELETE-запроса.
func (r *Router) Delete(pattern string, handler http.HandlerFunc) {
	r.HandleFunc(DELETE, pattern, handler)
}

// Head регистрирует обработчик HEAD-запроса.
func (r *Router) Head(pattern string, handler http.HandlerFunc) {
	r.HandleFunc(HEAD, pattern, handler)
}
