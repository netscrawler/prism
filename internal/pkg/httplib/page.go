package httplib

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"unicode/utf8"
)

// Ограничения страниц задают значения по умолчанию и верхние границы запроса.
const (
	// defaultLimit — число элементов страницы по умолчанию.
	defaultLimit = 50
	// maxLimit — максимальное число элементов страницы.
	maxLimit = 200
	// maxQueryLen — максимальная длина поисковой строки в символах.
	maxQueryLen = 200
)

// ownParams maps ParsePage's own parameters to their error kind.
var ownParams = map[string]string{
	"limit":  "invalid_pagination",
	"offset": "invalid_pagination",
	"q":      "invalid_query",
}

// Page holds validated pagination and free-text search parameters.
type Page struct {
	// Limit — максимальное число элементов страницы.
	Limit int
	// Offset — число пропускаемых элементов.
	Offset int
	// Q — строка текстового поиска.
	Q string
}

// List is the standard paginated list response.
type List[T any] struct {
	// Items — элементы текущей страницы.
	Items []T `json:"items"`
	// Total — общее число элементов списка.
	Total int `json:"total"`
}

// NewList builds a List; nil items become an empty slice so JSON is [] not null.
func NewList[T any](items []T, total int) List[T] {
	if items == nil {
		items = []T{}
	}

	return List[T]{Items: items, Total: total}
}

// ParsePage validates limit, offset and q, and rejects any other query
// parameter not listed in allowedFilters. Filter values are not returned: the
// handler reads them from r.URL.Query().
func ParsePage(r *http.Request, allowedFilters ...string) (Page, *HTTPError) {
	query := r.URL.Query()
	p := Page{Limit: defaultLimit}

	for name, vals := range query {
		kind, own := ownParams[name]
		if !own && !slices.Contains(allowedFilters, name) {
			return Page{}, NewHTTPError(
				http.StatusBadRequest,
				"unknown_filter",
				fmt.Sprintf("unknown query parameter %q", name),
			)
		}

		if own && len(vals) > 1 {
			return Page{}, NewHTTPError(
				http.StatusBadRequest, kind,
				fmt.Sprintf("query parameter %q must not be repeated", name),
			)
		}
	}

	if _, ok := query["limit"]; ok {
		n, err := strconv.Atoi(query.Get("limit"))
		if err != nil || n < 1 || n > maxLimit {
			return Page{}, invalidPagination(
				"limit must be an integer from 1 to 200",
			)
		}

		p.Limit = n
	}

	if _, ok := query["offset"]; ok {
		n, err := strconv.Atoi(query.Get("offset"))
		if err != nil || n < 0 {
			return Page{}, invalidPagination("offset must be an integer >= 0")
		}

		p.Offset = n
	}

	p.Q = query.Get("q")
	if utf8.RuneCountInString(p.Q) > maxQueryLen {
		return Page{}, NewHTTPError(
			http.StatusBadRequest,
			"invalid_query",
			"q must be at most 200 characters",
		)
	}

	return p, nil
}

// invalidPagination создаёт ошибку неверных параметров страницы.
func invalidPagination(msg string) *HTTPError {
	return NewHTTPError(http.StatusBadRequest, "invalid_pagination", msg)
}
