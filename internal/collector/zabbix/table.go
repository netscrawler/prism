package zabbix

import (
	"encoding/json"

	"support_bot/internal/collector"
	"support_bot/internal/export/table"
)

func resultTable(raw json.RawMessage) (*table.Table, error) {
	items := []json.RawMessage{raw}
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
	}

	var order collector.ColumnOrder

	rows := make([]map[string]any, 0, len(items))
	for _, item := range items {
		row, err := collector.JSONRow(item, "result", &order, "")
		if err != nil {
			return nil, err
		}

		rows = append(rows, row)
	}

	return table.FromMaps(rows, order.Names)
}
