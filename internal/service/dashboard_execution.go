package service

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/dataset"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/render/html"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/store"

	"github.com/google/uuid"
)

const (
	dashboardPanelsField = "panels"
	dashboardPanelError  = "Не удалось получить данные панели."
)

// DashboardPanelResult содержит статику, таблицу, её представление и безопасные сообщения панели.
type DashboardPanelResult struct {
	Actions       []dsl.DashboardAction `json:"actions,omitempty"`
	Static        *dsl.DashboardStatic  `json:"static,omitempty"`
	Visualization *html.Visualization   `json:"visualization,omitempty"`
	Data          *table.Table          `json:"data,omitempty"`
	Error         string                `json:"error,omitempty"`
	Warning       string                `json:"warning,omitempty"`
}

type dashboardGraph struct {
	panels   []dsl.DashboardPanel
	targets  []string
	snap     pipeline.Snapshot
	datasets map[string]datasetRun
}

// Execute получает таблицы сохранённого дашборда без передачи графов зрителю.
func (m *DashboardManager) Execute(
	ctx context.Context,
	id uuid.UUID,
) (map[string]DashboardPanelResult, error) {
	result, err := m.ExecuteFiltered(ctx, id, DashboardQuery{})
	if err != nil {
		return nil, err
	}

	return result.Panels, nil
}

// DashboardResult содержит результаты панелей и только разрешённые варианты выбора.
type DashboardResult struct {
	file           []byte
	recheck        func(*sqlcgen.Queries) error
	ExportPanels   []string                           `json:"export_panels,omitempty"`
	DataPanels     []string                           `json:"data_panels,omitempty"`
	AllowExport    bool                               `json:"allow_export,omitzero"`
	Titles         map[string]string                  `json:"titles,omitempty"`
	Repeat         map[string]string                  `json:"repeat,omitempty"`
	DraftRevision  int64                              `json:"-"`
	Layout         map[string]dsl.DashboardLayout     `json:"layout,omitempty"`
	Responsive     map[string]dsl.DashboardResponsive `json:"responsive,omitempty"`
	Version        int64                              `json:"version,omitzero"`
	Name           string                             `json:"name"`
	Items          []dsl.DashboardItem                `json:"items"`
	Tabs           []dsl.DashboardTab                 `json:"tabs"`
	Filters        []DashboardFilterField             `json:"filters,omitempty"`
	Panels         map[string]DashboardPanelResult    `json:"panels"`
	Options        map[string][]string                `json:"options"`
	OptionWarnings map[string]string                  `json:"option_warnings"`
}

// JSON изолирует несовместимые с JSON значения (например, NaN) в пределах одной панели.
func (r *DashboardResult) JSON() ([]byte, error) {
	durations := json.FormatDurationAsNano(true)

	body, err := jsonv2.Marshal(r, durations)
	if err == nil {
		return body, nil
	}

	for key, panel := range r.Panels {
		if _, panelErr := jsonv2.Marshal(panel, durations); panelErr != nil {
			r.Panels[key] = DashboardPanelResult{Error: dashboardPanelError}
		}
	}

	return jsonv2.Marshal(r, durations)
}

// DashboardRepeat задаёт один вариант для экземпляра панели или группы.
type DashboardRepeat struct {
	ID    string  `json:"id"`
	Value *string `json:"value"`
}

// DashboardQuery задаёт фильтры и панели просмотра. Только при пустом списке можно запросить варианты вместо макета.
type DashboardQuery struct {
	alert       bool
	explore     *DashboardPublication
	export      *DashboardExportRequest
	Repeat      *DashboardRepeat           `json:"repeat,omitempty"`
	Values      map[string]json.RawMessage `json:"values"`
	Panels      []string                   `json:"panels"`
	OptionsOnly bool                       `json:"options_only"`
}

func (q DashboardQuery) layoutOnly() bool {
	return q.Panels != nil && len(q.Panels) == 0 && !q.OptionsOnly
}

// ExecuteFiltered применяет выбор зрителя к таблицам сохранённого дашборда.
func (m *DashboardManager) ExecuteFiltered(
	ctx context.Context,
	id uuid.UUID,
	query DashboardQuery,
) (*DashboardResult, error) {
	result, err := m.executeDashboard(ctx, id, query, false, nil)
	if errors.Is(err, auth.ErrPermissionDenied) {
		return nil, m.AuditDenied(ctx, "dashboard.view")
	}

	return result, err
}

// Preview выполняет сохранённый черновик только для редактора.
func (m *DashboardManager) Preview(
	ctx context.Context,
	id uuid.UUID,
	query DashboardQuery,
) (*DashboardResult, error) {
	const action = "dashboard.preview"

	result, err := m.executeDashboard(ctx, id, query, true, nil)
	if errors.Is(err, auth.ErrPermissionDenied) {
		return nil, m.AuditDenied(ctx, action)
	}

	event := audit.Event{
		ObjectType: dashboardObject,
		Action:     action,
		Result:     audit.ResultFailed,
	}
	if err == nil {
		event.Result = audit.ResultSuccess
		event.ObjectKey = id.String()
	}

	return result, audit.WriteStandalone(ctx, m.pool, m.log, event, err)
}

func (p *dashboardPolicy) apply(
	link *dashboardLink,
	revision int64,
	doc *dsl.Dashboard,
	query *DashboardQuery,
) error {
	if link != nil && revision != link.Version {
		return models.ErrNotFound
	}

	if query.export != nil && revision != query.export.Version {
		return ErrViewRevisionChanged
	}

	if query.explore != nil {
		selected, err := selectedDashboardPanels(doc.Panels, query.Panels)
		if revision != query.explore.Version || err != nil ||
			len(selected) != 1 || selected[0].Source == nil {
			return models.ErrNotFound
		}

		if !query.Repeat.matches(dashboardRepeats(*doc)[selected[0].ID]) {
			return invalidDashboardRepeat()
		}
	}

	if link != nil {
		p.DashboardLinkInput = link.DashboardLinkInput
		if err := p.restrict(doc, query); err != nil {
			return err
		}
	}

	if query.export.snapshot() {
		return selectSnapshot(*doc, query)
	}

	return nil
}

func (m *DashboardManager) executeDashboard(
	ctx context.Context,
	id uuid.UUID,
	query DashboardQuery,
	preview bool,
	link *dashboardLink,
) (*DashboardResult, error) {
	var (
		name     string
		policy   dashboardPolicy
		doc      dsl.Dashboard
		revision int64
		graphs   []dashboardGraph
	)

	isSnapshot := query.export.snapshot()
	results := make(map[string]DashboardPanelResult)

	read := func(q *sqlcgen.Queries, draft bool) (sqlcgen.GetDashboardRow, error) {
		if link != nil {
			return sqlcgen.GetDashboardRow{}, link.check(ctx, q)
		}

		row, err := readDashboard(ctx, q, id, draft)
		if err == nil && query.export != nil && !canExportDashboard(row.Level) {
			return row, auth.ErrPermissionDenied
		}

		return row, err
	}

	planErr := m.datasets.datasetTx(ctx, func(q *sqlcgen.Queries) error {
		row, err := read(q, preview)
		if err != nil {
			return err
		}

		if preview {
			revision = row.Revision
			err = json.Unmarshal(row.Draft, &doc)
		} else {
			var publication sqlcgen.CurrentDashboardGraphRow

			doc, publication, err = publishedDashboard(ctx, q, id)
			revision, name = publication.Version, publication.Name
		}

		if err != nil {
			return err
		}

		if policyErr := policy.apply(
			link,
			revision,
			&doc,
			&query,
		); policyErr != nil {
			return policyErr
		}

		if sourceErr := checkDashboardSources(
			ctx,
			q,
			id,
			doc,
		); sourceErr != nil {
			return sourceErr
		}

		graphs, err = prepareDashboardGraphs(
			ctx,
			q,
			m.datasets.snapshots,
			doc,
			query,
			results,
		)

		return err
	})
	if planErr != nil {
		return nil, planErr
	}

	expires := make(map[string]time.Time)
	for i := range graphs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		graphs[i].execute(ctx, m.datasets, results, expires)
	}

	selectPanels := func() (*DashboardResult, error) {
		if isSnapshot {
			return m.renderSnapshot(ctx, name, doc, query, results)
		}

		return query.selectPanels(
			ctx,
			m.datasets.snapshots.Location,
			doc,
			results,
		)
	}
	result, filterErr := selectPanels()

	var allowExport bool

	recheck := func(q *sqlcgen.Queries) error {
		row, err := read(q, false)
		if err != nil {
			return err
		}

		allowExport = canExportDashboard(row.Level)

		current := row.Revision

		if preview {
			name = row.Name

			if !canWriteDashboard(row.Level, dashboardDraftAction) {
				return auth.ErrPermissionDenied
			}
		} else {
			published, readErr := q.CurrentDashboardVersion(ctx, accessUUID(id))
			if readErr != nil {
				return readErr
			}

			current = published.Version
		}

		if current != revision {
			if link != nil {
				return models.ErrNotFound
			}

			return &models.VersionConflictError{Current: row.Revision}
		}

		if err := checkDashboardSources(ctx, q, id, doc); err != nil {
			return err
		}

		return checkDashboardInputs(ctx, q, graphs)
	}
	if err := m.datasets.datasetTx(ctx, recheck); err != nil {
		return nil, err
	}

	if isSnapshot {
		return checkedSnapshot(result, filterErr, expires, recheck)
	}

	result, err := finishDashboard(
		selectPanels,
		results,
		expires,
		result,
		filterErr,
	)
	if err != nil {
		return nil, err
	}

	if query.export != nil {
		return result, nil
	}

	result.Name, result.Items, result.Tabs = name, doc.Items, doc.Tabs
	if query.alert {
		result.recheck = recheck
	}

	if preview {
		result.DraftRevision = revision
	} else {
		result.Version = revision
		result.AllowExport = allowExport
	}

	if link != nil {
		policy.sanitize(result)
	}

	result.setLayout(doc.Panels, link == nil && !preview && query.layoutOnly())

	return result, nil
}

func checkDashboardInputs(
	ctx context.Context,
	q *sqlcgen.Queries,
	graphs []dashboardGraph,
) error {
	for _, graph := range graphs {
		for _, entry := range graph.snap.Connections {
			if err := checkConnectionStamp(ctx, q, entry); err != nil {
				return err
			}
		}

		for _, run := range graph.datasets {
			if err := run.checkSources(ctx, q); err != nil {
				return err
			}
		}
	}

	return nil
}

func (r *DashboardResult) setLayout(
	panels []dsl.DashboardPanel,
	includeDataPanels bool,
) {
	r.Titles = make(map[string]string)
	r.Repeat = make(map[string]string)
	r.Layout = make(map[string]dsl.DashboardLayout)
	r.Responsive = make(map[string]dsl.DashboardResponsive)

	for _, panel := range panels {
		if r.AllowExport && panel.Source != nil {
			r.ExportPanels = append(r.ExportPanels, panel.ID)
		}

		if includeDataPanels && panel.Source != nil {
			r.DataPanels = append(r.DataPanels, panel.ID)
		}

		if panel.Title != "" {
			r.Titles[panel.ID] = panel.Title
		}

		if panel.Repeat != "" {
			r.Repeat[panel.ID] = panel.Repeat
		}

		if panel.Layout != nil {
			r.Layout[panel.ID] = *panel.Layout
		}

		if len(panel.Responsive) != 0 {
			r.Responsive[panel.ID] = panel.Responsive
		}
	}
}

func selectedDashboardPanels(
	panels []dsl.DashboardPanel,
	ids []string,
) ([]dsl.DashboardPanel, error) {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}

	var selected []dsl.DashboardPanel

	for _, panel := range panels {
		if want[panel.ID] {
			selected = append(selected, panel)
		}
	}

	if len(selected) != len(want) {
		return nil, &auth.ValidationError{
			Field:   dashboardPanelsField,
			Code:    "invalid_panel",
			Message: "Неизвестная панель дашборда.",
		}
	}

	return selected, nil
}

// Повторяем только отбор, если во время расчёта или проверки прав истёк last_success.
func finishDashboard(
	selectPanels func() (*DashboardResult, error),
	results map[string]DashboardPanelResult,
	expires map[string]time.Time,
	result *DashboardResult,
	filterErr error,
) (*DashboardResult, error) {
	for len(expires) > 0 {
		now := time.Now()
		changed := false

		for key, until := range expires {
			if !now.Before(until) {
				results[key] = DashboardPanelResult{Error: dashboardPanelError}
				delete(expires, key)

				changed = true
			}
		}

		if !changed {
			break
		}

		result, filterErr = selectPanels()
	}

	return result, filterErr
}

func (q DashboardQuery) selectPanels(
	ctx context.Context,
	loc *time.Location,
	doc dsl.Dashboard,
	results map[string]DashboardPanelResult,
) (*DashboardResult, error) {
	if q.layoutOnly() {
		return &DashboardResult{
			Filters: dashboardFilterFields(doc.Variables),
		}, nil
	}

	if q.export != nil {
		sheets, err := dashboardSheets(ctx, loc, doc, q, results)
		if err != nil {
			return nil, err
		}

		file, err := renderDashboardExport(
			ctx,
			q.export.Format,
			sheets,
			loc,
		)

		return &DashboardResult{file: file}, err
	}

	return dashboardSelection(ctx, loc, doc, q, results)
}

func dashboardSelection(
	ctx context.Context,
	loc *time.Location,
	doc dsl.Dashboard,
	query DashboardQuery,
	results map[string]DashboardPanelResult,
) (*DashboardResult, error) {
	panels := maps.Clone(results)
	sources := make(map[string]DashboardPanelResult)
	warnings := make(map[string]string)

	for _, v := range doc.Variables {
		if v.Source != nil {
			key := optionTarget(v.ID)

			sources[v.ID] = results[key]

			if warning := results[key].Warning; warning != "" {
				warnings[v.ID] = warning
			}

			delete(panels, key)
		}
	}

	options, err := filterDashboard(doc, query, panels, sources)
	if err != nil {
		return nil, err
	}

	if query.alert {
		return &DashboardResult{Panels: panels}, nil
	}

	for _, panel := range doc.Panels {
		result := panels[panel.ID]
		if result.Data == nil {
			continue
		}

		var view html.VisualizationOptions

		if panel.Visualization != nil {
			view = html.VisualizationOptions(*panel.Visualization)
			if view.Kind == "gauge" || view.Kind == "bar_gauge" {
				minimum, maximum := panel.Visualization.GaugeBounds()

				view.Min, view.Max = &minimum, &maximum
			}
		}

		result.Actions = panel.Actions

		result.Visualization, err = html.RenderVisualization(
			ctx,
			*result.Data,
			view,
			loc,
		)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}

			result = DashboardPanelResult{Error: dashboardPanelError}
		}

		panels[panel.ID] = result
	}

	return &DashboardResult{
		Panels:         panels,
		Options:        options,
		OptionWarnings: warnings,
	}, nil
}

// Префикс вне NodeIDPattern отделяет цели списков от одноимённых панелей.
func optionTarget(id string) string { return "@" + id }

func prepareDashboardGraphs(
	ctx context.Context,
	q *sqlcgen.Queries,
	snapshots store.RunSnapshots,
	doc dsl.Dashboard,
	query DashboardQuery,
	results map[string]DashboardPanelResult,
) ([]dashboardGraph, error) {
	if query.Repeat != nil && query.Panels != nil && len(query.Panels) == 0 {
		return nil, invalidDashboardRepeat()
	}

	if query.layoutOnly() {
		return nil, nil
	}

	if query.OptionsOnly &&
		(query.Panels == nil || len(query.Panels) != 0) {
		return nil, &auth.ValidationError{
			Field:   dashboardPanelsField,
			Code:    "invalid_panel",
			Message: "Для загрузки вариантов передайте пустой список панелей.",
		}
	}

	if query.Panels != nil {
		selected, err := selectedDashboardPanels(doc.Panels, query.Panels)
		if err != nil {
			return nil, err
		}

		doc.Panels = selected
	}

	var (
		shared []dsl.DashboardPanel
		graphs []dashboardGraph
	)

	prepare := func(nodes []dsl.Node, panels []dsl.DashboardPanel) {
		g := dashboardGraph{panels: panels}

		g.snap.DSL.Nodes = nodes

		// Права уже проверены для всего документа. Ошибка подготовки остаётся в этом графе.
		if err := g.prepare(ctx, q, snapshots); err != nil {
			for _, panel := range panels {
				results[panel.ID] = DashboardPanelResult{
					Error: dashboardPanelError,
				}
			}

			return
		}

		graphs = append(graphs, g)
	}

	for _, panel := range doc.Panels {
		switch {
		case panel.Source == nil:
			results[panel.ID] = DashboardPanelResult{Static: panel.Static}
		case panel.Source.Scope == sharedScope:
			shared = append(shared, panel)
		default:
			prepare(panel.Nodes, []dsl.DashboardPanel{panel})
		}
	}

	for _, v := range doc.Variables {
		if v.Source != nil {
			shared = append(
				shared,
				dsl.DashboardPanel{ID: optionTarget(v.ID), Source: v.Source},
			)
		}
	}

	if len(shared) > 0 {
		prepare(doc.Nodes, shared)
	}

	if query.explore != nil {
		query.explore.collectDatasets(graphs)
	}

	return graphs, nil
}

func (g *dashboardGraph) prepare(
	ctx context.Context,
	q *sqlcgen.Queries,
	s store.RunSnapshots,
) error {
	g.snap.RunID = uuid.New()
	g.snap.Location = s.Location

	for _, panel := range g.panels {
		g.targets = append(g.targets, panel.Source.Node)
	}

	needed, err := s.LoadDashboard(ctx, q, &g.snap, g.targets)
	if err != nil {
		return err
	}

	g.datasets = make(map[string]datasetRun, len(needed))
	for _, node := range g.snap.DSL.Nodes {
		if !slices.Contains(needed, node.ID) {
			continue
		}

		var source dataset.Source

		if err := json.Unmarshal(node.Properties, &source); err != nil {
			return err
		}

		root, err := dataset.Resolve(
			source,
			store.ApprovedDatasetResolver(ctx, q),
		)
		if err != nil {
			return err
		}

		run := newDatasetRun(root)
		if err := run.prepare(ctx, q, s, root); err != nil {
			// Отсутствующий вход набора остановит только зависимые узлы.
			continue
		}

		g.datasets[node.ID] = run
	}

	return nil
}

func (g *dashboardGraph) execute(
	ctx context.Context,
	m *DatasetManager,
	results map[string]DashboardPanelResult,
	expires map[string]time.Time,
) {
	inputs := make(map[string]*table.Table, len(g.datasets))
	deadlines := make(map[string]time.Time)

	for id, run := range g.datasets {
		if ctx.Err() != nil {
			break
		}

		value, err := awaitDataset(ctx, m.startDataset(run))
		if err != nil {
			continue
		}

		inputs[id] = value.data
		if !value.staleUntil.IsZero() {
			deadlines[id] = value.staleUntil
		}
	}

	result, err := m.runner.RunDashboardGraph(
		ctx,
		g.snap,
		g.targets,
		inputs,
		m.timeout,
	)

	var nodes map[string]*pipeline.NodeResult

	if err == nil {
		nodes = result.Nodes
	}

	for _, panel := range g.panels {
		var until time.Time

		if len(deadlines) > 0 {
			until = dashboardDeadline(
				g.snap.DSL.Nodes,
				panel.Source.Node,
				deadlines,
			)
			if !until.IsZero() {
				expires[panel.ID] = until
			}
		}

		results[panel.ID] = dashboardPanelResult(
			nodes,
			*panel.Source,
			until,
		)
	}
}

// Предупреждение и срок действия наследуют только зависимые панели.
func dashboardDeadline(
	nodes []dsl.Node,
	id string,
	deadlines map[string]time.Time,
) time.Time {
	if until, ok := deadlines[id]; ok {
		return until
	}

	var until time.Time

	for _, node := range nodes {
		if node.ID != id {
			continue
		}

		for _, parent := range node.Inputs {
			d := dashboardDeadline(nodes, parent, deadlines)
			if !d.IsZero() && (until.IsZero() || d.Before(until)) {
				until = d
			}
		}

		break
	}

	deadlines[id] = until

	return until
}

func dashboardPanelResult(
	nodes map[string]*pipeline.NodeResult,
	source dsl.DashboardSource,
	until time.Time,
) DashboardPanelResult {
	node := nodes[source.Node]
	if node == nil || node.Tables[source.Table] == nil {
		return DashboardPanelResult{Error: dashboardPanelError}
	}

	result := DashboardPanelResult{Data: node.Tables[source.Table]}
	if !until.IsZero() {
		result.Warning = pipeline.DatasetStaleWarning
	}

	return result
}
