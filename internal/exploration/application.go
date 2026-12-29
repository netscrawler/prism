package exploration

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"prism/internal/collector"
	"prism/internal/collector/appmetrica"
	"prism/internal/collector/grafana"
	"prism/internal/collector/httpcoll"
	"prism/internal/collector/jira"
	"prism/internal/collector/metabase"
	"prism/internal/collector/prometheus"
	"prism/internal/collector/zabbix"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/retry"
	"prism/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
	case connection.Prometheus:
		return prometheus.ValidQuery(req.Table, req.Params)
	case connection.Grafana:
		return grafana.ValidateQuery(req.Table, req.Params) == nil
	case connection.Zabbix:
		return zabbix.ValidateRequest(req.Table, req.Params) == nil
	case connection.HTTP:
		return validHTTPPath(req.Table)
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

func validHTTPPath(value string) bool {
	path := strings.TrimSuffix(strings.TrimPrefix(value, "/"), "/")

	return value == "/" || path != "." && fs.ValidPath(path) &&
		!strings.ContainsAny(path, "\\:?#%;\r\n\t")
}

func (req SQLRequest) bindSecret(
	ctx context.Context, queries *sqlcgen.Queries, actor pgtype.UUID,
	source *collector.SourceRequest,
) (pgtype.UUID, error) {
	name := source.Connection.HTTPSecretName
	row, err := queries.LockRunSecret(ctx, name)

	if errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, connection.ErrNotFound
	}

	if err != nil {
		return pgtype.UUID{}, err
	}

	if checkErr := checkSource(ctx, queries, row.ID, actor); checkErr != nil {
		return pgtype.UUID{}, checkErr
	}

	if req.Cipher == nil {
		return pgtype.UUID{}, connection.ErrNoSecretsKey
	}

	value, err := req.Cipher.Decrypt(name, row.Host, row.Value)
	if err != nil {
		return pgtype.UUID{}, err
	}

	source.BoundSecret = &collector.SourceSecret{
		Value: secret.String(value),
		Host:  row.Host,
	}
	secret.Register(source.BoundSecret.Value)

	return row.ID, nil
}

func (req SQLRequest) readApplication(
	ctx context.Context,
	owner uuid.UUID,
	queries *sqlcgen.Queries,
	sources connection.Provider,
	rows int64,
) (*table.Table, []pgtype.UUID, error) {
	if !req.ValidApplication() || connection.IsLocal(req.Connection) {
		return nil, nil, connection.ErrNotFound
	}

	entry, err := sources.Get(ctx, req.Kind, req.Connection)
	if err != nil {
		return nil, nil, err
	}

	actor := pgID(owner)
	if checkErr := checkSource(ctx, queries, entry.ID, actor); checkErr != nil {
		return nil, nil, checkErr
	}

	ids := []pgtype.UUID{entry.ID}
	source := collector.SourceRequest{Connection: entry}

	if cfg, ok := entry.Config.(connection.PrometheusConfig); ok &&
		cfg.Grafana != "" {
		source.Grafana, err = sources.Get(ctx, connection.Grafana, cfg.Grafana)
		if err != nil {
			return nil, nil, err
		}

		if checkErr := checkSource(
			ctx,
			queries,
			source.Grafana.ID,
			actor,
		); checkErr != nil {
			return nil, nil, checkErr
		}

		ids = append(ids, source.Grafana.ID)
	}

	if entry.HTTPSecretName != "" {
		id, bindErr := req.bindSecret(ctx, queries, actor, &source)
		if bindErr != nil {
			return nil, nil, bindErr
		}

		ids = append(ids, id)
	}

	data, err := req.fetchApplication(ctx, source, http.DefaultTransport)
	if err != nil {
		return nil, nil, err
	}

	for _, id := range ids {
		if checkErr := checkSource(ctx, queries, id, actor); checkErr != nil {
			return nil, nil, checkErr
		}
	}

	if int64(len(data.Rows)) > rows {
		data.Rows = data.Rows[:rows]
	}

	// Пустой JSON-массив не содержит схемы, а DuckDB требует хотя бы одну колонку.
	if len(data.Columns) == 0 && len(data.Rows) == 0 {
		data.Columns = []table.Column{{Name: "value", Type: table.String}}
	}

	return data, ids, nil
}

func (req SQLRequest) fetchApplication(
	ctx context.Context,
	source collector.SourceRequest,
	transport http.RoundTripper,
) (*table.Table, error) {
	client := &http.Client{
		Transport: retry.NewRoundTripper(transport),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirect not allowed")
		},
	}

	source.Query = req.Table
	source.Params = req.Params

	switch req.Kind {
	case connection.Prometheus:
		return prometheus.NewWithClient(client, slog.Default()).
			FetchSource(ctx, source)

	case connection.Grafana:
		return grafana.NewWithClient(client, slog.Default()).
			FetchSource(ctx, source)

	case connection.Zabbix:
		client.Transport = transport

		return zabbix.NewWithClient(client, slog.Default()).
			FetchSource(ctx, source)

	case connection.HTTP:
		return httpcoll.NewWithClient(client, nil).FetchSource(ctx, source)
	default:
		client.CheckRedirect = httplib.SameHostRedirect
		source.CardUUID = req.Table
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
