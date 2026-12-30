package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	components "prism/internal/component"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/processor/duck"
)

const (
	stringFailed = "string_failed"
)

type columnProperties struct {
	duck.AddColumnRule
	duck.FilterRule

	dateDiff   duck.DateDiffRule
	similarity duck.SimilarityRule
	text       duck.StringRule
	Fields     []string        `json:"fields"`
	Casts      []duck.CastRule `json:"casts"`
}

func (props *columnProperties) decode(node dsl.Node) error {
	switch node.Component {
	case componentDTDiff:
		err := json.Unmarshal(node.Properties, &props.dateDiff)

		props.Table = props.dateDiff.Table
		props.Column = props.dateDiff.AddedColumn()
		props.Left = props.dateDiff.StartColumn
		props.Right = props.dateDiff.EndColumn

		return err

	case componentSimilar:
		err := json.Unmarshal(node.Properties, &props.similarity)

		props.Table = props.similarity.Table
		props.Column = props.similarity.AddedColumn()
		props.Left = props.similarity.LeftColumn
		props.Right = props.similarity.RightColumn

		return err

	case componentSplit, componentToColumns, componentDTParse,
		componentNumAbs, componentNumBucket, componentNumLog, componentNumPower, componentNumSqrt, componentNumRound, componentNumMod,
		componentDTFormat, componentDTEpoch, componentDTExtract, componentDTAdd, componentDTBin, componentDTTrunc, componentDTTZ,
		componentFormat, componentTextMatch, componentReplace, componentMatchRE, componentExtractRE, componentReplaceRE,
		componentBase64, componentPadding, componentReverse, componentRepeat, componentSlug,
		componentStripHTML, componentURLParse, componentHash, componentConcat,
		componentTrim,
		componentCase,
		componentLength,
		componentSubstring:
		props.text.Operation = node.Component

		err := json.Unmarshal(node.Properties, &props.text)

		props.Table = props.text.Table

		return err

	default:
		return json.Unmarshal(node.Properties, props)
	}
}

// originalColumns возвращает входные индексы полей в порядке выхода, −1 для заменённых.
func (props *columnProperties) originalColumns(
	node dsl.Node,
	positions map[string]int,
	lookup func(string) (int, bool),
) ([]int, error) {
	fail := func(code, message string) ([]int, error) {
		return nil, &NodeError{NodeID: node.ID, Code: code, Message: message}
	}

	original := make([]int, len(positions))
	for i := range original {
		original[i] = i
	}

	for j, rule := range props.Casts {
		index, ok := lookup(rule.Column)
		if !ok {
			return fail(
				"field_not_found",
				"В выбранной таблице нет указанного поля.",
			)
		}

		if original[index] == -1 {
			return fail("duplicate_field", "Поле указано несколько раз.")
		}

		original[index] = -1
		props.Casts[j].OnError = cmp.Or(rule.OnError, props.OnError, "null")
	}

	if props.text.Operation == "" {
		return original, nil
	}

	index, ok := lookup(props.text.Column)
	if !ok {
		return fail(
			"field_not_found",
			"В выбранной таблице нет указанного поля.",
		)
	}

	if node.Component == componentToColumns {
		if props.text.DropSource {
			original = slices.Delete(original, index, index+1)

			delete(positions, duck.IdentifierKey(props.text.Column))
		}

		for _, name := range components.ParseColumnNames(props.text.OutputColumns) {
			key := duck.IdentifierKey(name)
			if _, exists := positions[key]; exists {
				return fail("duplicate_field", "Имя нового поля уже занято.")
			}

			positions[key] = len(positions)
		}
	} else if added := props.text.AddedColumn(); added == "" {
		original[index] = -1
	} else if _, exists := positions[duck.IdentifierKey(added)]; exists {
		return fail("duplicate_field", "Имя нового поля уже занято.")
	}

	return original, nil
}

func (props *columnProperties) setGenerator(
	component string,
	runTime time.Time,
) bool {
	switch component {
	case componentUUID:
		props.UUID = true
	case componentDTNow:
		props.RunTime = runTime
	default:
		return false
	}

	return true
}

func executeColumns(
	ctx context.Context,
	r *execution,
	i int,
	inputs map[string]inputTable,
) (nodeOutput, error) {
	node := r.nodes[i].node
	fail := func(code, message string) (nodeOutput, error) {
		return nodeOutput{}, &NodeError{
			NodeID:  node.ID,
			Code:    code,
			Message: message,
		}
	}

	var props columnProperties

	err := props.decode(node)
	casting := node.Component == componentCast

	if err != nil || (casting && len(props.Casts) == 0) {
		return fail("invalid_fields", "Проверьте таблицу и список полей.")
	}

	input := inputs[props.Table]
	if input.table == nil {
		return fail("table_not_found", "На входе нет выбранной таблицы.")
	}

	// DuckDB не различает регистр ASCII, а правило обязано точно совпадать с именем.
	columns := input.table.Columns
	positions := make(map[string]int, len(columns))

	for index, column := range columns {
		key := duck.IdentifierKey(column.Name)
		if _, ok := positions[key]; ok {
			return fail(
				"duplicate_field",
				"Во входной таблице повторяются имена полей.",
			)
		}

		positions[key] = index
	}

	lookup := func(name string) (int, bool) {
		index, ok := positions[duck.IdentifierKey(name)]

		return index, ok && columns[index].Name == name
	}

	switch node.Component {
	case componentFilter,
		componentDistinct,
		componentSort,
		componentTopN,
		componentSkip,
		componentRank,
		componentFillPrev, componentFillNext, componentFillValue,
		componentAggWin, componentRunning,
		componentRowNum, componentRankWin, componentDenseRank, componentNTile,
		componentLead, componentLag, componentFirst, componentLast, componentSessions,
		componentSample,
		componentGroupBy, componentRollup, componentCube, componentQuantile,
		componentCount:
		return r.executeRows(
			ctx,
			i,
			input,
			props.Table,
			props.FilterRule,
			lookup,
		)
	}

	original, err := props.originalColumns(node, positions, lookup)
	if err != nil {
		return nodeOutput{}, err
	}

	generated := props.setGenerator(node.Component, r.runTime)
	code := "cast_failed"
	message := "Не удалось изменить типы полей. Проверьте значения и настройки."

	switch {
	case props.text.Operation != "":
		code, message = stringTransformError(node.Component)
	case !casting:
		code, message = addColumnError(node.Component)

		if _, exists := positions[duck.IdentifierKey(props.Column)]; exists {
			return fail("duplicate_field", "Имя нового поля уже занято.")
		}

		if !generated && node.Component != componentSurrogate &&
			!knownOperands(props.AddColumnRule, lookup) {
			return fail(
				"field_not_found",
				"В выбранной таблице нет указанного поля.",
			)
		}
	}

	var keys []int

	if node.Component == componentSurrogate {
		code, message = "surrogate_key_failed", "Не удалось создать ключ. Проверьте типы и точность полей."

		for _, field := range props.Fields {
			index, ok := lookup(field)
			if !ok {
				return fail(
					"field_not_found",
					"В выбранной таблице нет указанного поля.",
				)
			}

			keys = append(keys, index)
		}
	}

	if generated && len(columns) == 0 {
		output, generateErr := r.session.GeneratedOnly(
			ctx,
			physicalName(i),
			props.AddColumnRule,
			len(input.table.Rows),
		)
		if generateErr != nil {
			return fail(code, message)
		}

		return singleOutput(node.EffectiveOutput(), output), nil
	}

	source, err := r.physicalInput(ctx, props.Table, input)
	if err != nil {
		return fail(code, "Не удалось подготовить входную таблицу.")
	}

	var output *table.Table

	switch {
	case node.Component == componentDTDiff:
		output, err = r.session.DateDiff(
			ctx,
			physicalName(i),
			source,
			props.dateDiff,
		)

	case node.Component == componentSimilar:
		output, err = r.session.Similarity(
			ctx,
			physicalName(i),
			source,
			props.similarity,
		)

	case props.text.Operation != "":
		output, err = r.session.TransformString(
			ctx,
			physicalName(i),
			source,
			props.text,
		)

	case node.Component == componentSurrogate:
		output, err = r.session.SurrogateKey(
			ctx,
			physicalName(i),
			source,
			input.table,
			props.Column,
			props.Mode,
			keys,
		)

	case casting:
		output, err = r.session.Cast(ctx, physicalName(i), source, props.Casts)
	default:
		output, err = r.session.AddColumn(
			ctx,
			physicalName(i),
			source,
			props.AddColumnRule,
		)
	}

	if err != nil {
		return fail(columnExecutionError(err, code, message))
	}

	if err := restoreColumns(
		ctx,
		node,
		input.table,
		output,
		original,
		props.AddColumnRule,
	); err != nil {
		return nodeOutput{}, err
	}

	return singleOutput(node.EffectiveOutput(), output), nil
}

func columnExecutionError(err error, code, message string) (string, string) {
	switch {
	case errors.Is(err, duck.ErrPrecisionLoss):
		return "precision_loss", "Для остатка требуется больше 38 цифр. Выберите «Округлить» или измените делитель."
	case errors.Is(err, duck.ErrZeroDivisor):
		return "zero_divisor", "После округления делитель стал нулём. Измените делитель."
	case errors.Is(err, duck.ErrInvalidBase64):
		return "invalid_base64", "Проверьте алфавит и дополнение Base64. Удалите пробелы и переносы строк."
	case errors.Is(err, duck.ErrInvalidUTF8):
		return "invalid_utf8", "После декодирования получен неверный UTF-8. Выберите поле с закодированным текстом."
	default:
		return code, message
	}
}

func stringTransformError(component string) (string, string) {
	if component == componentSplit {
		return "split_failed", "Не удалось разбить значение в список. Проверьте поле и разделитель."
	}

	message := "Не удалось преобразовать строку. Проверьте поле и настройки."
	switch component {
	case componentDTAdd:
		message = "Проверьте тип поля и величину сдвига. Результат должен помещаться в диапазон дат."
	case componentDTBin:
		message = "Проверьте тип поля и размер интервала. Год начала интервала должен быть от 0000 до 9999."
	case componentDTTZ:
		message = "Проверьте тип поля и часовой пояс. Год результата должен быть от 0000 до 9999."
	case componentDTTrunc:
		message = "Проверьте тип поля и период. Год начала периода должен быть от 0000 до 9999."
	case componentNumBucket:
		message = "Для разбиения на интервалы выберите числовое поле."
	case componentNumSqrt:
		message = "Для квадратного корня выберите числовое поле."
	case componentNumPower:
		message = "Для возведения в степень выберите числовое поле."
	case componentNumLog:
		message = "Для логарифма выберите числовое поле. Основание должно быть положительным и отличаться от единицы."
	case componentNumAbs:
		message = "Для модуля числа выберите числовое поле."
	case componentNumMod:
		message = "Для остатка от деления выберите числовое поле и ненулевой делитель."
	case componentNumRound:
		message = "Для округления выберите числовое поле."
	case componentDTEpoch:
		message = "Проверьте тип поля и направление. Год результата должен быть от 0000 до 9999."
	case componentDTExtract:
		message = "Проверьте тип поля. Нужна дата, дата со временем или момент времени."
	case componentDTFormat:
		message = "Проверьте тип поля. Формат со смещением подходит только для момента времени."
	}

	return stringFailed, message
}

func addColumnError(component string) (string, string) {
	switch component {
	case componentDTDiff:
		return stringFailed, "Проверьте оба поля. Нужны даты, даты со временем или моменты времени."
	case componentSimilar:
		return stringFailed, "Проверьте, что оба поля текстовые и каждое значение содержит не более 1024 символов."
	case componentCompare:
		return "comparison_failed", "Не удалось сравнить поля. Проверьте совместимость типов."
	default:
		return "expression_failed", "Не удалось добавить поле. Проверьте значения и настройки."
	}
}

func restoreColumns(
	ctx context.Context,
	node dsl.Node,
	input, output *table.Table,
	original []int,
	rule duck.AddColumnRule,
) error {
	columns := input.Columns
	// При регистрации DuckDB сокращает длительности и время до микросекунд.
	// Для нетронутых полей оставляем исходное представление, включая точные суммы.
	var timeOperands []int

	for j, src := range original {
		if src == -1 {
			continue
		}

		if node.Component == componentCompare &&
			isTimeOperand(columns[j], rule) {
			timeOperands = append(timeOperands, j)
		}

		output.Columns[j] = columns[src]
	}

	for k, row := range input.Rows {
		if err := ctx.Err(); err != nil {
			return err
		}

		for _, j := range timeOperands {
			if table.ValueKey(output.Rows[k][j]) != table.ValueKey(row[j]) {
				return &NodeError{
					NodeID:  node.ID,
					Code:    "comparison_failed",
					Message: "При сравнении теряется точность времени или длительности. Округлите значения до микросекунд.",
				}
			}
		}

		for j, src := range original {
			if src >= 0 {
				output.Rows[k][j] = row[src]
			}
		}
	}

	return nil
}

func isTimeOperand(col table.Column, rule duck.AddColumnRule) bool {
	return (col.Type == table.DateTime || col.Type == table.Duration) &&
		(col.Name == rule.Left || col.Name == rule.Right)
}

func knownOperands(
	rule duck.AddColumnRule,
	lookup func(string) (int, bool),
) bool {
	if rule.Left != "" {
		_, left := lookup(rule.Left)
		_, right := lookup(rule.Right)

		return left && right
	}

	var check func(*duck.Expression) bool

	check = func(expr *duck.Expression) bool {
		if expr == nil {
			return false
		}

		if expr.Op != "" {
			return check(expr.Left) && check(expr.Right)
		}

		_, ok := lookup(expr.Column)

		return expr.Type != "" || ok
	}

	if rule.Expression != nil {
		return check(rule.Expression)
	}

	for i := range rule.Values {
		if !check(&rule.Values[i]) {
			return false
		}
	}

	return len(rule.Values) > 0
}

func (r *execution) executeRows(
	ctx context.Context,
	i int,
	input inputTable,
	alias string,
	rule duck.FilterRule,
	lookup func(string) (int, bool),
) (nodeOutput, error) {
	node := r.nodes[i].node

	var (
		group         duck.GroupRule
		distinct      duck.DistinctRule
		fill          duck.FillRule
		window        duck.WindowRule
		sessions      duck.SessionizeRule
		order         duck.OrderRule
		sample        duck.SampleRule
		fields        []string
		code, message string
		err           error
	)

	switch node.Component {
	case componentFilter:
		code, message = "filter_failed", "Не удалось отобрать строки. Проверьте типы полей и значения условий."

		for _, c := range rule.Conditions {
			fields = append(fields, c.Column)
		}

	case componentGroupBy,
		componentCount,
		componentRollup,
		componentCube,
		componentQuantile:
		group, err = groupingRule(node)
		code, message = groupingError(node.Component, group)
		fields = groupingFields(group)

	case componentSample:
		code, message = "sample_failed", "Не удалось получить выборку. Проверьте количество строк и зерно выборки."
		err = json.Unmarshal(node.Properties, &sample)

	case componentDistinct:
		code, message = "distinct_failed", "Не удалось удалить повторы. Проверьте типы и точность полей."
		err = json.Unmarshal(node.Properties, &distinct)
		fields = slices.Concat(distinct.Columns, distinct.OrderBy)

	case componentSessions:
		code, message = "sessionize_failed", "Проверьте время событий, порог и имена полей. В группе допустимо до 100 000 строк."
		err = json.Unmarshal(node.Properties, &sessions)
		fields = append(fields, sessions.TimeColumn)
		order.GroupBy = sessions.GroupBy

	case componentAggWin, componentRunning,
		componentRowNum, componentRankWin, componentDenseRank, componentNTile,
		componentLead, componentLag, componentFirst, componentLast:
		code, message = "window_failed", "Проверьте поля и настройки окна. В группе допустимо до 100 000 строк."
		window, err = windowRule(node)
		order = window.OrderRule

		if window.Column != "" {
			fields = append(fields, window.Column)
		}

	case componentFillPrev, componentFillNext, componentFillValue:
		code, message = "fill_failed", "Не удалось заполнить пропуски. Проверьте типы полей и значение."
		err = json.Unmarshal(node.Properties, &fill)
		fill.Backward = node.Component == componentFillNext
		order = fill.OrderRule
		fields = append(fields, fill.Column)

	default:
		code, message = "order_failed", "Не удалось упорядочить строки. Проверьте типы полей и количество строк."
		err = json.Unmarshal(node.Properties, &order)
		order.Skip = node.Component == componentSkip
		order.Rank = node.Component == componentRank
	}

	fields = append(fields, order.GroupBy...)
	for _, key := range order.OrderBy {
		fields = append(fields, key.Column)
	}

	needsCount := node.Component == componentTopN || order.Skip || order.Rank
	needsValue := node.Component == componentFillValue

	if err != nil || needsCount != (order.Count != nil) ||
		needsValue != (fill.Value != nil) {
		return nodeOutput{}, &NodeError{
			NodeID:  node.ID,
			Code:    code,
			Message: message,
		}
	}

	for _, field := range fields {
		if _, ok := lookup(field); !ok {
			return nodeOutput{}, &NodeError{
				NodeID:  node.ID,
				Code:    "field_not_found",
				Message: "В выбранной таблице нет указанного поля.",
			}
		}
	}

	source, err := r.physicalInput(ctx, alias, input)
	if err != nil {
		return nodeOutput{}, &NodeError{
			NodeID:  node.ID,
			Code:    code,
			Message: "Не удалось подготовить входную таблицу.",
		}
	}

	var output *table.Table

	switch node.Component {
	case componentSessions:
		output, err = r.session.Sessionize(
			ctx,
			physicalName(i),
			source,
			input.table,
			sessions,
		)

	case componentAggWin, componentRunning,
		componentRowNum, componentRankWin, componentDenseRank, componentNTile,
		componentLead, componentLag, componentFirst, componentLast:
		output, err = r.session.Window(
			ctx,
			physicalName(i),
			source,
			input.table,
			window,
		)

	case componentFillPrev, componentFillNext, componentFillValue:
		output, err = r.session.Fill(
			ctx,
			physicalName(i),
			source,
			input.table,
			fill,
		)

	case componentGroupBy,
		componentCount,
		componentRollup,
		componentCube,
		componentQuantile:
		output, err = r.session.GroupBy(
			ctx,
			physicalName(i),
			source,
			input.table,
			group,
		)

	case componentSample:
		output, err = r.session.Sample(
			ctx,
			physicalName(i),
			source,
			input.table,
			sample,
		)

	case componentDistinct:
		output, err = r.session.Distinct(
			ctx,
			physicalName(i),
			source,
			input.table,
			distinct,
		)

	case componentFilter:
		output, err = r.session.Filter(
			ctx,
			physicalName(i),
			source,
			input.table,
			rule,
		)

	default:
		output, err = r.session.Order(
			ctx,
			physicalName(i),
			source,
			input.table,
			order,
		)
	}

	if err != nil {
		return nodeOutput{}, &NodeError{
			NodeID:  node.ID,
			Code:    code,
			Message: message,
		}
	}

	return singleOutput(node.EffectiveOutput(), output), nil
}

func windowRule(node dsl.Node) (duck.WindowRule, error) {
	var rule duck.WindowRule

	err := json.Unmarshal(node.Properties, &rule)
	if node.Component == componentAggWin || node.Component == componentRunning {
		rule.Cumulative = node.Component == componentRunning
	} else {
		rule.Operation = node.Component
	}

	return rule, err
}

func groupingRule(node dsl.Node) (duck.GroupRule, error) {
	var (
		group duck.GroupRule
		err   error
	)

	switch node.Component {
	case componentCount:
		group.Aggregations = []duck.Aggregation{
			{Func: "count", Output: "row_count"},
		}

	case componentQuantile:
		var q struct {
			GroupBy  []string `json:"group_by"`
			Column   string   `json:"column"`
			Quantile *float64 `json:"quantile"`
			Output   string   `json:"output_column"`
		}

		err = json.Unmarshal(node.Properties, &q)
		group.GroupBy = q.GroupBy
		group.Aggregations = []duck.Aggregation{
			{
				Func:     "approx_quantile",
				Column:   q.Column,
				Output:   q.Output,
				Quantile: q.Quantile,
			},
		}

	default:
		err = json.Unmarshal(node.Properties, &group)
		if node.Component != componentGroupBy {
			group.Subtotals = strings.TrimPrefix(node.Component, "xf.")
		}
	}

	return group, err
}

func groupingFields(group duck.GroupRule) []string {
	fields := slices.Clone(group.GroupBy)
	for _, a := range group.Aggregations {
		if a.Column != "" {
			fields = append(fields, a.Column)
		}
	}

	return fields
}

func groupingError(component string, group duck.GroupRule) (string, string) {
	if component == componentQuantile {
		return "quantile_failed", "Проверьте числовое поле, уровень квантиля и ключи. Допустимо до 10 000 групп и 100 000 строк в каждой."
	}

	if group.Subtotals != "" {
		return "group_failed", "Проверьте поля и функции подытогов. Допускается до 100 000 групп с итогами."
	}

	return "group_failed", "Не удалось сгруппировать строки. Проверьте поля и функции."
}
