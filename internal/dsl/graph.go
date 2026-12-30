package dsl

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"

	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/params"
)

const (
	regexReplaceComponent = "xf.regex"
	regexExtractComponent = "xf.regex.extract"
	regexMatchComponent   = "xf.regex.match"
	formatComponent       = "xf.format"
	bucketComponent       = "xf.num.bucketize"
)

type tableOutput struct {
	name    string
	path    jsontext.Pointer
	columns []table.Column
}

type graph struct {
	nodes       []Node
	definitions []component.Def
	indexes     map[string]int
	outputs     [][]tableOutput
	inputs      [][]int
	tables      [][]string
	issues      []FieldError
}

func validateGraph(
	nodes []Node, parameters []params.Decl, ctx ValidationContext,
) graph {
	g := graph{
		nodes:       nodes,
		definitions: make([]component.Def, len(nodes)),
		indexes:     make(map[string]int, len(nodes)),
		outputs:     make([][]tableOutput, len(nodes)),
		inputs:      make([][]int, len(nodes)),
		tables:      make([][]string, len(nodes)),
	}

	for index, node := range nodes {
		g.indexNode(index, node)
	}

	for index, node := range nodes {
		g.linkNode(index, node, nodePath(index))
	}

	g.checkCycle()

	if len(g.issues) == 0 {
		for index, node := range nodes {
			g.checkComponent(index, node, ctx)
		}

		g.checkOptionSources(parameters, ctx.branch)
	}

	if len(g.issues) == 0 {
		g.checkDashboardFilters(parameters)
	}

	return g
}

func (g *graph) checkOptionSources(parameters []params.Decl, branch bool) {
	for index, param := range parameters {
		source := param.OptionsFrom
		if source == nil {
			continue
		}

		path := jsontext.Pointer("/parameters").
			AppendToken(strconv.Itoa(index)).
			AppendToken("options_from")
		node, exists := g.indexes[source.Node]

		if branch && !exists {
			continue
		}

		if !exists || len(g.outputs[node]) == 0 {
			g.issues = addIssue(g.issues, path.AppendToken("node"),
				"invalid_options_node", "Укажите узел с выходной таблицей.")

			continue
		}

		outputs := g.outputs[node]
		switch {
		case source.Table == "" && len(outputs) > 1:
			g.issues = addIssue(g.issues, path.AppendToken("table"),
				"required_field", "Укажите имя выходной таблицы узла.")

		case source.Table != "" && !slices.ContainsFunc(outputs, func(output tableOutput) bool {
			return output.name == source.Table
		}):
			g.issues = addIssue(g.issues, path.AppendToken("table"),
				"unknown_options_table", "У узла нет такой выходной таблицы.")
		}
	}
}

func nodePath(index int) jsontext.Pointer {
	return jsontext.Pointer("/nodes").AppendToken(strconv.Itoa(index))
}

func (g *graph) indexNode(index int, node Node) {
	path := nodePath(index)
	if _, exists := g.indexes[node.ID]; exists {
		g.issues = addIssue(
			g.issues,
			path.AppendToken("id"),
			"duplicate_node_id",
			"ID узла уже используется.",
		)
	} else {
		g.indexes[node.ID] = index
	}

	def, _ := component.Lookup(node.Component)

	g.definitions[index] = def

	output := tableOutput{
		name: node.EffectiveOutput(),
		path: path.AppendToken(outputKey),
	}
	if def.Outputs == 1 || node.Output != "" {
		g.checkTableName(output)
	}

	switch {
	case def.Outputs == 1:
		g.outputs[index] = []tableOutput{output}
	case def.Outputs < 0:
		g.outputs[index] = g.declaredOutputs(
			node,
			path.AppendToken(propertiesKey),
		)
	}
}

func (g *graph) declaredOutputs(
	node Node,
	properties jsontext.Pointer,
) []tableOutput {
	var props struct {
		Outputs []struct {
			Name    string         `json:"name"`
			Columns []table.Column `json:"columns"`
		} `json:"outputs"`
	}

	if err := json.Unmarshal(node.Properties, &props); err != nil {
		g.issues = addIssue(
			g.issues,
			properties,
			"invalid_schema",
			"Некорректное объявление таблиц.",
		)

		return nil
	}

	if props.Outputs == nil {
		return nil
	}

	outputs := make([]tableOutput, 0, len(props.Outputs))
	outputPath := properties.AppendToken("outputs")
	seen := make(map[string]bool, len(props.Outputs))

	for index, declared := range props.Outputs {
		output := tableOutput{
			name:    declared.Name,
			columns: declared.Columns,
			path: outputPath.AppendToken(strconv.Itoa(index)).
				AppendToken("name"),
		}
		g.checkTableName(output)

		if seen[output.name] {
			g.issues = addIssue(
				g.issues,
				output.path,
				"table_name_conflict",
				"Узел уже объявляет таблицу с таким именем.",
			)

			continue
		}

		seen[output.name] = true
		outputs = append(outputs, output)
	}

	return outputs
}

func (g *graph) checkTableName(output tableOutput) {
	if params.IsSQLTableName(output.name) {
		g.issues = addIssue(
			g.issues,
			output.path,
			"reserved_table_name",
			"Имя таблицы _params зарезервировано.",
		)
	}
}

func (g *graph) linkNode(index int, node Node, path jsontext.Pointer) {
	first := make(map[string]jsontext.Pointer)
	inputsPath := path.AppendToken(inputsKey)

	for position, id := range node.Inputs {
		inputPath := inputsPath.AppendToken(strconv.Itoa(position))
		input, ok := g.indexes[id]

		switch {
		case !ok:
			g.issues = addIssue(
				g.issues,
				inputPath,
				"unknown_input",
				"Указанный узел не существует.",
			)

		case g.definitions[input].Kind == component.Sink:
			g.issues = addIssue(
				g.issues,
				inputPath,
				"sink_as_input",
				"Узел выхода нельзя использовать как вход.",
			)

		default:
			g.inputs[index] = append(g.inputs[index], input)
			for _, output := range g.outputs[input] {
				if existing, seen := first[output.name]; seen {
					g.addTableConflict(existing, output.path)
				} else {
					first[output.name] = output.path
					g.tables[index] = append(g.tables[index], output.name)
				}
			}
		}
	}
}

func (g *graph) addTableConflict(first, duplicate jsontext.Pointer) {
	const (
		code    = "table_name_conflict"
		message = "Несколько таблиц с этим именем поступают на один узел."
	)

	g.issues = addIssue(g.issues, first, code, message)
	g.issues = addIssue(g.issues, duplicate, code, message)
}

func (g *graph) checkCycle() {
	dependents := make([][]int, len(g.nodes))
	remaining := make([]int, len(g.nodes))
	ready := make([]int, 0, len(g.nodes))

	for index, inputs := range g.inputs {
		remaining[index] = len(inputs)
		if len(inputs) == 0 {
			ready = append(ready, index)
		}

		for _, input := range inputs {
			dependents[input] = append(dependents[input], index)
		}
	}

	for head := 0; head < len(ready); head++ {
		for _, next := range dependents[ready[head]] {
			remaining[next]--
			if remaining[next] == 0 {
				ready = append(ready, next)
			}
		}
	}

	if len(ready) == len(g.nodes) {
		return
	}

	// Оставшиеся узлы могут зависеть от цикла. Идём по оставшимся входам до узла самого цикла.
	index := slices.IndexFunc(
		remaining,
		func(count int) bool { return count > 0 },
	)
	seen := make([]bool, len(g.nodes))

	for !seen[index] {
		seen[index] = true

		input := slices.IndexFunc(
			g.inputs[index],
			func(input int) bool { return remaining[input] > 0 },
		)

		index = g.inputs[index][input]
	}

	g.issues = addIssue(
		g.issues,
		nodePath(index).AppendToken(inputsKey),
		"cycle",
		"В графе есть цикл.",
	)
}

type transformProperties struct {
	Low           jsontext.Value      `json:"low"`
	High          jsontext.Value      `json:"high"`
	Buckets       *float64            `json:"buckets"`
	Bounds        *string             `json:"bounds"`
	Labels        *string             `json:"labels"`
	Base          jsontext.Value      `json:"base"`
	Exponent      jsontext.Value      `json:"exponent"`
	Table         string              `json:"table"`
	Column        string              `json:"column"`
	Suffix        string              `json:"suffix"`
	GroupIndex    float64             `json:"group_index"`
	GroupNames    string              `json:"group_names"`
	Pattern       string              `json:"pattern"`
	Replacement   string              `json:"replacement"`
	Separator     string              `json:"separator"`
	StartColumn   string              `json:"start_column"`
	EndColumn     string              `json:"end_column"`
	LeftColumn    string              `json:"left_column"`
	RightColumn   string              `json:"right_column"`
	Timezone      string              `json:"timezone"`
	TimeColumn    string              `json:"time_column"`
	SessionColumn string              `json:"session_column"`
	SeqColumn     string              `json:"seq_column"`
	GroupBy       []string            `json:"group_by"`
	OutputColumns string              `json:"output_columns"`
	OutputColumn  string              `json:"output_column"`
	Fields        []string            `json:"fields"`
	Mapping       []map[string]string `json:"mapping"`
	Casts         []map[string]string `json:"casts"`
	TargetType    string              `json:"target_type"`
	Rounding      string              `json:"rounding"`
}

func (g *graph) checkComponent(index int, node Node, ctx ValidationContext) {
	def := g.definitions[index]
	path := nodePath(index)

	if ctx.ConnectionKinds != nil {
		if issue := connectionIssue(
			node,
			def.Connection,
			ctx.ConnectionKinds,
		); issue != nil {
			issue.Path = string(path) + issue.Path
			g.issues = append(g.issues, *issue)
		}
	}

	switch node.Component {
	case "xf.join", "xf.join.cross", "xf.lookup", "xf.semi", "xf.anti":
		g.checkJoin(index, path.AppendToken(propertiesKey))

	case "xf.union", "xf.unionall", "xf.intersect", "xf.except":
		g.checkSetTables(index, path.AppendToken(propertiesKey))

	case "xf.map":
		g.checkMap(index, path.AppendToken(propertiesKey))

	case "xf.project",
		"xf.dropcol",
		"xf.reorder",
		"xf.rename",
		"xf.cast",
		"xf.addcol",
		"xf.coalesce",
		"xf.uuid",
		"xf.dt.now",
		"xf.surrogatekey",
		"xf.compare",
		"xf.filter",
		"xf.distinct",
		"xf.sort",
		"xf.topn",
		"xf.skip",
		"xf.sample",
		"xf.rank.filter",
		"xf.fill_forward",
		"xf.fill_backward",
		"xf.fill_constant",
		"xf.groupby",
		"xf.rollup",
		"xf.cube",
		"xf.aggwin",
		"xf.cumulative",
		"xf.rownum",
		"xf.rank",
		"xf.denserank",
		"xf.ntile",
		"xf.lead",
		"xf.lag",
		"xf.first",
		"xf.last",
		"xf.text.match", "xf.text.replace", regexMatchComponent, regexExtractComponent, regexReplaceComponent,
		"xf.url.parse", "xf.text.similarity", "xf.text.base64", "xf.text.padding", "xf.text.reverse",
		"xf.text.repeat",
		"xf.dt.parse",
		"xf.dt.format",
		"xf.dt.extract", "xf.dt.diff", "xf.dt.add", "xf.dt.trunc", "xf.dt.tz", "xf.dt.bin",
		"xf.dt.epoch",
		"xf.num.round",
		"xf.num.mod",
		"xf.num.abs",
		"xf.num.log",
		"xf.num.power",
		"xf.num.sqrt",
		bucketComponent,
		"xf.text.slug",
		"xf.text.strip_html",
		"xf.text.tocolumns",
		"xf.split", "xf.hash", formatComponent, "xf.concat", "xf.trim", "xf.case", "xf.length", "xf.substring",
		"xf.sessionize",
		"xf.approx.quantile",
		"xf.count":
		var props transformProperties

		err := json.Unmarshal(node.Properties, &props)
		fieldsPath := path.AppendToken(propertiesKey)

		switch node.Component {
		case "xf.dt.diff":
			g.checkFieldName(fieldsPath.AppendToken("table"), props.Table)
			g.checkFieldName(
				fieldsPath.AppendToken("start_column"),
				props.StartColumn,
			)
			g.checkFieldName(
				fieldsPath.AppendToken("end_column"),
				props.EndColumn,
			)

		case "xf.text.similarity":
			g.checkFieldName(fieldsPath.AppendToken("table"), props.Table)
			g.checkFieldName(
				fieldsPath.AppendToken("left_column"),
				props.LeftColumn,
			)
			g.checkFieldName(
				fieldsPath.AppendToken("right_column"),
				props.RightColumn,
			)

		case "xf.text.match",
			"xf.text.base64",
			"xf.text.padding",
			"xf.text.reverse",
			"xf.text.repeat",
			"xf.dt.parse",
			"xf.dt.format",
			"xf.dt.extract",
			"xf.dt.add",
			"xf.dt.trunc",
			"xf.dt.tz",
			"xf.dt.bin",
			"xf.dt.epoch",
			"xf.num.round",
			"xf.num.mod",
			"xf.num.abs",
			"xf.num.log",
			"xf.num.power",
			"xf.num.sqrt",
			bucketComponent,
			"xf.dt.now",
			"xf.text.slug",
			"xf.text.strip_html",
			"xf.text.tocolumns",
			"xf.text.replace",
			regexMatchComponent,
			regexExtractComponent,
			regexReplaceComponent,
			"xf.split",
			"xf.concat",
			formatComponent,
			"xf.url.parse",
			"xf.hash",
			"xf.trim",
			"xf.case",
			"xf.length",
			"xf.substring":
			g.checkFieldName(fieldsPath.AppendToken("table"), props.Table)
			g.checkFieldName(fieldsPath.AppendToken("column"), props.Column)

			g.checkOutputColumns(fieldsPath, props.OutputColumns)
			g.checkPattern(
				fieldsPath, node.Component, props.Pattern, props.Replacement,
				props.GroupIndex, props.GroupNames,
			)

			g.checkTransformLiterals(fieldsPath, &props)

			if node.Component == bucketComponent {
				g.checkBuckets(fieldsPath, &props)
			}

		case "xf.sessionize":
			g.checkFieldName(fieldsPath.AppendToken("table"), props.Table)
			g.checkFieldName(
				fieldsPath.AppendToken("time_column"),
				props.TimeColumn,
			)

			g.checkOptionalFieldName(
				fieldsPath.AppendToken("session_column"),
				props.SessionColumn,
			)

			g.checkOptionalFieldName(
				fieldsPath.AppendToken("seq_column"),
				props.SeqColumn,
			)

			g.checkFieldList(fieldsPath.AppendToken("group_by"), props.GroupBy)
		}

		g.checkOptionalFieldName(
			fieldsPath.AppendToken("output_column"),
			props.OutputColumn,
		)

		if node.Component == "xf.uuid" || node.Component == "xf.surrogatekey" {
			g.checkFieldName(fieldsPath.AppendToken("column"), props.Column)

			g.checkFieldList(fieldsPath.AppendToken("fields"), props.Fields)
		}

		g.checkFieldNames(
			fieldsPath.AppendToken("mapping"),
			props.Mapping,
			"from",
			"to",
		)
		g.checkCasts(fieldsPath.AppendToken("casts"), props.Casts)
		g.checkRounding(fieldsPath, props.TargetType, props.Rounding)

		input := g.inputs[index][0]
		if g.definitions[input].Outputs < 0 && g.outputs[input] == nil {
			// Имена необъявленных выходов Lua известны только при исполнении.
			return
		}

		if err != nil || !slices.Contains(g.tables[index], props.Table) {
			g.issues = addIssue(
				g.issues,
				fieldsPath.AppendToken("table"),
				"unknown_table",
				"У входного узла нет такой таблицы.",
			)
		}
	}

	if def.Validate != nil {
		for _, issue := range def.Validate(node.Properties, g.tables[index]) {
			issue.Path = string(path.AppendToken(propertiesKey)) + issue.Path
			g.issues = append(g.issues, issue)
		}
	}
}

func (g *graph) checkBuckets(
	fields jsontext.Pointer,
	props *transformProperties,
) {
	parse := func(key string, raw jsontext.Value) *float64 {
		if raw == nil {
			return nil
		}

		n, ok := component.ParseFiniteNumber(string(raw))
		if !ok {
			g.issues = addIssue(
				g.issues,
				fields.AppendToken(key),
				"invalid_schema",
				"Укажите границу в диапазоне DOUBLE.",
			)

			return nil
		}

		return &n
	}

	options := component.BucketOptions{
		Low:     parse("low", props.Low),
		High:    parse("high", props.High),
		Buckets: props.Buckets,
		Bounds:  props.Bounds,
		Labels:  props.Labels,
	}
	if props.Low != nil && options.Low == nil ||
		props.High != nil && options.High == nil {
		return
	}

	if _, _, field, err := options.Intervals(); err != nil {
		g.issues = addIssue(
			g.issues,
			fields.AppendToken(field),
			"invalid_schema",
			err.Error(),
		)
	}
}

func (g *graph) checkTransformLiterals(
	fields jsontext.Pointer,
	props *transformProperties,
) {
	g.checkLiteral(
		fields.AppendToken("suffix"),
		props.Suffix,
		"В суффиксе недопустим нулевой символ.",
	)
	g.checkLiteral(
		fields.AppendToken("separator"),
		props.Separator,
		"В разделителе недопустим нулевой символ.",
	)

	if props.Timezone != "" && !component.ValidTimeZone(props.Timezone) {
		g.issues = addIssue(
			g.issues, fields.AppendToken("timezone"), "invalid_schema",
			"Укажите часовой пояс из базы IANA, например Europe/Moscow.",
		)
	}

	if props.Base != nil {
		base, err := strconv.ParseFloat(string(props.Base), 64)
		if err != nil || !component.ValidLogBase(base) {
			g.issues = addIssue(
				g.issues, fields.AppendToken("base"), "invalid_schema",
				"Укажите конечное основание больше нуля и не равное единице.",
			)
		}
	}

	if props.Exponent != nil {
		if _, ok := component.ParseFiniteNumber(string(props.Exponent)); !ok {
			g.issues = addIssue(
				g.issues, fields.AppendToken("exponent"), "invalid_schema",
				"Укажите показатель степени в диапазоне DOUBLE.",
			)
		}
	}
}

func (g *graph) checkLiteral(path jsontext.Pointer, value, message string) {
	if strings.ContainsRune(value, 0) {
		g.issues = addIssue(g.issues, path, "invalid_schema", message)
	}
}

func (g *graph) checkPattern(
	fields jsontext.Pointer,
	name, pattern, replacement string,
	index float64,
	names string,
) {
	path := fields.AppendToken("pattern")
	switch name {
	case regexMatchComponent, regexExtractComponent, regexReplaceComponent:
		re, err := syntax.Parse(pattern, syntax.Perl)
		switch {
		case err != nil:
			g.issues = addIssue(
				g.issues,
				path,
				"invalid_schema",
				"Проверьте синтаксис регулярного выражения.",
			)

		case name == regexExtractComponent:
			g.checkRegexGroups(fields, re.MaxCap(), index, names)
		case name == regexReplaceComponent && !validReplacement(replacement, re.MaxCap()):
			g.issues = addIssue(
				g.issues,
				fields.AppendToken("replacement"),
				"invalid_schema",
				`Используйте \0 для совпадения, \1–\9 для существующих групп и \\ для обратной косой черты.`,
			)
		}

	case formatComponent:
		if _, ok := component.PrintfPattern(pattern); !ok {
			g.issues = addIssue(
				g.issues,
				path,
				"invalid_schema",
				"Допустима одна подстановка, до 4096 байт в шаблоне и до 1024 для ширины и точности.",
			)
		}
	}
}

func validReplacement(raw string, count int) bool {
	_, groups, ok := component.ParseRegexReplacement(raw)
	for index, uses := range groups {
		if index > count && uses > 0 {
			return false
		}
	}

	return ok
}

func (g *graph) checkRegexGroups(
	fields jsontext.Pointer,
	count int,
	index float64,
	raw string,
) {
	if raw == "" {
		if index > float64(count) {
			g.issues = addIssue(
				g.issues,
				fields.AppendToken("group_index"),
				"invalid_schema",
				"Укажите номер существующей группы или 0 для всего совпадения.",
			)
		}

		return
	}

	names := component.ParseColumnNames(raw)
	if len(names) > count || !uniqueNames(names) {
		g.issues = addIssue(
			g.issues,
			fields.AppendToken("group_names"),
			"invalid_schema",
			"Укажите разные непустые имена через запятую. Имён не должно быть больше, чем групп.",
		)
	}
}

func (g *graph) checkOutputColumns(fields jsontext.Pointer, raw string) {
	if raw != "" && !uniqueNames(component.ParseColumnNames(raw)) {
		g.issues = addIssue(
			g.issues,
			fields.AppendToken("output_columns"),
			"invalid_schema",
			"Укажите разные непустые имена через запятую.",
		)
	}
}

func uniqueNames(names []string) bool {
	seen := make(map[string]bool, len(names))

	for _, name := range names {
		key := table.IdentifierKey(name)
		if key == "" || seen[key] {
			return false
		}

		seen[key] = true
	}

	return true
}

func (g *graph) checkJoin(index int, path jsontext.Pointer) {
	var props struct {
		Left  string              `json:"left_table"`
		Right string              `json:"right_table"`
		Keys  []map[string]string `json:"keys"`
	}

	if err := json.Unmarshal(g.nodes[index].Properties, &props); err != nil {
		g.issues = addIssue(
			g.issues,
			path,
			"invalid_schema",
			"Проверьте настройки соединения.",
		)

		return
	}

	g.checkFieldNames(path.AppendToken("keys"), props.Keys, "left", "right")

	g.checkInputTables(index, []tableOutput{
		{name: props.Left, path: path.AppendToken("left_table")},
		{name: props.Right, path: path.AppendToken("right_table")},
	})
}

func (g *graph) checkSetTables(index int, path jsontext.Pointer) {
	var props struct {
		Tables []string `json:"tables"`
	}

	path = path.AppendToken("tables")
	if err := json.Unmarshal(g.nodes[index].Properties, &props); err != nil ||
		len(props.Tables) != len(g.inputs[index]) {
		g.issues = addIssue(
			g.issues,
			path,
			"input_count",
			"Выберите по одной таблице от каждого входного узла.",
		)

		return
	}

	tables := make([]tableOutput, len(props.Tables))
	for i, name := range props.Tables {
		tables[i] = tableOutput{
			name: name,
			path: path.AppendToken(strconv.Itoa(i)),
		}
	}

	g.checkInputTables(index, tables)
}

func (g *graph) checkFieldList(path jsontext.Pointer, fields []string) {
	for i, field := range fields {
		g.checkFieldName(path.AppendToken(strconv.Itoa(i)), field)
	}
}

func (g *graph) checkOptionalFieldName(path jsontext.Pointer, value string) {
	if value != "" {
		g.checkFieldName(path, value)
	}
}

func (g *graph) checkFieldName(path jsontext.Pointer, value string) {
	if strings.TrimSpace(value) == "" || strings.ContainsRune(value, 0) {
		g.issues = addIssue(
			g.issues,
			path,
			"invalid_schema",
			"Имя поля не может быть пустым или содержать нулевой символ.",
		)
	}
}

func (g *graph) checkMapNames(
	path jsontext.Pointer,
	items []map[string]string,
	keys ...string,
) {
	for i, item := range items {
		for _, key := range keys {
			g.checkFieldName(
				path.AppendToken(strconv.Itoa(i)).AppendToken(key),
				item[key],
			)
		}
	}
}

func (g *graph) checkMap(index int, path jsontext.Pointer) {
	var props struct {
		Main    string `json:"main_table"`
		Lookups []struct {
			Table string              `json:"table"`
			Keys  []map[string]string `json:"keys"`
		} `json:"lookups"`
		Fields []map[string]string `json:"fields"`
	}

	lookups := path.AppendToken("lookups")
	if err := json.Unmarshal(g.nodes[index].Properties, &props); err != nil ||
		len(props.Lookups)+1 != len(g.inputs[index]) {
		g.issues = addIssue(g.issues, lookups, "input_count",
			"Выберите по одной таблице от каждого входного узла.")

		return
	}

	tables := []tableOutput{
		{name: props.Main, path: path.AppendToken("main_table")},
	}
	for i, lookup := range props.Lookups {
		p := lookups.AppendToken(strconv.Itoa(i))
		g.checkMapNames(p.AppendToken("keys"), lookup.Keys, "left", "right")
		g.checkFieldNames(p.AppendToken("keys"), lookup.Keys, "left", "right")

		tables = append(
			tables,
			tableOutput{name: lookup.Table, path: p.AppendToken("table")},
		)
	}

	if !g.checkInputTables(index, tables) {
		return
	}

	fields := path.AppendToken("fields")
	g.checkMapNames(fields, props.Fields, "field", "name")

	for i, field := range props.Fields {
		if !slices.ContainsFunc(tables, func(t tableOutput) bool {
			return t.name == field["table"]
		}) {
			g.issues = addIssue(
				g.issues,
				fields.AppendToken(strconv.Itoa(i)).AppendToken("table"),
				"unknown_table",
				"Выберите основную таблицу или один из справочников.",
			)
		}

		field["name"] = table.IdentifierKey(field["name"])
	}

	g.checkFieldNames(fields, props.Fields, "name")
}

func (g *graph) checkInputTables(index int, tables []tableOutput) bool {
	owners := make(map[string]int)
	dynamic := 0

	for _, input := range g.inputs[index] {
		if g.definitions[input].Outputs < 0 && g.outputs[input] == nil {
			dynamic++
		}

		for _, out := range g.outputs[input] {
			owners[out.name] = input
		}
	}

	used := make(map[int]bool)
	unbound := make(map[string]bool)

	for _, selected := range tables {
		input, known := owners[selected.name]
		// Только узлы Lua без объявления выходов могут дать неизвестные имена.
		switch {
		case !known && dynamic == 0:
			g.issues = addIssue(g.issues, selected.path,
				"unknown_table", "У входных узлов нет такой таблицы.")

			return false

		case known && !used[input]:
			used[input] = true

		case !known && !unbound[selected.name] && len(unbound) < dynamic:
			unbound[selected.name] = true

		default:
			g.issues = addIssue(g.issues, selected.path,
				"duplicate_reference", "Выберите таблицы разных входных узлов.")

			return false
		}
	}

	return true
}

func (g *graph) checkFieldNames(
	path jsontext.Pointer,
	rules []map[string]string,
	keys ...string,
) {
	for _, key := range keys {
		seen := make(map[string]bool, len(rules))
		for i, rule := range rules {
			if seen[rule[key]] {
				g.issues = addIssue(
					g.issues,
					path.AppendToken(strconv.Itoa(i)).AppendToken(key),
					"duplicate_reference",
					"Имя поля встречается несколько раз.",
				)
			}

			seen[rule[key]] = true
		}
	}
}

func (g *graph) checkCasts(path jsontext.Pointer, casts []map[string]string) {
	g.checkFieldNames(path, casts, "column")

	for i, rule := range casts {
		target := rule["target_type"]
		field := path.AppendToken(strconv.Itoa(i))

		if rule["format"] != "" && target != "date" && target != "timestamp" {
			g.issues = addIssue(
				g.issues, field.AppendToken("format"), "invalid_schema",
				"Формат можно указать только для даты или даты со временем.",
			)
		}

		g.checkRounding(field, target, rule["rounding"])
	}
}

func (g *graph) checkRounding(path jsontext.Pointer, target, rounding string) {
	if rounding != "" && target != "int32" && target != "int64" &&
		target != "decimal" {
		g.issues = addIssue(
			g.issues, path.AppendToken("rounding"), "invalid_schema",
			"Округление доступно только для целых чисел и DECIMAL.",
		)
	}
}

func connectionIssue(
	node Node,
	rule component.ConnectionRule,
	kindsForName func(string) []connection.Kind,
) *FieldError {
	name := rule.Resolve(node.Connection)
	if name == "" {
		return nil
	}

	kinds := kindsForName(name)
	if len(kinds) == 0 {
		return nil
	}

	for _, kind := range kinds {
		if slices.Contains(rule.Kinds, kind) {
			return nil
		}
	}

	return rule.ValidateKind(kinds[0])
}

// OutputTables перечисляет таблицы проверенного узла в порядке передачи на вход.
func (n Node) OutputTables() []DatasetOutput {
	def, _ := component.Lookup(n.Component)
	switch def.Outputs {
	case 0:
		return nil
	case 1:
		return []DatasetOutput{{Node: n.ID, Table: n.EffectiveOutput()}}
	}

	var (
		g       graph
		outputs []DatasetOutput
	)

	for _, out := range g.declaredOutputs(n, "") {
		outputs = append(
			outputs,
			DatasetOutput{Node: n.ID, Table: out.name, Columns: out.columns},
		)
	}

	return outputs
}
