package evaluator

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"support_bot/internal/export/table"
	"support_bot/internal/models"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
	"github.com/google/cel-go/ext"
	lru "github.com/hashicorp/golang-lru/v2"
)

// Engine компилирует и выполняет CEL-выражения над данными отчёта.
type Engine struct {
	// env содержит окружение CEL с доступными функциями и переменными.
	env *cel.Env
	// cache хранит скомпилированные CEL-программы по выражению.
	cache *lru.Cache[string, cel.Program]
}

// NewEngine создаёт CEL-окружение с функциями отчётов и кешем скомпилированных программ.
func NewEngine() (*Engine, error) {
	lT1, err := lru.New[string, cel.Program](3)
	if err != nil {
		return nil, fmt.Errorf("unable create cache: (%w)", err)
	}

	opts := []cel.EnvOption{ //nolint:prealloc // append below adds Builtins
		cel.StdLib(),
		ext.Lists(),
		ext.Sets(),
		ext.TwoVarComprehensions(),
		cel.OptionalTypes(),
		cel.Macros(cel.StandardMacros...),
		cel.Variable("period_from", cel.TimestampType),
		cel.Variable("period_to", cel.TimestampType),
		cel.Variable("params", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable(
			"report",
			cel.MapType(
				cel.StringType,
				cel.ListType(
					cel.MapType(cel.StringType, cel.AnyType),
				),
			),
		),
	}

	opts = append(opts, Builtins()...)

	envT1, err := cel.NewEnv(opts...)
	if err != nil {
		return nil, fmt.Errorf("unable create env: (%w)", err)
	}

	return &Engine{
		env:   envT1,
		cache: lT1,
	}, nil
}

// CompileEvaluation проверяет условие отправки в окружении отчётов без вычисления.
func (e *Engine) CompileEvaluation(expression string) error {
	if expression == AlwaysTrueExpr || expression == AlwaysFalseExpr {
		return nil
	}

	ast, issues := e.env.Compile(expression)
	if err := issues.Err(); err != nil {
		return err
	}

	output := ast.OutputType()
	if output != cel.BoolType && output != cel.DynType &&
		output != cel.AnyType {
		return fmt.Errorf("evaluation must return bool, got %s", output)
	}

	return nil
}

// EvalStr вычисляет строку с префиксом = как CEL-выражение, а остальные строки возвращает без изменений.
func (e *Engine) EvalStr(
	ctx context.Context,
	expression string,
	from, to time.Time,
) (string, error) {
	return e.EvalStrWithParams(ctx, expression, from, to, nil)
}

// EvalStrWithParams вычисляет параметр источника в контексте принятого запуска.
func (e *Engine) EvalStrWithParams(
	ctx context.Context,
	expression string,
	from, to time.Time,
	params map[string]any,
) (string, error) {
	if strings.HasPrefix(expression, "=") {
		expression = expression[1:]
	} else {
		return expression, nil
	}

	prg, err := e.getProgram(expression)
	if err != nil {
		return expression, err
	}

	out, _, err := prg.ContextEval(
		ctx,
		map[string]any{"period_from": from, "period_to": to, "params": params},
	)
	if err != nil {
		return expression, err
	}

	return ResultString(out)
}

// Evaluate определяет, разрешает ли CEL-выражение отправку набора данных.
func (e *Engine) Evaluate(
	ctx context.Context,
	data models.Dataset,
	expr string,
) (bool, error) {
	switch expr {
	case AlwaysTrueExpr:
		return true, nil
	case AlwaysFalseExpr:
		return false, nil
	default:
		return e.eval(ctx, expr, map[string]any{
			"report": data,
		})
	}
}

// EvaluateTables проверяет условие над итоговыми таблицами и параметрами запуска.
func (e *Engine) EvaluateTables(
	ctx context.Context,
	tables map[string]*table.Table,
	expr string,
	params map[string]any,
) (bool, error) {
	switch expr {
	case "", "true", AlwaysTrueExpr:
		return true, nil
	case "false", AlwaysFalseExpr:
		return false, nil
	}

	data := make(models.Dataset, len(tables))
	for name, source := range tables {
		rows := make([]map[string]any, len(source.Rows))
		for i, row := range source.Rows {
			if err := ctx.Err(); err != nil {
				return false, err
			}

			if len(row) != len(source.Columns) {
				return false, fmt.Errorf(
					"invalid row width in evaluation table %q",
					name,
				)
			}

			values := make(map[string]any, len(source.Columns))
			for j, column := range source.Columns {
				values[column.Name] = table.ToCEL(column.Type, row[j])
			}

			rows[i] = values
		}

		data[name] = rows
	}

	return e.eval(ctx, expr, map[string]any{"report": data, "params": params})
}

// eval выполняет CEL-программу с переменными и требует логический результат.
func (e *Engine) eval(
	ctx context.Context,
	expr string,
	vars map[string]any,
) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("Engine eval :%w", err)
	}

	prg, err := e.getProgram(expr)
	if err != nil {
		return false, fmt.Errorf(
			"error while compiling program, invalid expr: (%w)",
			err,
		)
	}

	out, _, err := prg.ContextEval(ctx, vars)
	if err != nil {
		return false, fmt.Errorf("evaluating error: (%w)", err)
	}

	ans, err := out.ConvertToNative(reflect.TypeFor[bool]())
	if err != nil {
		return false, fmt.Errorf(
			"undefined output data: (%w), expected boll value",
			err,
		)
	}

	b, ok := ans.(bool)
	if !ok {
		return false, fmt.Errorf(
			"unexpected output type %T, expected bool",
			ans,
		)
	}

	return b, nil
}

// getProgram возвращает программу из LRU-кеша либо компилирует и сохраняет её.
func (e *Engine) getProgram(
	expr string,
) (cel.Program, error) {
	if prg, ok := e.cache.Get(expr); ok {
		return prg, nil
	}

	ast, iss := e.env.Compile(expr)
	if iss != nil {
		return nil, iss.Err()
	}

	prg, err := e.env.Program(ast)
	if err != nil {
		return nil, fmt.Errorf(
			"error while compiling program from ast : %w",
			err,
		)
	}

	e.cache.Add(expr, prg)

	return prg, nil
}

// ResultString преобразует значение CEL в строковое представление.
func ResultString(v ref.Val) (string, error) {
	if v == nil {
		return "", nil
	}

	switch x := v.(type) {
	case types.String:
		return string(x), nil

	case types.Bytes:
		return string(x), nil

	case types.Int:
		return strconv.FormatInt(int64(x), 10), nil

	case types.Uint:
		return strconv.FormatUint(uint64(x), 10), nil

	case types.Double:
		return strconv.FormatFloat(float64(x), 'f', -1, 64), nil

	case types.Bool:
		return strconv.FormatBool(bool(x)), nil

	case types.Timestamp:
		return x.Format(time.RFC3339Nano), nil

	case types.Duration:
		return x.Duration.String(), nil

	case types.Null:
		return "", nil

	case traits.Lister:
		native, err := v.ConvertToNative(reflect.TypeFor[[]any]())
		if err != nil {
			return "", fmt.Errorf("convert list: %w", err)
		}

		b, err := json.Marshal(native)
		if err != nil {
			return "", fmt.Errorf("marshal list: %w", err)
		}

		return string(b), nil

	case traits.Mapper:
		native, err := v.ConvertToNative(reflect.TypeFor[map[string]any]())
		if err != nil {
			return "", fmt.Errorf("convert map: %w", err)
		}

		b, err := json.Marshal(native)
		if err != nil {
			return "", fmt.Errorf("marshal map: %w", err)
		}

		return string(b), nil
	}

	if s, ok := v.(fmt.Stringer); ok {
		return s.String(), nil
	}

	if native, err := v.ConvertToNative(reflect.TypeFor[string]()); err == nil {
		if str, ok := native.(string); ok {
			return str, nil
		}
	}

	if native, err := v.ConvertToNative(reflect.TypeFor[[]byte]()); err == nil {
		if bs, ok := native.([]byte); ok {
			return string(bs), nil
		}
	}

	if native, err := v.ConvertToNative(reflect.TypeFor[any]()); err == nil {
		b, err := json.Marshal(native)
		if err == nil {
			return string(b), nil
		}
	}

	return fmt.Sprint(v.Value()), nil
}
