package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/params"

	"github.com/jackc/pgx/v5"
)

func checkDashboardTargets(
	ctx context.Context,
	q *sqlcgen.Queries,
	report dsl.Report,
) ([]dsl.FieldError, error) {
	targets := make(map[string]*dsl.Report)

	var fields []dsl.FieldError

	for index, node := range report.Nodes {
		clicks, err := node.DashboardClicks(index)
		if err != nil {
			return nil, fmt.Errorf("read dashboard click actions: %w", err)
		}

		for _, click := range clicks {
			if click.Action.Action != "open_report" {
				continue
			}

			name := click.Action.Report
			if name == report.Name {
				fields = append(fields, dsl.FieldError{
					Path:    string(click.Path.AppendToken("report")),
					Code:    "same_report",
					Message: "Действие open_report должно вести на другой отчёт.",
				})

				continue
			}

			target, cached := targets[name]
			if !cached {
				target, err = dashboardTarget(ctx, q, name)
				if err != nil {
					return nil, err
				}

				targets[name] = target
			}

			fields = append(fields, dashboardTargetIssues(click, target)...)
		}
	}

	return fields, nil
}

func dashboardTarget(
	ctx context.Context,
	q *sqlcgen.Queries,
	name string,
) (*dsl.Report, error) {
	if strings.ContainsRune(name, 0) {
		return nil, nil //nolint:nilnil // Некорректное имя не соответствует отчёту.
	}

	row, err := q.GetAnyReportRowByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // Отчёт отсутствует или архивирован.
	}

	if err != nil {
		return nil, fmt.Errorf("read dashboard target: %w", err)
	}

	report, err := dsl.Parse(row.Dsl)
	if err != nil {
		return nil, fmt.Errorf("read dashboard target DSL: %w", err)
	}

	return &report, nil
}

func dashboardTargetIssues(
	click dsl.DashboardClickReference,
	target *dsl.Report,
) []dsl.FieldError {
	if target == nil {
		return []dsl.FieldError{{
			Path:    string(click.Path.AppendToken("report")),
			Code:    "report_not_found",
			Message: "Целевой отчёт не найден.",
		}}
	}

	var fields []dsl.FieldError

	for name := range click.Action.Params {
		if !slices.ContainsFunc(
			target.Parameters,
			func(decl params.Decl) bool { return decl.Name == name },
		) {
			fields = append(fields, dsl.FieldError{
				Path: string(
					click.Path.AppendToken("params").AppendToken(name),
				),
				Code:    "param_unknown",
				Message: "Параметр не объявлен в целевом отчёте.",
			})
		}
	}

	return fields
}
