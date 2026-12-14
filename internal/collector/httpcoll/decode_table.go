package httpcoll

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"support_bot/internal/collector"
	"support_bot/internal/export/table"
)

func decodeTable(
	opts options,
	contentType string,
	body []byte,
) (*table.Table, error) {
	format, err := responseFormat(opts.Format, contentType)
	if err != nil {
		return nil, err
	}

	var (
		order collector.ColumnOrder
		rows  []map[string]any
	)

	switch format {
	case formatJSON:
		rows, err = orderedJSON(body, opts.Root, &order)
	case formatNDJSON:
		rows, err = orderedNDJSON(body, &order)
	case formatCSV:
		rows, err = decodeCSV(body, opts.Delimiter, &order)
	case formatXLSX:
		rows, err = decodeXLSX(body, opts.Sheet, &order)
	case formatXML:
		rows, err = decodeXML(body, opts.Root, &order)
	case formatYAML:
		rows, err = orderedYAML(body, opts.Root, &order)
	default:
		rows, err = decode(
			format,
			contentType,
			opts.Root,
			opts.Delimiter,
			opts.Sheet,
			body,
		)
	}

	if err != nil {
		return nil, err
	}

	return table.FromMaps(rows, order.Names)
}

func orderedJSON(
	body []byte,
	root string,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	var raw json.RawMessage

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode json: %w", err)
	}

	if root != "" {
		for key := range strings.SplitSeq(root, ".") {
			var fields map[string]json.RawMessage

			if err := json.Unmarshal(
				raw,
				&fields,
			); err != nil ||
				fields[key] == nil {
				return nil, fmt.Errorf("json root %q not found", root)
			}

			raw = fields[key]
		}
	}

	items := []json.RawMessage{raw}
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
	}

	rows := make([]map[string]any, 0, len(items))
	for _, item := range items {
		row, err := collector.JSONRow(item, "value", order, "")
		if err != nil {
			return nil, err
		}

		rows = append(rows, row)
	}

	return rows, nil
}

func orderedNDJSON(
	body []byte,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), len(body)+1)

	var rows []map[string]any

	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}

		if bytes.Equal(line, []byte("null")) {
			rows = append(rows, map[string]any{})

			continue
		}

		if line[0] != '{' {
			return nil, fmt.Errorf("ndjson line %d: expected JSON object", n)
		}

		row, err := collector.JSONRow(line, "value", order, "")
		if err != nil {
			return nil, fmt.Errorf("ndjson line %d: %w", n, err)
		}

		rows = append(rows, row)
	}

	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read ndjson: %w", err)
	}

	return rows, nil
}
