package dsl

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strconv"
	"sync"

	"prism/internal/export/layout"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Dashboard описывает самостоятельный дашборд с общим графом данных.
type Dashboard struct {
	SchemaVersion int                 `json:"schema_version"`
	Nodes         []Node              `json:"nodes,omitempty"`
	Panels        []DashboardPanel    `json:"panels"`
	Items         []DashboardItem     `json:"items,omitempty"`
	Tabs          []DashboardTab      `json:"tabs,omitempty"`
	Variables     []DashboardVariable `json:"variables,omitempty"`
}

// DashboardLibraryLink указывает на версию, из которой получен снимок панели.
type DashboardLibraryLink struct {
	ID      string `json:"id"`
	Version int64  `json:"version"`
}

// DashboardPanel задаёт локальный граф и необязательный источник данных панели.
type DashboardPanel struct {
	Actions       []DashboardAction       `json:"actions,omitempty"`
	Title         string                  `json:"title,omitempty"`
	Library       *DashboardLibraryLink   `json:"library,omitempty"`
	ID            string                  `json:"id"`
	Repeat        string                  `json:"repeat,omitempty"`
	Layout        *DashboardLayout        `json:"layout,omitempty"`
	Responsive    DashboardResponsive     `json:"responsive,omitempty"`
	Nodes         []Node                  `json:"nodes,omitempty"`
	Source        *DashboardSource        `json:"source,omitempty"`
	Static        *DashboardStatic        `json:"static,omitempty"`
	Visualization *DashboardVisualization `json:"visualization,omitempty"`
}

// DashboardResponsive хранит индивидуальные настройки панели по устройствам.
type DashboardResponsive map[string]DashboardDeviceLayout

// DashboardDeviceLayout переопределяет представление панели для одного устройства.
type DashboardDeviceLayout struct {
	Layout *DashboardLayout `json:"layout,omitempty"`
	Hidden *bool            `json:"hidden,omitempty"`
	Order  *int             `json:"order,omitempty"`
}

// DashboardLayout задаёт позицию от нуля и размеры панели в ячейках сетки.
type DashboardLayout struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

const (
	dashboardColumns = 12
	conditionalTable = "conditional_table"
	localScope       = "local"
	titleKey         = "title"
	sourceKey        = "source"
	repeatKey        = "repeat"
)

// DashboardVisualization выбирает таблицу, график или показатель по колонкам источника.
type DashboardVisualization struct {
	Kind     string          `json:"kind"`
	X        string          `json:"x,omitempty"`
	Y        string          `json:"y,omitempty"`
	Size     string          `json:"size,omitempty"`
	Value    string          `json:"value,omitempty"`
	State    string          `json:"state,omitempty"`
	Bins     int             `json:"bins,omitzero"`
	Series   []layout.Series `json:"series,omitempty"`
	Warning  *float64        `json:"warning,omitempty"`
	Critical *float64        `json:"critical,omitempty"`
	Min      *float64        `json:"min,omitempty"`
	Max      *float64        `json:"max,omitempty"`
}

// GaugeBounds возвращает границы шкалы с учётом значений по умолчанию.
func (v *DashboardVisualization) GaugeBounds() (float64, float64) {
	lower, upper := 0.0, 100.0
	if v.Min != nil {
		lower = *v.Min
	}

	if v.Max != nil {
		upper = *v.Max
	}

	return lower, upper
}

// DashboardSource выбирает таблицу общего (shared) или собственного (local) графа.
type DashboardSource struct {
	Scope string `json:"scope"`
	Node  string `json:"node"`
	Table string `json:"table"`
}

// DashboardTab объединяет панели и группы вкладки в авторском порядке.
type DashboardTab struct {
	ID    string          `json:"id"`
	Items []DashboardItem `json:"items,omitempty"`
}

// DashboardItem размещает одну панель или группу.
type DashboardItem struct {
	Panel string          `json:"panel,omitempty"`
	Group *DashboardGroup `json:"group,omitempty"`
}

// DashboardGroup хранит порядок панелей и исходное состояние группы.
type DashboardGroup struct {
	ID        string   `json:"id"`
	Repeat    string   `json:"repeat,omitempty"`
	Collapsed bool     `json:"collapsed"`
	Panels    []string `json:"panels"`
}

type dashboardSchemaSet struct {
	root, panel, library *jsonschema.Schema
}

var dashboardSchemas = sync.OnceValue(
	func() dashboardSchemaSet {
		id := schema{typeKey: stringType, patternKey: NodeIDPattern}
		group := objectSchema(schema{
			repeatKey:   id,
			idKey:       id,
			"collapsed": schema{typeKey: booleanType},
			"panels":    schema{typeKey: arrayType, itemsKey: id},
		}, idKey, "panels")
		item := objectSchema(schema{panelKey: id, groupKey: group})

		item["minProperties"] = 1
		item["maxProperties"] = 1

		items := schema{typeKey: arrayType, itemsKey: item}
		tab := objectSchema(schema{idKey: id, itemsKey: items}, idKey)
		nodes := nodesSchema(reportComponents)
		_, root := compileSchema(objectSchema(schema{
			schemaVersionKey: schema{typeKey: integerType, constKey: Version},
			nodesKey:         nodes,
			"panels":         schema{typeKey: arrayType},
			itemsKey:         items,
			"tabs":           schema{typeKey: arrayType, itemsKey: tab},
			"variables": schema{
				typeKey:  arrayType,
				itemsKey: dashboardVariableSchema(id),
			},
		}, schemaVersionKey, "panels"))

		// Отдельная схема сохраняет проверку глубины выражений и диагностику узлов от /nodes.
		source := objectSchema(schema{
			scopeKey: schema{
				typeKey: stringType,
				enumKey: []string{"shared", localScope},
			},
			nodeKey:  id,
			tableKey: schema{typeKey: stringType, minLengthKey: 1},
		}, scopeKey, nodeKey, tableKey)
		visualization := dashboardVisualizationSchema()
		static := objectSchema(schema{
			"kind": schema{
				typeKey: stringType,
				enumKey: []string{
					"text",
					"markdown",
					staticImage,
					staticLink,
					"divider",
				},
			},
			"content": schema{typeKey: stringType, minLengthKey: 1},
			"label":   schema{typeKey: stringType, minLengthKey: 1},
		}, "kind")

		layout := objectSchema(schema{
			"x": schema{
				typeKey:    integerType,
				minimumKey: 0,
				maximumKey: dashboardColumns - 1,
			},
			"y": schema{
				typeKey:    integerType,
				minimumKey: 0,
				maximumKey: 999,
			},
			"w": schema{
				typeKey:    integerType,
				minimumKey: 1,
				maximumKey: dashboardColumns,
			},
			"h": schema{
				typeKey:    integerType,
				minimumKey: 1,
				maximumKey: 100,
			},
		}, "x", "y", "w", "h")
		device := objectSchema(schema{
			"layout": layout,
			"hidden": schema{typeKey: booleanType},
			"order": schema{
				typeKey:    integerType,
				minimumKey: 0,
				maximumKey: 999,
			},
		})
		title := schema{typeKey: stringType}
		_, library := compileSchema(objectSchema(schema{
			titleKey:        title,
			"visualization": visualization,
			"static":        static,
			nodesKey:        nodes,
			sourceKey:       source,
		}))
		_, panel := compileSchema(objectSchema(schema{
			"actions": schema{
				typeKey:  arrayType,
				itemsKey: dashboardActionSchema(id),
			},
			titleKey: title,
			"library": objectSchema(schema{
				idKey: schema{
					typeKey:    stringType,
					patternKey: `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
				},
				"version": schema{typeKey: integerType, minimumKey: 1},
			}, idKey, "version"),
			repeatKey: id,
			"layout":  layout,
			"responsive": objectSchema(schema{
				"desktop": device,
				"tablet":  device,
				"phone":   device,
			}),
			"visualization": visualization,
			"static":        static,
			idKey:           id,
			nodesKey:        nodes,
			sourceKey:       source,
		}, idKey))

		return dashboardSchemaSet{root, panel, library}
	},
)

func dashboardVisualizationSchema() schema {
	const (
		kind          = "kind"
		series        = "series"
		field         = "field"
		minItems      = "minItems"
		maxProperties = "maxProperties"
	)

	column := schema{typeKey: stringType, minLengthKey: 1}
	number := schema{typeKey: numberType}
	thresholdKinds := []string{
		"stat", "kpi", "gauge", "bar_gauge", "sparkline", conditionalTable,
	}
	kinds := append(
		[]string{
			tableKey, "line", "pie", "doughnut", "bar", "area", "combo",
			"scatter", "bubble", "heatmap", "histogram", "boxplot",
			"treemap", "sankey", "waterfall", "pivot",
			"timeline", "gantt", "calendar", "state_history",
			"map", "geo_points", "geo_regions",
			"logs", "json", "events", "service_status",
		},
		thresholdKinds...)
	view := objectSchema(schema{
		kind:    schema{typeKey: stringType, enumKey: kinds},
		"x":     column,
		"y":     column,
		"size":  column,
		"value": column,
		"state": column,
		"bins": schema{
			typeKey:    integerType,
			minimumKey: 1,
			maximumKey: 100,
		},
		series:     schema{typeKey: arrayType, minItems: 1, "maxItems": 20},
		"warning":  number,
		"critical": number,
		"min":      number,
		"max":      number,
	}, kind)

	when := func(rule schema, names ...string) schema {
		return schema{
			"if":   schema{propertiesKey: schema{kind: schema{enumKey: names}}},
			"then": rule,
		}
	}
	withSeries := func(item schema) schema {
		return schema{
			requiredKey:   []string{"x", series},
			maxProperties: 3,
			propertiesKey: schema{series: schema{itemsKey: item}},
		}
	}
	exact := func(fields ...string) schema {
		return schema{requiredKey: fields, maxProperties: len(fields) + 1}
	}
	plain := objectSchema(schema{field: column}, field)
	combo := objectSchema(schema{
		field: column,
		"as":  schema{enumKey: []string{"line", "bar"}},
	}, field, "as")
	forbidden := schema{notKey: schema{}}

	view["allOf"] = []schema{
		when(schema{maxProperties: 1}, tableKey),
		when(
			exact("x", "y"),
			"line",
			"pie",
			"doughnut",
			"scatter",
			"boxplot",
			"waterfall",
		),
		when(exact("x", "y", "size"), "bubble"),
		when(
			exact("x", "y", "value"),
			"heatmap",
			"treemap",
			"sankey",
			"pivot",
			"timeline",
			"gantt",
			"calendar",
			"map",
			"geo_points",
			"logs",
		),
		when(exact("x", "value"), "geo_regions", "events", "service_status"),
		when(exact("value"), "json"),
		when(exact("x", "y", "value", "state"), "state_history"),
		when(exact("y", "bins"), "histogram"),
		when(withSeries(plain), "bar", "area"),
		when(withSeries(combo), "combo"),
		when(schema{
			requiredKey: []string{"y"},
			propertiesKey: schema{
				"x": forbidden, "state": forbidden, series: forbidden,
				"size": forbidden, "value": forbidden, "bins": forbidden,
			},
		}, thresholdKinds...),
	}

	return view
}

func (v *DashboardVisualization) checkThresholds(
	issues []FieldError,
) []FieldError {
	if v == nil {
		return issues
	}

	invalid := func(field, message string) {
		path := jsontext.Pointer("/visualization").AppendToken(field)

		issues = addIssue(issues, path, "invalid_schema", message)
	}

	if v.Kind == conditionalTable && v.Warning == nil && v.Critical == nil {
		invalid(
			"warning",
			"Задайте порог предупреждения или критический порог.",
		)
	}

	if v.Warning != nil && v.Critical != nil && *v.Warning >= *v.Critical {
		invalid(
			"critical",
			"Критический порог должен быть выше порога предупреждения.",
		)
	}

	if v.Kind != "gauge" && v.Kind != "bar_gauge" {
		if v.Min != nil {
			invalid("min", "Минимум доступен только для шкалы.")
		}

		if v.Max != nil {
			invalid("max", "Максимум доступен только для шкалы.")
		}

		return issues
	}

	if lower, upper := v.GaugeBounds(); lower >= upper {
		field := "max"
		if v.Max == nil {
			field = "min"
		}

		invalid(field, "Минимум должен быть меньше максимума.")
	}

	return issues
}

// ValidateLibraryPanel проверяет собственный граф. Общий выход выбирается при вставке.
func ValidateLibraryPanel(raw []byte) (DashboardPanel, ValidationResult) {
	var p DashboardPanel

	if err := json.Unmarshal(
		raw,
		&p,
		json.RejectUnknownMembers(true),
		strictTypes,
	); err != nil {
		return DashboardPanel{}, NewValidationResult(
			[]FieldError{decodeError(err)},
		)
	}

	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return DashboardPanel{}, NewValidationResult(
			[]FieldError{decodeError(err)},
		)
	}

	issues := validateInstance(instance, dashboardSchemas().library)
	if len(issues) > 0 {
		return p, NewValidationResult(issues)
	}

	local := dashboardGraph(p.Nodes, ValidationContext{})

	if p.Static != nil {
		return p, NewValidationResult(p.checkStatic(local.issues))
	}

	issues = p.Visualization.checkThresholds(local.issues)

	if p.Source != nil {
		if p.Source.Scope != localScope {
			issues = addIssue(
				issues,
				"/source/scope",
				"invalid_source",
				"Общий источник задаётся в дашборде.",
			)
		} else {
			issues = local.checkDashboardSource(issues, *p.Source)
		}
	}

	return p, NewValidationResult(issues)
}

// ValidateDashboard проверяет размещение панелей и ссылки без выполнения запросов.
func ValidateDashboard(
	raw []byte,
	ctx ValidationContext,
) (Dashboard, ValidationResult) {
	var d Dashboard

	if err := json.Unmarshal(
		raw,
		&d,
		json.RejectUnknownMembers(true),
		strictTypes,
	); err != nil {
		return Dashboard{}, NewValidationResult([]FieldError{decodeError(err)})
	}

	if issue := checkEnvelope(d.SchemaVersion, nil); issue != nil {
		return Dashboard{}, NewValidationResult([]FieldError{*issue})
	}

	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return Dashboard{}, NewValidationResult([]FieldError{decodeError(err)})
	}

	schemas := dashboardSchemas()
	if issues := validateInstance(instance, schemas.root); len(issues) > 0 {
		return Dashboard{}, NewValidationResult(issues)
	}

	shared := dashboardGraph(d.Nodes, ctx)
	issues := shared.issues

	for i, panel := range d.Panels {
		index := strconv.Itoa(i)
		path := jsontext.Pointer("/panels").AppendToken(index)
		localIssues := validateInstance(
			schemaValue(instance, "panels", index),
			schemas.panel,
		)

		if len(localIssues) == 0 {
			localIssues = panel.graphIssues(&shared, ctx)
			localIssues = panel.Visualization.checkThresholds(localIssues)
			localIssues = panel.checkActions(d, localIssues)
			localIssues = panel.Layout.checkWidth(localIssues, "/layout/w")

			for device, settings := range panel.Responsive {
				localIssues = settings.Layout.checkWidth(
					localIssues,
					jsontext.Pointer("/responsive/"+device+"/layout/w"),
				)
			}
		}

		for _, issue := range localIssues {
			issue.Path = string(path) + issue.Path
			issues = append(issues, issue)
		}
	}

	issues = append(issues, d.layoutIssues()...)
	issues = append(issues, d.variableIssues(&shared)...)

	if len(issues) > 0 {
		return Dashboard{}, NewValidationResult(issues)
	}

	return d, NewValidationResult(nil)
}

func dashboardGraph(nodes []Node, ctx ValidationContext) graph {
	g := validateGraph(nodes, nil, ctx)
	for i, node := range nodes {
		if node.Component == reportOutput {
			g.issues = addIssue(
				g.issues,
				nodePath(i).AppendToken(componentKey),
				"invalid_dashboard_component",
				"Узел отчёта недоступен на дашборде.",
			)
		}
	}

	return g
}

func (p DashboardPanel) graphIssues(
	shared *graph,
	ctx ValidationContext,
) []FieldError {
	local := dashboardGraph(p.Nodes, ctx)
	if p.Static != nil {
		return p.checkStatic(local.issues)
	}

	if p.Source == nil {
		if p.Visualization != nil {
			return addIssue(
				local.issues,
				"/source",
				"required_field",
				"Укажите источник визуализации.",
			)
		}

		return local.issues
	}

	source := shared
	if p.Source.Scope == localScope {
		source = &local
	}

	return source.checkDashboardSource(local.issues, *p.Source)
}

func (g *graph) checkDashboardSource(
	issues []FieldError,
	source DashboardSource,
) []FieldError {
	node, ok := g.indexes[source.Node]
	if !ok {
		return addIssue(
			issues,
			"/source/node",
			"unknown_output_node",
			"Узел не найден.",
		)
	}

	if !slices.ContainsFunc(
		g.outputs[node],
		func(t tableOutput) bool { return t.name == source.Table },
	) {
		return addIssue(
			issues,
			"/source/table",
			"unknown_output_table",
			"Узел не объявляет такую таблицу.",
		)
	}

	return issues
}

func (box *DashboardLayout) checkWidth(
	issues []FieldError,
	path jsontext.Pointer,
) []FieldError {
	if box != nil && box.X+box.W > dashboardColumns {
		return addIssue(
			issues,
			path,
			"invalid_schema",
			"Панель выходит за границу сетки.",
		)
	}

	return issues
}

func (d Dashboard) layoutIssues() []FieldError {
	var issues []FieldError

	panels, tabs, groups := map[string]bool{}, map[string]bool{}, map[string]bool{}
	register := func(ids map[string]bool, id string, path jsontext.Pointer) {
		if ids[id] {
			issues = addIssue(
				issues,
				path.AppendToken(idKey),
				"duplicate_id",
				"Идентификатор уже используется.",
			)
		}

		ids[id] = true
	}

	for i, p := range d.Panels {
		register(
			panels,
			p.ID,
			jsontext.Pointer("/panels").AppendToken(strconv.Itoa(i)),
		)
	}

	placed := map[string]bool{}
	repeatedGroup := map[string]bool{}
	place := func(id string, path jsontext.Pointer) {
		switch {
		case !panels[id]:
			issues = addIssue(
				issues,
				path,
				"unknown_panel",
				"Панель не найдена.",
			)

		case placed[id]:
			issues = addIssue(
				issues,
				path,
				"duplicate_reference",
				"Панель уже размещена.",
			)

		default:
			placed[id] = true
		}
	}
	checkItems := func(items []DashboardItem, parent jsontext.Pointer) {
		for i, item := range items {
			path := parent.AppendToken(itemsKey).AppendToken(strconv.Itoa(i))
			if item.Group == nil {
				place(item.Panel, path.AppendToken(panelKey))

				continue
			}

			path = path.AppendToken(groupKey)
			register(groups, item.Group.ID, path)

			if item.Group.Repeat != "" {
				issues = d.checkRepeat(
					issues,
					path,
					item.Group.Repeat,
					item.Group.Panels,
				)
			}

			for j, id := range item.Group.Panels {
				repeatedGroup[id] = item.Group.Repeat != ""
				place(
					id,
					path.AppendToken("panels").AppendToken(strconv.Itoa(j)),
				)
			}
		}
	}
	checkItems(d.Items, "")

	for i, tab := range d.Tabs {
		path := jsontext.Pointer("/tabs").AppendToken(strconv.Itoa(i))
		register(tabs, tab.ID, path)
		checkItems(tab.Items, path)
	}

	for i, p := range d.Panels {
		path := jsontext.Pointer("/panels").AppendToken(strconv.Itoa(i))
		if p.Repeat != "" {
			if repeatedGroup[p.ID] {
				issues = addIssue(
					issues,
					path.AppendToken(repeatKey),
					"invalid_repeat",
					"Нельзя повторять панель внутри повторяемой группы.",
				)
			} else {
				issues = d.checkRepeat(issues, path, p.Repeat, []string{p.ID})
			}
		}

		if !placed[p.ID] {
			issues = addIssue(
				issues,
				path.AppendToken(idKey),
				"unplaced_panel",
				"Разместите панель на дашборде.",
			)
		}
	}

	return issues
}
