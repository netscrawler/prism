package document

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"prism/internal/export/expr"
	"prism/internal/export/format"
	"prism/internal/export/table"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
)

type resolver struct {
	preview  *previewState
	tables   map[string]table.Table
	pageCtx  PageContext
	env      *cel.Env
	bindings map[string]any
	clicks   clickMode
	clickErr error
	linkErr  error
}

func (r *resolver) interpolate(
	ctx context.Context,
	text string,
	rewrite func(string) string,
) (string, error) {
	value, err := expr.Interpolate(text, func(source string) (string, error) {
		value, err := r.evaluate(ctx, source)
		if err == nil && rewrite != nil {
			value = rewrite(value)
		}

		return value, err
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}

		return "", blockFailure("Не удалось вычислить подстановку CEL.")
	}

	return value, nil
}

var markdownMarker = regexp.MustCompile(`\x00\d+\x01`)

func (r *resolver) interpolateMarkdown(
	ctx context.Context,
	text string,
) (*TextView, error) {
	if !strings.Contains(text, "${") {
		return &TextView{Text: text}, nil
	}

	reserved := make(map[string]bool)
	for _, marker := range markdownMarker.FindAllString(text, -1) {
		reserved[marker] = true
	}

	var replacements []string

	next := 0

	source, err := r.interpolate(ctx, text, func(value string) string {
		for {
			// Управляющий символ не даёт подстановке стать частью URL.
			marker := "\x00" + strconv.Itoa(next) + "\x01"
			next++

			if !reserved[marker] {
				replacements = append(replacements, marker, value)

				return marker
			}
		}
	})
	if err != nil {
		return nil, err
	}

	replace := strings.NewReplacer(replacements...)
	blocks := ParseMarkdown(source)

	for _, block := range blocks {
		for _, item := range block.Items {
			for i := range item {
				item[i].Text = replace.Replace(item[i].Text)
			}
		}
	}

	return &TextView{Text: replace.Replace(source), markdown: blocks}, nil
}

func (r *resolver) evaluate(
	ctx context.Context,
	source string,
) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	if r.env == nil {
		if err := r.prepareSubstitutions(ctx); err != nil {
			return "", err
		}
	}

	ast, issues := r.env.Compile(source)
	if err := issues.Err(); err != nil {
		return "", err
	}

	program, err := r.env.Program(ast, cel.InterruptCheckFrequency(100))
	if err != nil {
		return "", err
	}

	result, _, err := program.ContextEval(ctx, r.bindings)
	if err != nil {
		return "", err
	}

	if result == types.NullValue {
		return "", nil
	}

	return format.FormatValue(
		result.Value(),
		format.Spec{},
		r.pageCtx.Location,
	), nil
}

func (r *resolver) prepareSubstitutions(ctx context.Context) error {
	tables := make(map[string][]map[string]any, len(r.tables))
	names := make([]string, 0, len(r.tables))

	for name, input := range r.tables {
		if _, err := indexTable(ctx, input); err != nil {
			return err
		}

		rows, err := tableCELRows(ctx, input.Columns, input.Rows)
		if err != nil {
			return err
		}

		tables[name] = rows
		names = append(names, name)
	}

	env, err := expr.SubstEnv(names)
	if err != nil {
		return err
	}

	bindings := map[string]any{
		"period_from": r.pageCtx.PeriodFrom,
		"period_to":   r.pageCtx.PeriodTo,
		"params":      r.pageCtx.Params,
		"report":      expr.Report{Title: r.pageCtx.Title},
		"run":         expr.Run{Time: r.pageCtx.RunTime},
		"tables":      tables,
	}
	for name, rows := range tables {
		if _, reserved := bindings[name]; !reserved {
			bindings[name] = rows
		}
	}

	r.env = env
	r.bindings = bindings

	return nil
}
