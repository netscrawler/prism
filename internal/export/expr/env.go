// Package expr компилирует выражения и подстановки layout на CEL.
package expr

import (
	"fmt"
	"reflect"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/ext"
)

const (
	rowName   = "row"
	valueName = "value"
	rowsName  = "rows"
)

// Report содержит данные отчёта, доступные подстановкам.
type Report struct {
	Title string `cel:"title"`
}

// Run содержит данные запуска, доступные подстановкам.
type Run struct {
	Time time.Time `cel:"time"`
}

var rowType = cel.MapType(cel.StringType, cel.DynType)

// RuleEnv создаёт окружение правила раскраски с row, value и rows.
func RuleEnv() (*cel.Env, error) {
	return newEnv(
		cel.Variable(rowName, rowType),
		cel.Variable(valueName, cel.DynType),
		cel.Variable(rowsName, cel.ListType(rowType)),
	)
}

// SubstEnv создаёт окружение текстовой подстановки с таблицами входов.
func SubstEnv(inputTables []string) (*cel.Env, error) {
	tableType := cel.ListType(rowType)

	env, err := newEnv(
		ext.NativeTypes(
			reflect.TypeFor[Report](),
			reflect.TypeFor[Run](),
			ext.ParseStructTags(true),
		),
		cel.Variable("period_from", cel.TimestampType),
		cel.Variable("period_to", cel.TimestampType),
		cel.Variable("params", rowType),
		cel.Variable("report", cel.ObjectType("expr.Report")),
		cel.Variable("run", cel.ObjectType("expr.Run")),
		cel.Variable("tables", cel.MapType(cel.StringType, tableType)),
	)
	if err != nil {
		return nil, err
	}

	declared := make(map[string]bool, len(inputTables))
	opts := make([]cel.EnvOption, 0, len(inputTables))

	for _, name := range inputTables {
		if !declared[name] && usableDirectName(env, name) {
			declared[name] = true
			opts = append(opts, cel.Variable(name, tableType))
		}
	}

	return env.Extend(opts...)
}

// URLEnv создаёт окружение подстановки URL с данными нажатой строки.
func URLEnv() (*cel.Env, error) {
	return newEnv(cel.Variable(rowName, rowType))
}

func usableDirectName(env *cel.Env, name string) bool {
	parsed, issues := env.Parse(name)
	if issues.Err() != nil || parsed.NativeRep().Expr().AsIdent() != name {
		return false
	}

	_, issues = env.Check(parsed)

	return issues.Err() != nil
}

func newEnv(opts ...cel.EnvOption) (*cel.Env, error) {
	env, err := cel.NewEnv(append([]cel.EnvOption{
		ext.Lists(),
		ext.Sets(),
		ext.TwoVarComprehensions(),
		cel.OptionalTypes(),
	}, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("create layout CEL environment: %w", err)
	}

	return env, nil
}
