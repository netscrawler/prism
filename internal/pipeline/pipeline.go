// Package pipeline исполняет источники и преобразования графа отчёта.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"time"

	"prism/internal/collector"
	"prism/internal/component"
	"prism/internal/connection"
	"prism/internal/dsl"
	"prism/internal/evaluator"
	"prism/internal/export/browser"
	"prism/internal/export/layout"
	"prism/internal/export/table"
	"prism/internal/metrics"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/processor/duck"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

// Period задаёт полуоткрытый интервал запуска.
type Period struct {
	From, To time.Time
	Preset   models.PeriodName
}

// Snapshot содержит принятые данные запуска. Вызывающая сторона передаёт неизменяемые значения.
type Snapshot struct {
	// DatasetActor — автор версии отчёта или инициатор пробы черновика.
	DatasetActor uuid.UUID
	// SampleSource запрашивает отдельную выборку для обработки в редакторе.
	SampleSource bool
	// SampleInputs заменяет чтение источников только в пробе ветки.
	SampleInputs map[string][]byte
	RunID        uuid.UUID
	DSL          dsl.Report
	// Draft добавляет HTML для просмотра без публикации.
	Draft bool
	// PublicFormats ограничивает рендеринг публичного запроса после общей проверки графа.
	PublicFormats map[string][]layout.Format
	// ViewNode выбирает единственный HTML-выход при живом запросе.
	ViewNode string
	// OptionsParam выбирает параметр, для которого граф вычислит варианты.
	OptionsParam string
	Connections  []connection.Entry
	Scripts      map[string]string
	SecretNames  []string
	Secrets      map[string]collector.SourceSecret
	Period       Period
	Params       params.Snapshot
	// IgnoreEvaluate обходит условие отчёта при пробном запуске.
	IgnoreEvaluate bool
	RunTime        time.Time
	Location       *time.Location
}

// Config задаёт корневой рабочий каталог и ограничения выполнения.
type Config struct {
	Workdir           string
	DedicatedWorkdir  bool
	WorkspaceMaxBytes int64
	DuckDB            duck.Config
	SourceParallelism int
	Browser           *browser.Pool
	Log               *slog.Logger
}

// Status описывает состояние узла в рамках текущего этапа графа.
type Status string

const (
	Pending   Status = "pending"
	Pruned    Status = "pruned"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Warned    Status = "warned"
	Skipped   Status = "skipped"
)

// NodeResult содержит входы и выходы узла под их именами output.
type NodeResult struct {
	inputNodes map[string]string
	Status     Status
	Inputs     map[string]*table.Table
	Tables     map[string]*table.Table
	Warning    string
}

// Result содержит результаты узлов, итоговый набор и артефакты выходов.
type Result struct {
	RunID        uuid.UUID
	Telemetry    []models.RunNodeTelemetry
	Nodes        map[string]*NodeResult
	FinalTables  map[string]*table.Table
	Artifacts    []Artifact
	OutputErrors []*NodeError
	Skipped      bool
	Dashboard    *DashboardRun
	Options      []any
}

// Partial сообщает, что запуск вернул артефакты и ошибки выходов.
func (r *Result) Partial() bool {
	return len(r.Artifacts) > 0 && len(r.OutputErrors) > 0
}

// NodeError содержит стабильный код, безопасное сообщение и причину для диагностики.
type NodeError struct {
	NodeID  string
	Code    string
	Format  layout.Format
	Path    string
	Message string
	cause   error
}

func (e *NodeError) Error() string {
	message := e.Message
	if e.Path != "" {
		message = e.Path + ": " + message
	}

	if e.Format != "" {
		message = string(e.Format) + " " + message
	}

	return fmt.Sprintf(
		"%s (%q): %s",
		e.Code,
		e.NodeID,
		message,
	)
}
func (e *NodeError) GoString() string { return e.Error() }
func (e *NodeError) Unwrap() error    { return e.cause }

// LogValue keeps arbitrary SQL, Lua, and collector diagnostics out of structured logs.
func (e *NodeError) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("node_id", e.NodeID),
		slog.String("code", e.Code),
		slog.String("reason", metrics.Reason(e.cause)),
	)
}

const (
	componentSQL       = "xf.sql"
	componentCast      = "xf.cast"
	componentAddColumn = "xf.addcol"
	componentUUID      = "xf.uuid"
	componentDTNow     = "xf.dt.now"
	componentSurrogate = "xf.surrogatekey"
	componentCoalesce  = "xf.coalesce"
	componentCompare   = "xf.compare"
	componentFilter    = "xf.filter"
	componentDistinct  = "xf.distinct"
	componentGroupBy   = "xf.groupby"
	componentRollup    = "xf.rollup"
	componentCube      = "xf.cube"
	componentQuantile  = "xf.approx.quantile"
	componentAggWin    = "xf.aggwin"
	componentRunning   = "xf.cumulative"
	componentRowNum    = "xf.rownum"
	componentRankWin   = "xf.rank"
	componentDenseRank = "xf.denserank"
	componentNTile     = "xf.ntile"
	componentLead      = "xf.lead"
	componentLag       = "xf.lag"
	componentFirst     = "xf.first"
	componentLast      = "xf.last"
	componentSplit     = "xf.split"
	componentDTParse   = "xf.dt.parse"
	componentDTFormat  = "xf.dt.format"
	componentDTAdd     = "xf.dt.add"
	componentDTBin     = "xf.dt.bin"
	componentDTDiff    = "xf.dt.diff"
	componentDTEpoch   = "xf.dt.epoch"
	componentNumAbs    = "xf.num.abs"
	componentNumBucket = "xf.num.bucketize"
	componentNumLog    = "xf.num.log"
	componentNumMod    = "xf.num.mod"
	componentNumPower  = "xf.num.power"
	componentNumRound  = "xf.num.round"
	componentNumSqrt   = "xf.num.sqrt"
	componentDTExtract = "xf.dt.extract"
	componentDTTrunc   = "xf.dt.trunc"
	componentDTTZ      = "xf.dt.tz"
	componentToColumns = "xf.text.tocolumns"
	componentConcat    = "xf.concat"
	componentFormat    = "xf.format"
	componentTextMatch = "xf.text.match"
	componentSimilar   = "xf.text.similarity"
	componentPadding   = "xf.text.padding"
	componentReverse   = "xf.text.reverse"
	componentRepeat    = "xf.text.repeat"
	componentSlug      = "xf.text.slug"
	componentStripHTML = "xf.text.strip_html"
	componentBase64    = "xf.text.base64"
	componentURLParse  = "xf.url.parse"
	componentReplace   = "xf.text.replace"
	componentMatchRE   = "xf.regex.match"
	componentExtractRE = "xf.regex.extract"
	componentReplaceRE = "xf.regex"
	componentHash      = "xf.hash"
	componentTrim      = "xf.trim"
	componentCase      = "xf.case"
	componentLength    = "xf.length"
	componentSubstring = "xf.substring"
	componentSessions  = "xf.sessionize"
	componentCount     = "xf.count"
	componentJoin      = "xf.join"
	componentCrossJoin = "xf.join.cross"
	componentLookup    = "xf.lookup"
	componentSemi      = "xf.semi"
	componentAnti      = "xf.anti"
	componentUnion     = "xf.union"
	componentUnionAll  = "xf.unionall"
	componentIntersect = "xf.intersect"
	componentExcept    = "xf.except"
	componentMap       = "xf.map"
	componentSort      = "xf.sort"
	componentTopN      = "xf.topn"
	componentFillPrev  = "xf.fill_forward"
	componentFillNext  = "xf.fill_backward"
	componentFillValue = "xf.fill_constant"
	componentRank      = "xf.rank.filter"
	componentSkip      = "xf.skip"
	componentSample    = "xf.sample"
	componentLua       = "xf.lua"
	componentAssert    = "qa.assert"
)

type nodeOutput struct {
	tables  map[string]*table.Table
	warning string
}

type executor func(context.Context, *execution, int, map[string]inputTable) (nodeOutput, error)

// Runner хранит реестр исполнителей и общий лимит источников для своих запусков.
type Runner struct {
	// ReadDataset получает таблицу опубликованного набора для узла отчёта.
	ReadDataset func(context.Context, uuid.UUID, dsl.Node, []params.Decl, params.Values) (*table.Table, string, error)
	config      Config
	executors   map[string]executor
	engine      *evaluator.Engine
	slots       chan struct{}
}

// New связывает компоненты источников с коллекторами и регистрирует обработчики графа.
func New(
	config Config,
	fetchers map[string]collector.SourceFetcher,
) (*Runner, error) {
	if err := config.DuckDB.Validate(); err != nil {
		return nil, err
	}

	if config.SourceParallelism < 0 {
		return nil, errors.New("source parallelism must be non-negative")
	}

	if config.SourceParallelism == 0 {
		config.SourceParallelism = collector.SourceParallelism
	}

	if config.Log == nil {
		config.Log = slog.Default()
	}

	engine, err := evaluator.NewEngine()
	if err != nil {
		return nil, err
	}

	executors := map[string]executor{
		"xf.sql":           executeSQL,
		componentCast:      executeColumns,
		componentAddColumn: executeColumns,
		componentUUID:      executeColumns,
		componentDTNow:     executeColumns,
		componentSurrogate: executeColumns,
		componentCoalesce:  executeColumns,
		componentCompare:   executeColumns,
		componentFilter:    executeColumns,
		componentDistinct:  executeColumns,
		componentGroupBy:   executeColumns,
		componentRollup:    executeColumns,
		componentCube:      executeColumns,
		componentQuantile:  executeColumns,
		componentAggWin:    executeColumns,
		componentRunning:   executeColumns,
		componentRowNum:    executeColumns,
		componentRankWin:   executeColumns,
		componentDenseRank: executeColumns,
		componentNTile:     executeColumns,
		componentLead:      executeColumns,
		componentLag:       executeColumns,
		componentFirst:     executeColumns,
		componentLast:      executeColumns,
		componentSessions:  executeColumns,
		componentSplit:     executeColumns,
		componentDTParse:   executeColumns,
		componentDTFormat:  executeColumns,
		componentDTAdd:     executeColumns,
		componentDTBin:     executeColumns,
		componentDTDiff:    executeColumns,
		componentDTEpoch:   executeColumns,
		componentNumAbs:    executeColumns,
		componentNumBucket: executeColumns,
		componentNumLog:    executeColumns,
		componentNumMod:    executeColumns,
		componentNumPower:  executeColumns,
		componentNumRound:  executeColumns,
		componentNumSqrt:   executeColumns,
		componentDTExtract: executeColumns,
		componentDTTrunc:   executeColumns,
		componentDTTZ:      executeColumns,
		componentToColumns: executeColumns,
		componentConcat:    executeColumns,
		componentFormat:    executeColumns,
		componentTextMatch: executeColumns,
		componentSimilar:   executeColumns,
		componentPadding:   executeColumns,
		componentReverse:   executeColumns,
		componentRepeat:    executeColumns,
		componentSlug:      executeColumns,
		componentStripHTML: executeColumns,
		componentBase64:    executeColumns,
		componentURLParse:  executeColumns,
		componentReplace:   executeColumns,
		componentMatchRE:   executeColumns,
		componentExtractRE: executeColumns,
		componentReplaceRE: executeColumns,
		componentHash:      executeColumns,
		componentTrim:      executeColumns,
		componentCase:      executeColumns,
		componentLength:    executeColumns,
		componentSubstring: executeColumns,
		componentCount:     executeColumns,
		componentJoin:      executeJoin,
		componentCrossJoin: executeJoin,
		componentLookup:    executeJoin,
		componentSemi:      executeJoin,
		componentAnti:      executeJoin,
		componentUnion:     executeSet,
		componentUnionAll:  executeSet,
		componentIntersect: executeSet,
		componentExcept:    executeSet,
		componentMap:       executeMap,
		componentSort:      executeColumns,
		componentTopN:      executeColumns,
		componentSkip:      executeColumns,
		componentRank:      executeColumns,
		componentFillPrev:  executeColumns,
		componentFillNext:  executeColumns,
		componentFillValue: executeColumns,
		componentSample:    executeColumns,
		"xf.project":       executeFields,
		"xf.dropcol":       executeFields,
		"xf.reorder":       executeFields,
		"xf.rename":        executeFields,
		"xf.lua":           executeLua,
		"qa.assert":        executeAssert,
	}
	for _, def := range component.All() {
		if def.Kind == component.Source {
			executors[def.Name] = sourceExecutor(
				fetchers[def.Name],
				def.Connection,
			)
		}
	}

	return &Runner{
		config: config, executors: executors, engine: engine,
		slots: make(chan struct{}, config.SourceParallelism),
	}, nil
}

type runTarget struct {
	nodes       []string
	dashboard   bool
	nodeTimeout time.Duration
	dataset     bool
	inputs      map[string]*table.Table
}

func (target *runTarget) dataOnly() bool {
	return target != nil && (target.dataset || target.dashboard)
}

type execution struct {
	datasetActor uuid.UUID
	decls        []params.Decl
	runner       *Runner
	runID        uuid.UUID
	runTime      time.Time
	nodes        []graphNode
	session      *duck.Session
	connections  connection.Provider
	period       Period
	params       map[string]any
	paramRow     *table.Table
	scripts      map[string]string
	secrets      map[string]collector.SourceSecret
	preview      bool
	dashboard    *runTarget
	dataOnly     bool
	sampleInputs map[string][]byte
}

type graphNode struct {
	node      dsl.Node
	kind      component.Kind
	inputs    []int
	result    *NodeResult
	telemetry *models.RunNodeTelemetry
}

// Unstarted возвращает состояния узлов при остановке до открытия рабочей БД.
func (r *Runner) Unstarted(ctx context.Context, snap Snapshot) *Result {
	var target *runTarget

	if snap.OptionsParam != "" {
		if source := snap.DSL.ParameterOptions(
			snap.OptionsParam,
		); source != nil {
			target = &runTarget{nodes: []string{source.Node}}
		}
	}

	_, result, err := plan(snap.DSL.Nodes, target, snap.ViewNode)
	if err != nil {
		return nil
	}

	result.RunID = snap.RunID
	r.observeTelemetry(ctx, result)

	return result
}

// Run исполняет нужные узлы принятого графа и возвращает частичный результат при ошибке узла.
func (r *Runner) Run(
	ctx context.Context,
	snap Snapshot,
) (*Result, error) {
	return r.run(ctx, snap, nil)
}

func (r *Runner) run(
	ctx context.Context,
	snap Snapshot,
	target *runTarget,
) (result *Result, err error) {
	if snap.RunTime.IsZero() {
		snap.RunTime = time.Now()
	}

	var optionsSource *params.OptionsFrom

	if snap.OptionsParam != "" {
		optionsSource = snap.DSL.ParameterOptions(snap.OptionsParam)
		if optionsSource == nil {
			return nil, errors.New("parameter has no options source")
		}

		target = &runTarget{nodes: []string{optionsSource.Node}}
	}

	nodes, result, err := plan(snap.DSL.Nodes, target, snap.ViewNode)
	if err != nil {
		return nil, err
	}

	result.RunID = snap.RunID
	defer r.observeTelemetry(ctx, result)

	if ctxErr := ctx.Err(); ctxErr != nil {
		return result, ctxErr
	}

	workdir, err := r.openWorkspace(snap.RunID)
	if err != nil {
		return result, fmt.Errorf("create report workspace: %w", err)
	}

	defer func() {
		if cleanupErr := os.RemoveAll(workdir); cleanupErr != nil {
			err = errors.Join(
				err,
				fmt.Errorf("remove report workspace: %w", cleanupErr),
			)
		}
	}()

	var finish func() error

	if r.config.WorkspaceMaxBytes > 0 {
		ctx, finish = watchWorkspace(ctx, workdir, r.config.WorkspaceMaxBytes)
	}

	session, err := duck.NewSession(ctx, workdir, r.config.DuckDB)
	if session != nil {
		defer func() {
			if closeErr := session.Close(); closeErr != nil {
				err = errors.Join(
					err,
					fmt.Errorf("close report DuckDB: %w", closeErr),
				)
			}
		}()
	}

	if finish != nil {
		defer func() {
			// Check before closing DuckDB, which can remove spill files.
			if workspaceErr := finish(); workspaceErr != nil {
				err = errors.Join(err, workspaceErr)
			}
		}()
	}

	if err != nil {
		return result, fmt.Errorf("open report DuckDB: %w", err)
	}

	values := make(map[string]any, len(snap.Params.Values)+2)
	maps.Copy(values, snap.Params.Values)

	if snap.DSL.UsesPeriod {
		values["period_from"] = snap.Period.From
		values["period_to"] = snap.Period.To
	}

	dataOnly := target.dataOnly()
	run := execution{
		datasetActor: snap.DatasetActor,
		decls:        snap.DSL.Parameters,
		runner:       r,
		runID:        snap.RunID,
		runTime:      snap.RunTime,
		nodes:        nodes,
		session:      session,
		period:       snap.Period,
		connections: connection.NewStaticProvider(
			snap.Connections,
		),
		params:   values,
		paramRow: parameterTable(snap),
		scripts:  snap.Scripts,
		secrets:  snap.Secrets,
		preview:  target != nil && !dataOnly && snap.OptionsParam == "",
		dataOnly: dataOnly,
	}

	if target != nil && target.dashboard {
		run.dashboard = target
	}

	if run.preview {
		run.sampleInputs = snap.SampleInputs
	}

	if dataOnly {
		if bindErr := target.bindDatasetInputs(nodes); bindErr != nil {
			return result, bindErr
		}
	}

	if collectErr := run.collect(ctx); collectErr != nil {
		return result, collectErr
	}

	if processErr := run.process(ctx); processErr != nil {
		return result, processErr
	}

	if dataOnly {
		return result, nil
	}

	if optionsSource != nil {
		result.Options, err = run.parameterOptions(ctx, optionsSource)

		return result, err
	}

	result.FinalTables, err = run.prepareSinks(ctx)
	if err != nil {
		return result, err
	}

	if !run.preview && !snap.IgnoreEvaluate {
		approved, evalErr := r.engine.EvaluateTables(
			ctx, result.FinalTables, snap.DSL.Evaluation, run.params,
		)
		if evalErr != nil {
			return result, &NodeError{
				Code:    "evaluation_failed",
				Message: "Не удалось вычислить условие отчёта.",
				cause:   evalErr,
			}
		}

		result.Skipped = !approved
	}

	return result, run.renderSinks(ctx, snap, result)
}

func plan(
	nodes []dsl.Node,
	target *runTarget,
	viewNode string,
) ([]graphNode, *Result, error) {
	result := &Result{
		Nodes:     make(map[string]*NodeResult, len(nodes)),
		Telemetry: make([]models.RunNodeTelemetry, len(nodes)),
	}
	indexes := make(map[string]int, len(nodes))
	planned := make([]graphNode, len(nodes))

	checks := (target == nil || target.dataOnly()) && viewNode == ""

	var needed []int

	for i, node := range nodes {
		if _, exists := indexes[node.ID]; exists || node.ID == "" {
			return nil, nil, errors.New(
				"graph has an empty or duplicate node ID",
			)
		}

		def, ok := component.Lookup(node.Component)
		if !ok {
			return nil, nil, errors.New("graph has an unknown component")
		}

		state := &NodeResult{Status: Pruned}

		result.Nodes[node.ID] = state
		indexes[node.ID] = i

		telemetry := &result.Telemetry[i]

		telemetry.NodeID = node.ID
		telemetry.Component = def.Name
		telemetry.State = string(Pruned)
		planned[i] = graphNode{
			node: node, kind: def.Kind, result: state, telemetry: telemetry,
		}

		if target == nil && def.Kind == component.Sink ||
			checks && def.Kind == component.Check {
			needed = append(needed, i)
		}
	}

	if viewNode != "" {
		index, ok := indexes[viewNode]
		if !ok || planned[index].kind != component.Sink {
			return nil, nil, errors.New("graph has no live output")
		}
	}

	if target != nil {
		for _, id := range target.nodes {
			index, ok := indexes[id]
			if !ok {
				return nil, nil, errors.New("graph has no preview target")
			}

			needed = append(needed, index)
		}
	}

	for i := range planned {
		for _, id := range nodes[i].Inputs {
			input, ok := indexes[id]
			if !ok {
				return nil, nil, errors.New(
					"graph refers to an unknown input node",
				)
			}

			planned[i].inputs = append(planned[i].inputs, input)
		}
	}

	for len(needed) > 0 {
		i := needed[len(needed)-1]

		needed = needed[:len(needed)-1]

		if planned[i].result.Status == Pruned {
			planned[i].result.Status = Pending
			planned[i].telemetry.State = telemetryCancelled
			needed = append(needed, planned[i].inputs...)
		}
	}

	return planned, result, nil
}

func (r *execution) collect(ctx context.Context) error {
	group, collectCtx := errgroup.WithContext(ctx)
	for i, node := range r.nodes {
		if node.kind != component.Source || node.result.Status != Pending {
			continue
		}

		group.Go(func() error {
			// Вложенный граф сам занимает слоты для своих коллекторов.
			if node.node.Component == dsl.DatasetSource {
				return r.execute(collectCtx, i)
			}

			select {
			case <-collectCtx.Done():
				return nil
			case r.runner.slots <- struct{}{}:
				defer func() { <-r.runner.slots }()
			}

			if collectCtx.Err() != nil {
				return nil
			}

			return r.execute(collectCtx, i)
		})
	}

	if err := group.Wait(); err != nil {
		return err
	}

	return ctx.Err()
}
