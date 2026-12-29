package exploration

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"prism/internal/collector"
	"prism/internal/collector/appmetrica"
	"prism/internal/collector/jira"
	"prism/internal/collector/metabase"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/retry"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

var appIDs = regexp.MustCompile(`^[1-9]\d*(,[1-9]\d*)*$`)

// ValidApplication допускает только штатное чтение с обычными параметрами.
func (req SQLRequest) ValidApplication() bool {
	if req.SQL != "" || req.Schema != "" ||
		strings.TrimSpace(req.Connection) == "" ||
		strings.TrimSpace(req.Table) == "" ||
		strings.ContainsRune(req.Connection, 0) ||
		strings.ContainsRune(req.Table, 0) {
		return false
	}

	for name, value := range req.Params {
		if strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) ||
			strings.ContainsRune(value, 0) ||
			sensitiveParam.MatchString(name) ||
			req.Kind == connection.Jira && strings.EqualFold(name, "jql") {
			return false
		}
	}

	switch req.Kind {
	case connection.Jira:
		return true
	case connection.Metabase:
		return len(req.Table) == 36 && uuid.Validate(req.Table) == nil
	case connection.AppMetrica:
		from, err1 := time.Parse(time.DateOnly, req.Params["date1"])
		to, err2 := time.Parse(time.DateOnly, req.Params["date2"])

		return req.Table == "data" && appIDs.MatchString(req.Params["ids"]) &&
			strings.TrimSpace(req.Params["metrics"]) != "" &&
			err1 == nil && err2 == nil && !from.After(to)

	default:
		return false
	}
}

func (req SQLRequest) readApplication(
	ctx context.Context,
	owner uuid.UUID,
	queries *sqlcgen.Queries,
	sources connection.Provider,
	rows int64,
) (*table.Table, pgtype.UUID, error) {
	if !req.ValidApplication() || connection.IsLocal(req.Connection) {
		return nil, pgtype.UUID{}, connection.ErrNotFound
	}

	entry, err := sources.Get(ctx, req.Kind, req.Connection)
	if err != nil {
		return nil, pgtype.UUID{}, err
	}

	if checkErr := checkSource(
		ctx,
		queries,
		entry.ID,
		pgID(owner),
	); checkErr != nil {
		return nil, pgtype.UUID{}, checkErr
	}

	data, err := req.fetchApplication(ctx, entry, http.DefaultTransport)
	if err != nil {
		return nil, pgtype.UUID{}, err
	}

	if checkErr := checkSource(
		ctx,
		queries,
		entry.ID,
		pgID(owner),
	); checkErr != nil {
		return nil, pgtype.UUID{}, checkErr
	}

	if int64(len(data.Rows)) > rows {
		data.Rows = data.Rows[:rows]
	}

	// Пустой JSON-массив не содержит схемы, а DuckDB требует хотя бы одну колонку.
	if len(data.Columns) == 0 && len(data.Rows) == 0 {
		data.Columns = []table.Column{{Name: "value", Type: table.String}}
	}

	return data, entry.ID, nil
}

func (req SQLRequest) fetchApplication(
	ctx context.Context,
	entry connection.Entry,
	transport http.RoundTripper,
) (*table.Table, error) {
	client := &http.Client{
		Transport:     retry.NewRoundTripper(transport),
		CheckRedirect: httplib.SameHostRedirect,
	}
	source := collector.SourceRequest{
		Connection: entry,
		CardUUID:   req.Table,
		Params:     req.Params,
	}

	switch req.Kind {
	case connection.Jira:
		return jira.NewWithClient(client).FetchSource(ctx, source)
	case connection.Metabase:
		return metabase.NewWithClient(client).FetchSource(ctx, source)
	case connection.AppMetrica:
		source.CardUUID = "https://api.appmetrica.yandex.net/stat/v1/data"

		return appmetrica.NewWithClient(client).FetchSource(ctx, source)

	default:
		return nil, connection.ErrNotFound
	}
}
