package pipeline

import "support_bot/internal/export/table"

func parameterTable(snap Snapshot) *table.Table {
	decls := snap.DSL.Parameters
	if len(decls) == 0 && !snap.DSL.UsesPeriod {
		return nil
	}

	columns := make([]table.Column, 0, len(decls)+2)
	row := make([]any, 0, len(decls)+2)

	for _, decl := range decls {
		columns = append(columns, table.Column{
			Name: decl.Name,
			Type: table.Type(decl.Type),
		})
		row = append(row, snap.Params.Values[decl.Name])
	}

	if snap.DSL.UsesPeriod {
		columns = append(columns,
			table.Column{Name: "period_from", Type: table.DateTime},
			table.Column{Name: "period_to", Type: table.DateTime},
		)
		row = append(row, snap.Period.From, snap.Period.To)
	}

	return &table.Table{Columns: columns, Rows: [][]any{row}}
}
