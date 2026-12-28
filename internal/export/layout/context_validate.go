package layout

import (
	"fmt"
	"strings"
	"sync"

	"prism/internal/export/expr"

	"github.com/google/cel-go/cel"
)

const (
	celCompileCode = "cel_compile"
	templateMarker = "${"
	idSuffix       = "/id"
	tableSuffix    = "/table"
)

var (
	ruleEnv = sync.OnceValues(expr.RuleEnv)
	urlEnv  = sync.OnceValues(expr.URLEnv)
)

// Validate проверяет исходный JSON свойств snk.report и ссылки на таблицы входов.
// Исходные свойства сохраняют неизвестные поля для проверки схемой.
func Validate(properties []byte, inputTables []string) []FieldError {
	_, issues := ParseReport(properties, inputTables)

	return issues
}

// ParseReport возвращает свойства выхода после проверки схемы, привязок и выражений.
func ParseReport(
	properties []byte,
	inputTables []string,
) (Report, []FieldError) {
	report, err := decodeReport(properties)
	if err != nil {
		return Report{}, sortFieldErrors(schemaErrors(nil, err))
	}

	return report, validateContext(report, inputTables)
}

func validateContext(report Report, inputTables []string) []FieldError {
	v := layoutValidator{
		tables:   make(map[string]bool, len(inputTables)),
		blockIDs: make(map[string]bool),
		formats:  make(map[Format]bool),
		substEnv: sync.OnceValues(func() (*cel.Env, error) {
			return expr.SubstEnv(inputTables)
		}),
	}
	for _, name := range inputTables {
		v.tables[name] = true
	}

	v.validateLayout(report.Layout)

	for index, format := range report.Formats {
		if !v.formats[format] {
			v.add(
				fmt.Sprintf("/formats/%d", index),
				"format_empty",
				fmt.Sprintf(
					"Формат %s не поддерживает ни одного блока отчёта.",
					format,
				),
			)
		}
	}

	return sortFieldErrors(v.issues)
}

type layoutValidator struct {
	tables   map[string]bool
	blockIDs map[string]bool
	formats  map[Format]bool
	substEnv func() (*cel.Env, error)
	issues   []FieldError
}

func (v *layoutValidator) validateLayout(layout Layout) {
	v.checkTemplate(v.substEnv, layout.Page.Header, "/layout/page/header")
	v.checkTemplate(v.substEnv, layout.Page.Footer, "/layout/page/footer")
	v.walkRows(layout.Rows, layoutRowsPath)

	tabIDs := make(map[string]bool, len(layout.Tabs))
	for i, tab := range layout.Tabs {
		path := tabPath(i)

		v.checkID(tabIDs, tab.ID, path+idSuffix)
		v.walkRows(tab.Rows, path+"/rows")
	}
}

func tabPath(index int) string {
	return fmt.Sprintf("/layout/tabs/%d", index)
}

func (v *layoutValidator) walkRows(rows []Row, path string) {
	for rowIndex, row := range rows {
		for blockIndex := range row.Blocks {
			blockPath := fmt.Sprintf(
				"%s/%d/blocks/%d",
				path,
				rowIndex,
				blockIndex,
			)

			v.checkBlock(&row.Blocks[blockIndex], blockPath)
		}
	}
}

func (v *layoutValidator) checkBlock(block *Block, path string) {
	v.checkID(v.blockIDs, block.ID, path+idSuffix)
	v.checkTable(block.Table, path+tableSuffix)
	v.checkTemplate(v.substEnv, block.Text, path+"/text")

	for format, supported := range blockDefs[block.Type].Formats {
		if supported {
			v.formats[format] = true
		}
	}

	if block.Spark != nil {
		v.checkTable(block.Spark.Table, path+"/spark/table")
	}

	if block.OnClick != nil {
		v.checkTemplate(urlEnv, block.OnClick.URL, path+"/on_click/url")
	}

	for i, condition := range block.Conditional {
		if condition.When != "" {
			rulePath := fmt.Sprintf("%s/conditional/%d/when", path, i)

			v.checkRule(condition.When, rulePath)
		}
	}
}

func (v *layoutValidator) checkID(seen map[string]bool, id, path string) {
	if seen[id] {
		v.add(path, "duplicate_id", "Идентификатор уже используется.")
	}

	seen[id] = true
}

func (v *layoutValidator) checkTable(name, path string) {
	if name != "" && !v.tables[name] {
		v.add(path, "unknown_table", "Узел не получает эту таблицу на входе.")
	}
}

func (v *layoutValidator) checkRule(source, path string) {
	env, err := ruleEnv()
	if err != nil {
		v.add(path, celCompileCode, "Не удалось создать окружение CEL.")

		return
	}

	_, issues := env.Compile(source)
	if issues.Err() != nil {
		v.add(path, celCompileCode, "Недопустимое выражение CEL в правиле.")
	}
}

func (v *layoutValidator) checkTemplate(
	getEnv func() (*cel.Env, error),
	source, path string,
) {
	if !strings.Contains(source, templateMarker) {
		return
	}

	substitutions, err := expr.ParseSubstitutions(source)
	if err != nil {
		v.add(path, celCompileCode, "Некорректный синтаксис подстановки CEL.")

		return
	}

	env, err := getEnv()
	if err != nil {
		v.add(path, celCompileCode, "Не удалось создать окружение CEL.")

		return
	}

	for i, source := range substitutions {
		_, issues := env.Compile(source)
		if issues.Err() != nil {
			v.add(path, celCompileCode, fmt.Sprintf(
				"Недопустимое выражение CEL в подстановке %d.",
				i+1,
			))
		}
	}
}

func (v *layoutValidator) add(path, code, message string) {
	v.issues = append(
		v.issues,
		FieldError{Path: path, Code: code, Message: message},
	)
}
