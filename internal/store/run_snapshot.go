package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/delivery/intent"
	"prism/internal/dsl"
	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/pipeline"
	"prism/internal/runqueue"
	"prism/internal/shareddelivery"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// RunSnapshots создаёт снимки запуска и загружает их зависимости в транзакции.
type RunSnapshots struct {
	Connections *connection.Source
	Secrets     *SecretStore
	Location    *time.Location
}

// RunSnapshotOptions задаёт выбор пользователя и время расчёта периода.
type RunSnapshotOptions struct {
	SampleRuns       map[string]uuid.UUID
	Sample           *runqueue.SourceSample
	Channel          string
	Period           *models.PeriodRequest
	Email            string
	RecipientVersion string
	DeliveryVersion  string
	TelegramChat     *int64
	ExportNodes      []string
	Params           map[string]json.RawMessage
	Base             time.Time
	Draft            bool
	FileOnly         bool
	RequireTarget    bool
	PreviewNode      string
	ViewNode         string
	OptionsParam     string
}

var (
	ErrRunDeliveryChanged     = errors.New("report delivery changed")
	ErrRunDeliveryUnavailable = errors.New("delivery unavailable")
	// ErrRunRequiresParameters означает, что боту недоступен ввод обязательных параметров.
	ErrRunRequiresParameters = errors.New("report requires request parameters")
	// ErrNothingToDeliver означает, что выходы не содержат файлов для отправки в Telegram.
	ErrNothingToDeliver = errors.New("no files to deliver to Telegram")
	// ErrRunTargetRequired означает, что ручному запуску нужен получатель или дашборд.
	ErrRunTargetRequired = errors.New(
		"manual run requires a recipient or dashboard",
	)
)

// RunValidationError содержит ошибки всех полей запроса запуска.
type RunValidationError struct {
	Fields    []dsl.FieldError
	Truncated bool
}

func (*RunValidationError) Error() string { return "invalid run request" }

// Build фиксирует настройки отчёта после проверки прав и перед записью в очередь.
func (s RunSnapshots) Build(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.Report,
	options RunSnapshotOptions,
) ([]byte, error) {
	definition, err := dsl.Parse(row.Dsl)
	if err != nil {
		return nil, fmt.Errorf("read report DSL: %w", err)
	}

	if options.OptionsParam != "" {
		if options.ViewNode != "" ||
			definition.ParameterOptions(options.OptionsParam) == nil {
			return nil, runqueue.ErrInvalidSnapshot
		}

		options.RequireTarget = false
	}

	if options.ViewNode != "" || options.OptionsParam != "" {
		options.FileOnly = true
		options.ExportNodes = nil
		options.PreviewNode = ""
		options.TelegramChat = nil
	}

	if options.Channel == "bot" &&
		params.RequiresRequest(definition.Parameters) {
		return nil, ErrRunRequiresParameters
	}

	issuesByField := runExportIssues(definition.Nodes, options.ExportNodes)

	if options.PreviewNode != "" &&
		!slices.ContainsFunc(definition.Nodes, func(node dsl.Node) bool {
			return node.ID == options.PreviewNode
		}) {
		issuesByField = append(issuesByField, dsl.FieldError{
			Path:    "/node_id",
			Code:    "unknown_node",
			Message: "Узел не найден в графе.",
		})
	}

	period, resolved, filterIssues := s.ResolveFilters(definition, options)

	issuesByField = append(issuesByField, filterIssues...)

	if len(issuesByField) > 0 {
		return nil, &RunValidationError{Fields: issuesByField}
	}

	values, err := json.Marshal(resolved)
	if err != nil {
		return nil, err
	}

	graph := pipeline.Snapshot{
		DSL:          definition,
		ViewNode:     options.ViewNode,
		OptionsParam: options.OptionsParam,
	}
	graph.SelectExports(options.ExportNodes)

	formats := dsl.ReportFormats(graph.DSL.Nodes)
	if options.TelegramChat != nil &&
		!slices.ContainsFunc(formats, func(format layout.Format) bool {
			return format != layout.FormatHTML
		}) {
		return nil, ErrNothingToDeliver
	}

	base := options.Base.In(format.ReportLocation(s.Location))
	snapshot := runqueue.Snapshot{
		ReportID:         uuid.UUID(row.ID.Bytes),
		ReportName:       row.Name,
		Revision:         row.Revision,
		DSL:              row.Dsl,
		TelegramChat:     options.TelegramChat,
		RecipientVersion: options.RecipientVersion,
		FileOnly:         options.FileOnly,
		Channel:          options.Channel,
		RunTime:          base,
		Timezone:         base.Location().String(),
		Period:           period,
		Params:           values,
		ExportNodes:      make([]string, 0),
		PreviewNode:      options.PreviewNode,
		Sample:           options.Sample,
		SampleRuns:       options.SampleRuns,
		ViewNode:         options.ViewNode,
		OptionsParam:     options.OptionsParam,
	}

	if options.Draft {
		// JSONB не сохраняет произвольные числа и экранированный ноль в x-ui.
		snapshot.DraftTitle = strings.ReplaceAll(definition.Title, "\x00", "")
		snapshot.DraftDSL = string(row.Dsl)
		snapshot.DSL = nil
	}

	scope, err := snapshotSourceScope(ctx, q, &snapshot)
	if err != nil {
		return nil, err
	}

	ctx = connection.WithScope(ctx, scope)

	if options.PreviewNode != "" {
		snapshot.ExportNodes = nil

		if depErr := graph.LoadPreviewDependencies(
			ctx,
			s.Connections.ForRun(q),
			runScriptLoader{q},
			options.PreviewNode,
		); depErr != nil {
			return nil, depErr
		}

		return marshalRunSnapshot(ctx, q, snapshot, graph)
	}

	hasHTML := slices.Contains(formats, layout.FormatHTML)
	if loadErr := options.loadRecipients(
		ctx,
		q,
		row,
		&snapshot,
		hasHTML,
	); loadErr != nil {
		return nil, loadErr
	}

	if depErr := graph.LoadDependencies(
		ctx,
		s.Connections.ForRun(q),
		runScriptLoader{q},
	); depErr != nil {
		if errors.Is(depErr, connection.ErrNotFound) {
			return nil, models.ErrNotFound
		}

		return nil, depErr
	}

	if options.OptionsParam != "" {
		snapshot.ExportNodes = nil
	} else {
		for _, node := range graph.DSL.Nodes {
			if node.Component == "snk.report" {
				snapshot.ExportNodes = append(snapshot.ExportNodes, node.ID)
			}
		}
	}

	return marshalRunSnapshot(ctx, q, snapshot, graph)
}

func snapshotSourceScope(
	ctx context.Context,
	q *sqlcgen.Queries,
	snapshot *runqueue.Snapshot,
) (connection.Scope, error) {
	scope := connection.ScopeFrom(ctx)
	if snapshot.PreviewNode != "" {
		snapshot.ReportID = scope.ReportID
		snapshot.DraftID = scope.DraftID

		return scope, nil
	}

	// Правка доступа меняет reports.updated_by_id без смены автора DSL.
	if snapshot.ReportID != uuid.Nil {
		version, err := q.CurrentRunReportVersion(
			ctx,
			pgtype.UUID{Bytes: snapshot.ReportID, Valid: true},
		)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return connection.Scope{}, err
		}

		snapshot.ReportVersion = version.Version
		snapshot.VersionAuthorID = version.AuthorID.Bytes
	}

	if snapshot.DraftDSL != "" {
		snapshot.VersionAuthorID = uuid.Nil
		snapshot.DraftID = scope.DraftID
		scope.ReportID = snapshot.ReportID

		return scope, nil
	}

	return connection.Scope{
		ReportID: snapshot.ReportID,
		ActorID:  snapshot.VersionAuthorID,
	}, nil
}

// ResolveFilters рассчитывает период и типизированные параметры для снимка и кеша.
func (s RunSnapshots) ResolveFilters(
	definition dsl.Report, options RunSnapshotOptions,
) (*models.ResolvedPeriod, params.Snapshot, []dsl.FieldError) {
	period, err := models.ResolvePeriod(
		definition.UsesPeriod,
		models.PeriodName(definition.DefaultPeriod),
		options.Period,
		options.Base.In(format.ReportLocation(s.Location)),
	)
	declarations, raw, source := definition.Parameters, options.Params, params.SourceRequest

	if options.OptionsParam != "" {
		declarations = slices.DeleteFunc(
			slices.Clone(declarations),
			func(decl params.Decl) bool {
				return decl.Name == options.OptionsParam
			},
		)
		raw, source = nil, params.SourceDefault
	}

	resolved, issues := params.Resolve(declarations, raw, source)

	var fields []dsl.FieldError

	if err != nil {
		fields = append(fields, dsl.FieldError{
			Path: "/period", Code: "invalid_period", Message: err.Error(),
		})
	}

	for _, issue := range issues {
		fields = append(fields, dsl.FieldError(issue))
	}

	return period, resolved, fields
}

func connectionStamps(entries []connection.Entry) []runqueue.ConnectionStamp {
	stamps := make([]runqueue.ConnectionStamp, len(entries))
	for i, entry := range entries {
		stamps[i] = runqueue.ConnectionStamp{
			ID:       uuid.UUID(entry.ID.Bytes),
			Revision: entry.Revision,
			Kind:     entry.Kind,
			Name:     entry.Name,
		}
	}

	return stamps
}

func marshalRunSnapshot(
	ctx context.Context,
	q *sqlcgen.Queries,
	snapshot runqueue.Snapshot,
	graph pipeline.Snapshot,
) ([]byte, error) {
	if err := checkRunDatasets(
		ctx,
		q,
		&graph,
		snapshot.PreviewNode,
	); err != nil {
		return nil, err
	}

	snapshot.Scripts = graph.Scripts
	snapshot.Connections = connectionStamps(graph.Connections)
	snapshot.Secrets = make(
		map[string]runqueue.DependencyStamp,
		len(graph.SecretNames),
	)

	for _, entry := range graph.Connections {
		if err := checkRunSource(ctx, q, entry.ID); err != nil {
			return nil, err
		}
	}

	for _, name := range graph.SecretNames {
		row, err := q.LockRunSecret(ctx, name)
		if err != nil {
			return nil, err
		}

		if err := checkRunSource(ctx, q, row.ID); err != nil {
			return nil, err
		}

		snapshot.Secrets[name] = runqueue.DependencyStamp{
			ID:       uuid.UUID(row.ID.Bytes),
			Revision: row.Revision,
		}
	}

	return json.Marshal(snapshot)
}

func checkRunDatasets(
	ctx context.Context,
	q *sqlcgen.Queries,
	graph *pipeline.Snapshot,
	preview string,
) error {
	nodes, err := graph.ReportDatasets(preview)
	if err != nil {
		return err
	}

	graph.DatasetActor = connection.ScopeFrom(ctx).ActorID

	return CheckReportDatasets(
		ctx,
		q,
		graph.DatasetActor,
		nodes,
		graph.DSL.Parameters,
	)
}

func checkRunSource(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
) error {
	actorID := connection.ScopeFrom(ctx).ActorID
	if actorID == uuid.Nil {
		return models.ErrNotFound
	}

	err := checkSourceUse(ctx, q, id, actorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrNotFound
	}

	return err
}

type runScriptLoader struct {
	q *sqlcgen.Queries
}

func (s runScriptLoader) GetByName(
	ctx context.Context,
	name string,
) (string, error) {
	script, err := s.q.LockRunScript(ctx, name)

	return script, translateNoRows(err)
}

// DeliverySummary содержит только данные для подтверждения ручного запуска.
type DeliverySummary struct {
	DisabledCrons       []string           `json:"disabled_crons,omitempty"`
	HiddenDisabledCrons bool               `json:"hidden_disabled_crons,omitempty"`
	Version             string             `json:"delivery_version"`
	Revision            int64              `json:"report_revision"`
	Recipients          []RecipientSummary `json:"recipients"`
}

// RecipientSummary не раскрывает адрес или настройки доставки.
type RecipientSummary struct {
	DeliveryIssue *shareddelivery.DeliveryIssue `json:"delivery_issue,omitempty"`
	Name          string                        `json:"name"`
	Type          models.RecipientType          `json:"type"`
}

// DeliveryVersion рассчитывает версию тем же способом, что и при постановке.
func (s RunSnapshots) DeliveryVersion(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.Report,
) (DeliverySummary, error) {
	var snapshot runqueue.Snapshot

	version, issues, err := manualDelivery(ctx, q, row, &snapshot)
	if err != nil {
		return DeliverySummary{}, err
	}

	result := DeliverySummary{
		Version: version, Revision: row.Revision,
		Recipients: make([]RecipientSummary, len(snapshot.Recipients)),
	}
	for i, r := range snapshot.Recipients {
		result.Recipients[i] = RecipientSummary{
			Name:          r.Name,
			Type:          r.Type,
			DeliveryIssue: issues[snapshot.RecipientIDs[i]],
		}
	}

	slices.SortFunc(
		result.Recipients,
		func(a, b RecipientSummary) int { return cmp.Compare(a.Name, b.Name) },
	)

	principal, _ := auth.PrincipalFrom(ctx)

	crons, err := q.DisabledReportCrons(ctx, sqlcgen.DisabledReportCronsParams{
		ReportID: row.ID,
		Actor:    pgtype.UUID{Bytes: principal.AccountID, Valid: true},
	})
	if err != nil {
		return DeliverySummary{}, err
	}

	for _, cron := range crons {
		if cron.Visible {
			result.DisabledCrons = append(result.DisabledCrons, cron.Name)
		} else {
			result.HiddenDisabledCrons = true
		}
	}

	return result, nil
}

func (options RunSnapshotOptions) loadRecipients(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.Report,
	snapshot *runqueue.Snapshot,
	hasHTML bool,
) error {
	switch {
	case options.Email != "":
		snapshot.Recipients = []models.Recipient{
			runqueue.EmailRecipient(options.Email),
		}

	case options.DeliveryVersion != "":
		version, issues, err := manualDelivery(ctx, q, row, snapshot)
		if err != nil {
			return err
		}

		if version != options.DeliveryVersion {
			return ErrRunDeliveryChanged
		}

		if !hasHTML && len(snapshot.RecipientIDs) > 0 &&
			!slices.ContainsFunc(
				snapshot.RecipientIDs,
				func(id int32) bool { return issues[id] == nil },
			) {
			return ErrRunDeliveryUnavailable
		}

	default:
		if _, err := loadRunRecipients(ctx, q, row, snapshot); err != nil {
			return err
		}
	}

	if options.RequireTarget && len(snapshot.Recipients) == 0 && !hasHTML {
		return ErrRunTargetRequired
	}

	return nil
}

func manualDelivery(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.Report,
	snapshot *runqueue.Snapshot,
) (string, map[int32]*shareddelivery.DeliveryIssue, error) {
	key, err := loadRunRecipients(ctx, q, row, snapshot)
	if err != nil {
		return "", nil, err
	}

	channels, err := q.ActiveDeliveryBots(ctx)
	if err != nil {
		return "", nil, err
	}

	// Бот входит в подтверждение, но после приёма задание привязано только к адресу.
	bots := intent.BotBindings{Telegram: channels.Telegram, Max: channels.MaxID}
	stamps := maps.Clone(snapshot.DestinationStamps)

	for i, r := range snapshot.Recipients {
		if r.Type != models.TelegramRecipient && r.Type != models.MaxRecipient {
			continue
		}

		id := snapshot.RecipientIDs[i]

		stamps[id], err = bots.Stamp(key, id, r)
		if err != nil {
			return "", nil, err
		}
	}

	version, err := intent.Version(key, stamps)
	if err != nil {
		return "", nil, err
	}

	issues, err := shareddelivery.RecipientIssuesForChannels(
		ctx,
		q,
		snapshot.RecipientIDs,
		channels,
	)

	return version, issues, err
}

func loadRunRecipients(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.Report,
	snapshot *runqueue.Snapshot,
) ([]byte, error) {
	switch {
	case snapshot.FileOnly:
		return nil, nil
	case snapshot.TelegramChat != nil:
		snapshot.Recipients = []models.Recipient{
			runqueue.TelegramRecipient(*snapshot.TelegramChat),
		}

		return nil, nil
	}

	if _, err := q.LockRunRecipientsAndChats(ctx, row.ID); err != nil {
		return nil, err
	}

	rows, err := q.ListRecipientsByReportID(
		ctx,
		sqlcgen.ListRecipientsByReportIDParams{ReportID: row.ID},
	)
	if err != nil {
		return nil, err
	}

	key, err := db.DeliveryVersionKey(ctx, q)
	if err != nil {
		return nil, err
	}

	snapshot.DestinationStamps = make(map[int32]string, len(rows))

	snapshot.Recipients = mapRecipientRows(rows)
	for i, recipient := range rows {
		// Старое поле config не участвует в доставке и может содержать учётные данные.
		snapshot.Recipients[i].Config = nil

		stamp, err := (intent.BotBindings{}).Stamp(
			key,
			recipient.RecipientID,
			snapshot.Recipients[i],
		)
		if err != nil {
			return nil, err
		}

		snapshot.DestinationStamps[recipient.RecipientID] = stamp
		snapshot.RecipientIDs = append(
			snapshot.RecipientIDs,
			recipient.RecipientID,
		)

		if recipient.ChatEntityID != nil {
			snapshot.ChatIDs = append(
				snapshot.ChatIDs,
				*recipient.ChatEntityID,
			)
		}
	}

	return key, nil
}

func runExportIssues(nodes []dsl.Node, exports []string) []dsl.FieldError {
	if exports == nil {
		return nil
	}

	path := "/export_nodes"
	if len(exports) == 0 {
		return []dsl.FieldError{
			{
				Path:    path,
				Code:    "invalid_export_nodes",
				Message: "Select at least one output.",
			},
		}
	}

	available := make(map[string]bool)
	for _, node := range nodes {
		if node.Component == "snk.report" {
			available[node.ID] = true
		}
	}

	var fields []dsl.FieldError

	for _, id := range exports {
		if !available[id] {
			fields = append(
				fields,
				dsl.FieldError{
					Path:    path,
					Code:    "invalid_export_nodes",
					Message: fmt.Sprintf("Unknown or repeated output %q.", id),
				},
			)
		}

		delete(available, id)
	}

	return fields
}

func (s RunSnapshots) restore(
	ctx context.Context,
	q *sqlcgen.Queries,
	snapshot runqueue.Snapshot,
	authorID uuid.UUID,
) (runqueue.PreparedRun, error) {
	definition, err := dsl.Parse(snapshot.DSL)
	if err != nil {
		return runqueue.PreparedRun{}, fmt.Errorf(
			"%w: %w",
			runqueue.ErrInvalidSnapshot,
			err,
		)
	}

	if snapshot.OptionsParam != "" &&
		definition.ParameterOptions(snapshot.OptionsParam) == nil {
		return runqueue.PreparedRun{}, runqueue.ErrInvalidSnapshot
	}

	values, err := params.Restore(definition.Parameters, snapshot.Params)
	if err != nil {
		return runqueue.PreparedRun{}, fmt.Errorf(
			"%w: %w",
			runqueue.ErrInvalidSnapshot,
			err,
		)
	}

	location, err := time.LoadLocation(snapshot.Timezone)
	if err != nil {
		return runqueue.PreparedRun{}, fmt.Errorf(
			"%w: %w",
			runqueue.ErrInvalidSnapshot,
			err,
		)
	}

	graph := &pipeline.Snapshot{
		DSL:          definition,
		Draft:        snapshot.DraftDSL != "",
		ViewNode:     snapshot.ViewNode,
		OptionsParam: snapshot.OptionsParam,
		RunTime:      snapshot.RunTime.In(location),
		Location:     location,
		Params:       values,
		Scripts:      snapshot.Scripts,
		Connections:  make([]connection.Entry, 0, len(snapshot.Connections)),
		Secrets: make(
			map[string]collector.SourceSecret,
			len(snapshot.Secrets),
		),
	}
	graph.SelectExports(snapshot.ExportNodes)

	if snapshot.Period != nil {
		graph.Period = pipeline.Period{
			From:   snapshot.Period.From,
			To:     snapshot.Period.To,
			Preset: snapshot.Period.Preset,
		}
	}

	// Пока запуск ждал в очереди, доступ к источнику могли отозвать.
	draft := snapshot.PreviewNode != "" || snapshot.DraftDSL != ""
	scope := connection.Scope{
		ReportID: snapshot.ReportID,
		ActorID:  snapshot.VersionAuthorID,
	}

	if draft {
		scope.ActorID = authorID
		scope.DraftID = snapshot.DraftID
	}

	ctx = connection.WithScope(ctx, scope)

	if err := checkRunDatasets(
		ctx,
		q,
		graph,
		snapshot.PreviewNode,
	); err != nil {
		return runqueue.PreparedRun{}, err
	}

	provider := s.Connections.ForRun(q)
	for _, stamp := range snapshot.Connections {
		if provider == nil {
			return runqueue.PreparedRun{}, runqueue.ErrDependencyChanged
		}

		if draft && connection.IsLocal(stamp.Name) {
			if err := connection.CheckScope(ctx, q, stamp.Name); err != nil {
				if errors.Is(err, connection.ErrNotFound) {
					return runqueue.PreparedRun{}, models.ErrNotFound
				}

				return runqueue.PreparedRun{}, err
			}
		}

		entry, err := provider.Get(ctx, stamp.Kind, stamp.Name)
		switch {
		case errors.Is(err, connection.ErrNotFound):
			return runqueue.PreparedRun{}, runqueue.ErrDependencyChanged
		case err != nil:
			return runqueue.PreparedRun{}, err
		case uuid.UUID(entry.ID.Bytes) != stamp.ID || entry.Revision != stamp.Revision:
			return runqueue.PreparedRun{}, runqueue.ErrDependencyChanged
		}

		if err := checkRunSource(ctx, q, entry.ID); err != nil {
			return runqueue.PreparedRun{}, err
		}

		graph.Connections = append(graph.Connections, entry)
	}

	for _, name := range slices.Sorted(maps.Keys(snapshot.Secrets)) {
		stamp := snapshot.Secrets[name]
		row, err := q.LockRunSecret(ctx, name)

		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return runqueue.PreparedRun{}, runqueue.ErrDependencyChanged
		case err != nil:
			return runqueue.PreparedRun{}, err
		case uuid.UUID(row.ID.Bytes) != stamp.ID || row.Revision != stamp.Revision:
			return runqueue.PreparedRun{}, runqueue.ErrDependencyChanged
		}

		if accessErr := checkRunSource(ctx, q, row.ID); accessErr != nil {
			return runqueue.PreparedRun{}, accessErr
		}

		value, err := s.Secrets.decrypt(name, row.Host, row.Value)
		if err != nil {
			return runqueue.PreparedRun{}, err
		}

		graph.Secrets[name] = collector.SourceSecret{
			Value: value,
			Host:  row.Host,
		}
	}

	inputs, bindErr := bindSampleInputs(ctx, snapshot, graph, authorID)
	if bindErr != nil {
		return runqueue.PreparedRun{}, bindErr
	}

	if inputs != nil {
		snapshot.Sample = nil
	}

	report := &models.Report{
		ID:            snapshot.ReportID,
		Name:          snapshot.ReportName,
		Revision:      snapshot.Revision,
		Title:         definition.Title,
		DSL:           snapshot.DSL,
		DSLUsesPeriod: definition.UsesPeriod,
		Evaluation:    definition.Evaluation,
		Dedup:         definition.Dedup,
		Recipients:    snapshot.Recipients,
		DefaultPeriod: models.PeriodName(definition.DefaultPeriod),
	}

	return runqueue.PreparedRun{
		Report:       report,
		Graph:        graph,
		RecipientIDs: snapshot.RecipientIDs,
		TelegramChat: snapshot.TelegramChat,
		FileOnly:     snapshot.FileOnly,
		PreviewNode:  snapshot.PreviewNode,
		Sample:       snapshot.Sample,
		SampleInputs: inputs,
	}, nil
}

func bindSampleInputs(
	ctx context.Context,
	snapshot runqueue.Snapshot,
	graph *pipeline.Snapshot,
	authorID uuid.UUID,
) (map[string]runqueue.SampleInput, error) {
	if snapshot.SampleRuns == nil {
		return nil, bindSourceSample(snapshot, graph.DSL.Nodes, authorID)
	}

	if snapshot.Sample == nil || snapshot.Sample.Mode != "" ||
		len(snapshot.SampleRuns) == 0 ||
		snapshot.PreviewNode == "" {
		return nil, runqueue.ErrInvalidSnapshot
	}

	// В ключе D07 учитываются только зависимости конкретного источника.
	provider := connection.NewStaticProvider(graph.Connections)
	inputs := make(map[string]runqueue.SampleInput, len(snapshot.SampleRuns))

	for _, node := range graph.DSL.Nodes {
		id, ok := snapshot.SampleRuns[node.ID]
		if !ok {
			continue
		}

		one := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{node}}}
		if err := one.LoadPreviewDependencies(
			ctx,
			provider,
			nil,
			node.ID,
		); err != nil {
			return nil, err
		}

		scope := *snapshot.Sample
		source := snapshot

		source.PreviewNode = node.ID
		source.Sample = &scope
		source.Connections = connectionStamps(one.Connections)
		source.Secrets = make(
			map[string]runqueue.DependencyStamp,
			len(one.SecretNames),
		)

		for _, name := range one.SecretNames {
			source.Secrets[name] = snapshot.Secrets[name]
		}

		if err := bindSourceSample(
			source,
			one.DSL.Nodes,
			authorID,
		); err != nil {
			return nil, err
		}

		inputs[node.ID] = runqueue.SampleInput{RunID: id, Scope: scope}
	}

	if len(inputs) != len(snapshot.SampleRuns) {
		return nil, runqueue.ErrInvalidSnapshot
	}

	return inputs, nil
}

func bindSourceSample(
	snapshot runqueue.Snapshot,
	nodes []dsl.Node,
	authorID uuid.UUID,
) error {
	sample := snapshot.Sample
	if sample == nil {
		return nil
	}

	if snapshot.PreviewNode == "" || len(nodes) != 1 ||
		nodes[0].ID != snapshot.PreviewNode ||
		sample.SessionID == uuid.Nil ||
		sample.DraftID == uuid.Nil {
		return runqueue.ErrInvalidSnapshot
	}

	data, err := json.Marshal([]any{
		snapshot.ReportID,
		snapshot.DraftID,
		nodes[0],
		snapshot.Connections,
		snapshot.Secrets,
		snapshot.Timezone,
		snapshot.Period,
		snapshot.Params,
	})
	if err != nil {
		return err
	}

	sample.AccountID = authorID
	sample.Fingerprint = sha256.Sum256(data)

	return nil
}

// Load проверяет актуальную доступность и восстанавливает принятый снимок в транзакции claim.
func (s RunSnapshots) Load(
	ctx context.Context,
	q *sqlcgen.Queries,
	run sqlcgen.Run,
	authorizeAuthor func(context.Context, *sqlcgen.Queries, sqlcgen.Run, *int64) error,
) (runqueue.PreparedRun, error) {
	var snapshot runqueue.Snapshot

	// В старом снимке period был строкой и не было DSL.
	decodeErr := json.Unmarshal(run.Snapshot, &snapshot)

	err := authorizeAuthor(ctx, q, run, snapshot.TelegramChat)
	if err != nil {
		return runqueue.PreparedRun{}, err
	}

	if snapshot.OptionsParam != "" && run.Kind != string(models.RunKindView) {
		return runqueue.PreparedRun{}, runqueue.ErrInvalidSnapshot
	}

	if run.Kind == string(models.RunKindPreview) {
		if decodeErr != nil || len(snapshot.DSL) == 0 ||
			snapshot.PreviewNode == "" {
			return runqueue.PreparedRun{}, runqueue.ErrInvalidSnapshot
		}

		return s.restore(ctx, q, snapshot, run.AuthorID.Bytes)
	}

	if uuid.UUID(run.ReportID.Bytes) != snapshot.ReportID &&
		(len(snapshot.DSL) > 0 || snapshot.DraftDSL != "") {
		return runqueue.PreparedRun{}, runqueue.ErrInvalidSnapshot
	}

	if snapshot.DraftDSL != "" {
		snapshot.DSL = []byte(snapshot.DraftDSL)

		if decodeErr != nil || run.Kind != string(models.RunKindTest) ||
			!snapshot.FileOnly || snapshot.TelegramChat != nil {
			return runqueue.PreparedRun{}, runqueue.ErrInvalidSnapshot
		}

		if !run.ReportID.Valid {
			return s.restore(ctx, q, snapshot, run.AuthorID.Bytes)
		}
	}

	if run.Kind == string(models.RunKindView) &&
		(decodeErr != nil || len(snapshot.DSL) == 0 || snapshot.PreviewNode != "" ||
			(snapshot.ViewNode == "") == (snapshot.OptionsParam == "") ||
			run.ReportRevision == nil || *run.ReportRevision != snapshot.Revision) {
		return runqueue.PreparedRun{}, runqueue.ErrInvalidSnapshot
	}

	// Архивирование меняет отчёт и строки очереди в этой последовательности.
	// Claim уже держит строку очереди, поэтому читаем отчёт без встречной блокировки.
	active, err := CheckRunReportAccess(ctx, q, run, snapshot.DraftDSL != "")
	if err != nil {
		return runqueue.PreparedRun{}, err
	}

	// Старый снимок без DSL не позволяет проверить автора и состав источников.
	if len(snapshot.DSL) == 0 {
		return runqueue.PreparedRun{}, models.ErrNotFound
	}

	if decodeErr != nil {
		return runqueue.PreparedRun{}, runqueue.ErrInvalidSnapshot
	}

	prepared, err := s.restore(ctx, q, snapshot, run.AuthorID.Bytes)
	if err != nil {
		return runqueue.PreparedRun{}, err
	}

	prepared.Report.Active = active
	prepared.Destinations = snapshot.Destinations()

	return prepared, nil
}
