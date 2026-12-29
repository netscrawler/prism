package exploration

import (
	"regexp"
	"strings"

	"prism/internal/connection"
	"prism/internal/processor/duck"

	"github.com/google/uuid"
)

var ErrInvalidSQL = duck.ErrInvalidSQL

type SQLRequest struct {
	TableRequest

	ExplorationID *uuid.UUID
	SQL           string
	Params        map[string]string
}

var paramName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func (req SQLRequest) ValidSQL() bool {
	if strings.TrimSpace(req.SQL) == "" || strings.ContainsRune(req.SQL, 0) ||
		strings.ContainsRune(req.Connection, 0) {
		return false
	}

	for k, v := range req.Params {
		if !paramName.MatchString(k) || strings.ContainsRune(v, 0) {
			return false
		}
	}

	return req.Kind == connection.Postgres &&
		strings.TrimSpace(req.Connection) != "" ||
		req.Kind == "duckdb" && req.Connection == ""
}
