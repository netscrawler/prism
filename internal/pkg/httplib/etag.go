package httplib

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// ETag returns the strong ETag "<typ>:<id>:<rev>" (with quotes) of a resource revision.
func ETag(typ, id string, rev int64) string {
	return fmt.Sprintf(`"%s:%s:%d"`, typ, id, rev)
}

// invalidIfMatch создаёт ошибку неверного заголовка If-Match.
func invalidIfMatch(msg string) *HTTPError {
	return NewHTTPError(http.StatusBadRequest, "invalid_if_match", msg)
}

// ParseIfMatch extracts the revision from a single strong If-Match ETag of
// the resource typ/id. Comparing it with the current revision is up to the
// atomic UPDATE in the database.
func ParseIfMatch(r *http.Request, typ, id string) (int64, *HTTPError) {
	vals := r.Header.Values("If-Match")
	if len(vals) == 0 || (len(vals) == 1 && strings.TrimSpace(vals[0]) == "") {
		return 0, NewHTTPError(
			http.StatusPreconditionRequired,
			"if_match_required",
			"If-Match header is required",
		)
	}

	if len(vals) > 1 {
		return 0, invalidIfMatch("If-Match must contain a single ETag")
	}

	v := strings.TrimSpace(vals[0])
	// Rejects "*", weak (W/"...") and lists ("a", "b" has an inner quote).
	if len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' ||
		strings.Contains(v[1:len(v)-1], `"`) {
		return 0, invalidIfMatch("If-Match must be a single strong quoted ETag")
	}

	v = v[1 : len(v)-1]

	i := strings.LastIndexByte(v, ':')
	if i < 0 || v[:i] != typ+":"+id {
		return 0, invalidIfMatch("If-Match ETag belongs to another resource")
	}

	rev, err := strconv.ParseInt(v[i+1:], 10, 64)
	if err != nil || rev <= 0 {
		return 0, invalidIfMatch("If-Match revision must be a positive integer")
	}

	return rev, nil
}

// VersionConflict is the 409 returned when the revision in If-Match is stale.
func VersionConflict(typ, id string, current int64) *HTTPError {
	e := NewHTTPError(
		http.StatusConflict,
		"version_conflict",
		"resource was modified by another request",
	)

	e.Revision = current
	e.ETag = ETag(typ, id, current)

	return e
}
