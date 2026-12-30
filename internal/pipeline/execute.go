package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"prism/internal/component"
	"prism/internal/export/table"
	"prism/internal/params"
	"prism/internal/processor/duck"
)

type inputTable struct {
	producer int
	table    *table.Table
}

func (r *execution) process(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		i, pending := r.next()
		if i == -1 {
			if pending {
				return errors.New("graph has a cycle")
			}

			return nil
		}

		if err := r.execute(ctx, i); err != nil {
			return err
		}
	}
}

func (r *execution) next() (int, bool) {
	pending := false
	for i, node := range r.nodes {
		if node.kind == component.Sink || node.result.Status != Pending {
			continue
		}

		pending = true

		wait := slices.ContainsFunc(node.inputs, func(input int) bool {
			return r.nodes[input].result.Status == Pending
		})

		if !wait {
			return i, true
		}
	}

	return -1, pending
}

func (r *execution) inputs(i int) (map[string]inputTable, error) {
	node := r.nodes[i]
	inputs := make(map[string]inputTable)
	producers := make(map[string]int)

	node.result.Inputs = make(map[string]*table.Table)
	if r.preview {
		node.result.inputNodes = make(map[string]string)
	}

	for _, input := range node.inputs {
		producer := r.nodes[input]
		if producer.result.Status == Failed {
			return nil, errors.New("graph input failed")
		}

		for _, name := range slices.Sorted(maps.Keys(producer.result.Tables)) {
			data := producer.result.Tables[name]
			key := name

			if node.node.Component == componentSQL ||
				node.node.Component == componentAssert {
				if params.IsSQLTableName(name) {
					return nil, &NodeError{
						NodeID: node.node.ID, Code: "reserved_table_name",
						Message: "Имя таблицы _params зарезервировано.",
					}
				}

				key = duck.IdentifierKey(name)
			}

			if previous, ok := producers[key]; ok {
				return nil, r.tableConflict(i, previous, input)
			}

			producers[key] = input
			inputs[name] = inputTable{producer: input, table: data}
			node.result.Inputs[name] = data

			if node.result.inputNodes != nil {
				node.result.inputNodes[name] = producer.node.ID
			}
		}
	}

	return inputs, nil
}

func (r *execution) tableConflict(consumer, first, second int) *NodeError {
	return &NodeError{
		NodeID: r.nodes[consumer].node.ID,
		Code:   "table_name_conflict",
		Message: fmt.Sprintf(
			"Совпали имена таблиц узлов %q и %q.",
			r.nodes[first].node.ID,
			r.nodes[second].node.ID,
		),
	}
}

func (r *execution) prepareSinks(
	ctx context.Context,
) (map[string]*table.Table, error) {
	tables := make(map[string]*table.Table)
	producers := make(map[string]int)

	for i, node := range r.nodes {
		if node.kind != component.Sink || node.result.Status == Pruned {
			continue
		}

		started := time.Now()

		inputs, err := r.inputs(i)
		if err != nil {
			node.result.Status = Failed
			node.finishTelemetry(ctx, started, err)

			return nil, err
		}

		for _, name := range slices.Sorted(maps.Keys(inputs)) {
			input := inputs[name]
			if first, exists := producers[name]; exists &&
				first != input.producer {
				node.result.Status = Failed

				err := r.tableConflict(i, first, input.producer)
				node.finishTelemetry(ctx, started, err)

				return nil, err
			}

			producers[name] = input.producer
			tables[name] = input.table
		}
	}

	return tables, nil
}

func (r *execution) execute(ctx context.Context, i int) error {
	if r.dashboard == nil {
		return r.executeNode(ctx, i)
	}

	// Медленный источник не должен исчерпать время независимых ветвей.
	nodeCtx, cancel := context.WithTimeout(ctx, r.dashboard.nodeTimeout)
	defer cancel()

	err := r.executeNode(nodeCtx, i)
	// Проверки блокируют весь граф. Остальные ошибки дашборда видны по состоянию узла.
	if err != nil && r.nodes[i].kind != component.Check {
		return ctx.Err()
	}

	return err
}

func (r *execution) executeNode(ctx context.Context, i int) (err error) {
	node := r.nodes[i]
	started := time.Now()

	defer func() { node.finishTelemetry(ctx, started, err) }()

	var inputs map[string]inputTable

	if node.kind != component.Source {
		inputs, err = r.inputs(i)
		if err != nil {
			node.result.Status = Failed

			return err
		}
	}

	exec, found := r.runner.executors[node.node.Component]

	if !found {
		node.result.Status = Failed

		return errors.New("graph component has no executor")
	}

	output, err := exec(r.nodeContext(ctx, node.node.ID), r, i, inputs)
	if err == nil {
		err = ctx.Err()
	}

	if err != nil {
		node.result.Status = Failed

		return nodeExecutionError(ctx, node.node.ID, err)
	}

	node.result.Tables = output.tables
	node.result.Status = Succeeded

	if output.warning != "" {
		node.result.Status = Warned
		node.result.Warning = output.warning
	}

	return nil
}

func nodeExecutionError(ctx context.Context, nodeID string, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded),
		errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &NodeError{
			NodeID:  nodeID,
			Code:    "timeout",
			Message: "Истекло время выполнения узла.",
			cause:   context.DeadlineExceeded,
		}

	case errors.Is(err, context.Canceled),
		errors.Is(ctx.Err(), context.Canceled):
		return &NodeError{
			NodeID:  nodeID,
			Code:    "cancelled",
			Message: "Выполнение узла отменено.",
			cause:   context.Canceled,
		}

	default:
		return err
	}
}

func singleOutput(name string, data *table.Table) nodeOutput {
	return nodeOutput{tables: map[string]*table.Table{name: data}}
}

func physicalName(index int) string {
	return "__report_node_" + strconv.Itoa(index)
}

func executeSQL(
	ctx context.Context,
	r *execution,
	i int,
	inputs map[string]inputTable,
) (nodeOutput, error) {
	node := r.nodes[i].node

	var props struct {
		SQL string `json:"sql"`
	}

	if err := json.Unmarshal(node.Properties, &props); err != nil {
		return nodeOutput{}, sqlError(node.ID, err)
	}

	output, err := r.query(ctx, i, inputs, props.SQL)
	if err != nil {
		return nodeOutput{}, sqlError(node.ID, err)
	}

	return singleOutput(node.EffectiveOutput(), output), nil
}

func (r *execution) query(
	ctx context.Context,
	i int,
	inputs map[string]inputTable,
	sql string,
) (*table.Table, error) {
	if r.paramRow != nil {
		if err := r.session.Register(
			ctx,
			params.SQLTableName,
			r.paramRow,
		); err != nil {
			return nil, err
		}
	}

	views := make(map[string]string, len(inputs))
	for _, alias := range slices.Sorted(maps.Keys(inputs)) {
		name, err := r.physicalInput(ctx, alias, inputs[alias])
		if err != nil {
			return nil, err
		}

		views[alias] = name
	}

	return r.session.MaterializeWithViews(ctx, physicalName(i), sql, views)
}

func (r *execution) physicalInput(
	ctx context.Context,
	alias string,
	input inputTable,
) (string, error) {
	name := physicalName(input.producer)
	switch r.nodes[input.producer].node.Component {
	case componentSQL, componentSplit, componentToColumns, componentDTParse,
		componentNumAbs, componentNumBucket, componentNumLog, componentNumPower, componentNumSqrt, componentNumRound, componentNumMod,
		componentDTFormat, componentDTEpoch, componentDTExtract, componentDTAdd, componentDTBin, componentDTDiff, componentDTTrunc, componentDTTZ,
		componentFormat, componentTextMatch, componentReplace, componentMatchRE, componentExtractRE, componentReplaceRE,
		componentSimilar, componentBase64, componentPadding, componentReverse, componentRepeat, componentSlug,
		componentStripHTML, componentURLParse, componentHash, componentConcat, componentTrim, componentCase, componentLength, componentSubstring,
		componentCast,
		componentAddColumn,
		componentUUID,
		componentDTNow,
		componentSurrogate,
		componentCoalesce,
		componentCompare, componentFilter, componentDistinct,
		componentSort, componentTopN, componentSkip, componentRank,
		componentSample, componentGroupBy, componentCount, componentRollup, componentCube, componentQuantile,
		componentFillPrev, componentFillNext, componentFillValue,
		componentAggWin, componentRunning,
		componentRowNum, componentRankWin, componentDenseRank, componentNTile,
		componentLead, componentLag, componentFirst, componentLast, componentSessions,
		componentJoin, componentCrossJoin, componentLookup, componentSemi, componentAnti, componentMap,
		componentUnion, componentUnionAll, componentIntersect, componentExcept:
		return name, nil
	case componentLua:
		name += "_" + alias
	}

	return name, r.session.Register(ctx, name, input.table)
}

func sqlError(nodeID string, err error) *NodeError {
	return &NodeError{
		NodeID:  nodeID,
		Code:    "sql_failed",
		Message: "Не удалось выполнить SQL-преобразование.",
		cause:   err,
	}
}
