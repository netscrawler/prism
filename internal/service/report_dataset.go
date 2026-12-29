package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"regexp"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/dataset"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// DatasetCopy задаёт выделение отчёта и контракт нового черновика.
type DatasetCopy struct {
	Nodes       []string            `json:"nodes"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Outputs     []dsl.DatasetOutput `json:"outputs"`
}

// DatasetExtraction связывает выделение с опубликованным набором.
type DatasetExtraction struct {
	Nodes     []string  `json:"nodes"`
	DatasetID uuid.UUID `json:"dataset_id"`
}

// CopyDataset создаёт личный черновик, не меняя ревизию отчёта.
func (w *ReportWriter) CopyDataset(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input DatasetCopy,
) (uuid.UUID, error) {
	ds := uuid.New()

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		current, err := lockReportMutation(
			ctx,
			q,
			accessUUID(id),
			revision,
			auth.PermReportsWrite,
		)
		if err != nil {
			return err
		}

		if current.Archived {
			return ErrReportArchived
		}

		report, err := dsl.Parse(current.Dsl)
		if err != nil {
			return err
		}

		graph, err := dataset.FromReport(report, input.Nodes, input.Outputs)
		if err != nil {
			return invalidSelection(err)
		}

		raw, err := json.Marshal(graph)
		if err != nil {
			return err
		}

		draft := DatasetDraft{
			Name:        input.Name,
			Description: input.Description,
			Definition:  raw,
		}
		if createErr := draft.create(ctx, q, ds); createErr != nil {
			return createErr
		}

		if report.UsesPeriod {
			if periodErr := checkDatasetPeriod(
				ctx,
				q,
				graph.Nodes,
			); periodErr != nil {
				return periodErr
			}
		}

		err = store.CheckDatasetInputs(ctx, q, accessActor(ctx).Bytes, graph)
		if errors.Is(err, models.ErrNotFound) {
			return invalidDatasetSource()
		}

		if err != nil {
			return err
		}

		return audit.Write(
			ctx,
			q,
			audit.Event{
				Action:     "dataset.create",
				ObjectType: datasetObject,
				ObjectKey:  ds.String(),
				Result:     audit.ResultSuccess,
			},
		)
	})
	if err != nil {
		return uuid.Nil, w.auditFailure(ctx, "dataset.create", id.String(), err)
	}

	return ds, nil
}

func invalidSelection(err error) error {
	return &auth.ValidationError{
		Field:   "nodes",
		Code:    "invalid_selection",
		Message: err.Error(),
	}
}

// ExtractDataset сохраняет замену как новую версию отчёта.
func (w *ReportWriter) ExtractDataset(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input DatasetExtraction,
) (sqlcgen.GetReportRow, error) {
	return w.saveRevision(ctx, id, revision, ReportInput{}, nil, &input)
}

func (input DatasetExtraction) replace(
	ctx context.Context,
	q *sqlcgen.Queries,
	raw []byte,
) ([]byte, error) {
	if input.DatasetID == uuid.Nil {
		return nil, &auth.ValidationError{
			Field:   "dataset_id",
			Code:    "invalid_dataset_id",
			Message: "Укажите набор данных.",
		}
	}

	if err := q.LockDatasetPublications(ctx); err != nil {
		return nil, err
	}

	pub, err := store.DatasetResolver(ctx, q)(input.DatasetID, nil)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, models.ErrNotFound
	}

	if err != nil {
		return nil, err
	}

	graph := pub.Versions[pub.Latest]
	// Сравнение с закрытым графом доступно только его редактору.
	if sourceErr := checkDatasetSources(
		ctx,
		q,
		input.DatasetID,
		graph,
	); sourceErr != nil {
		return nil, sourceErr
	}

	report, err := dsl.Parse(raw)
	if err != nil {
		return nil, err
	}

	if report.UsesPeriod {
		if periodErr := checkDatasetPeriod(
			ctx,
			q,
			graph.Nodes,
		); periodErr != nil {
			return nil, periodErr
		}
	}

	updated, err := dataset.Extract(report, input.Nodes, input.DatasetID, graph)
	if err != nil {
		return nil, invalidSelection(err)
	}

	raw, err = setReportField(raw, "nodes", updated.Nodes)
	if err != nil || len(updated.Parameters) == 0 {
		return raw, err
	}

	return setReportField(raw, "parameters", updated.Parameters)
}

// Набор не получает системные поля периода отчёта.
var reportPeriodField = regexp.MustCompile(`(?i)\bperiod_(from|to)\b`)

var allReportParams = regexp.MustCompile(
	`(?i)(?:\*\s+from\s+"?_params\b|\b_params"?\s*\.\s*\*)`,
)

func checkDatasetPeriod(
	ctx context.Context,
	q *sqlcgen.Queries,
	nodes []dsl.Node,
) error {
	for _, node := range nodes {
		var props struct {
			SQL        string            `json:"sql"`
			Script     string            `json:"script"`
			ScriptName string            `json:"script_name"`
			Params     map[string]string `json:"params"`
		}

		if err := json.Unmarshal(node.Properties, &props); err != nil {
			return invalidDatasetSource()
		}

		if props.ScriptName != "" && node.Component == "xf.lua" {
			script, err := q.LockRunScript(ctx, props.ScriptName)
			if err != nil {
				return err
			}

			props.Script = script
		}

		usesPeriod := reportPeriodField.MatchString(props.Script) ||
			reportPeriodField.MatchString(
				props.SQL,
			) || allReportParams.MatchString(props.SQL)
		for _, expr := range props.Params {
			usesPeriod = usesPeriod || reportPeriodField.MatchString(expr)
		}

		if usesPeriod {
			return &auth.ValidationError{
				Field:   "nodes",
				Code:    "report_period",
				Message: "Набор не получает период отчёта. Замените period_from и period_to явными параметрами.",
			}
		}
	}

	return nil
}
