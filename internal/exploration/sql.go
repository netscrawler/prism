package exploration

import (
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"
	"prism/internal/pkg/secret"
	"prism/internal/processor/duck"
	"prism/internal/service"

	"github.com/google/uuid"
)

var ErrInvalidSQL = duck.ErrInvalidSQL

// TableData содержит выборку и сведения для проверки доступа к источникам.
type TableData struct {
	Dashboard *service.DashboardPublication
	Table     *table.Table
	Datasets  []sqlcgen.ResolveDatasetVersionParams
	Warning   string
}

type SQLRequest struct {
	TableRequest

	File          io.Reader      `json:"-"`
	Cipher        *secret.Cipher `json:"-"`
	ReadTable     func(context.Context, int64) (TableData, error)
	DatasetParams map[string]json.RawMessage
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
