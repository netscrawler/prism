package layout

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"strings"
)

var blockPathPattern = regexp.MustCompile(
	`^(/layout/(?:tabs/\d+/)?rows/\d+/blocks/\d+)(/.+)$`,
)

// ParsePreview сохраняет сетку и отдельно отмечает блоки, которые нельзя разрешать.
func ParsePreview(
	properties []byte,
	inputTables []string,
) (Report, map[string]*FieldError, error) {
	report, err := decodeReport(properties)

	var issues []FieldError

	preferred := make(map[string]string)

	if err != nil {
		issues = schemaErrors(nil, err)
		// При ошибке схемы decodeReport останавливается до проверки общей ширины и входов.
		decodeBlock := previewDecoder(&issues, preferred)
		if err := json.Unmarshal(
			properties,
			&report,
			json.WithUnmarshalers(decodeBlock),
		); err != nil {
			return Report{}, nil, err
		}

		if err := validateStructure(report.Layout); err != nil {
			issues = schemaErrors(issues, err)
		}
	}

	failures := make(map[string]*FieldError)
	for _, issue := range append(issues, validateContext(report, inputTables)...) {
		match := blockPathPattern.FindStringSubmatch(issue.Path)
		if match == nil {
			return Report{}, nil, issue
		}

		base, field := match[1], match[2]
		switch field {
		case "/id", "/w", "/height_px", "/type", "/table", "/spark/table":
			return Report{}, nil, issue
		}

		// У oneOf есть ошибки и отвергнутых вариантов. Поле внутри выбранного варианта точнее.
		if old := failures[base]; old == nil || field == preferred[base] ||
			strings.Count(field, "/") > strings.Count(old.Path, "/") {
			issue.Path = field
			if issue.Code == schemaErrorCode &&
				strings.HasSuffix(field, "/field") {
				issue.Message = "Укажите поле входной таблицы."
			}

			failures[base] = &issue
		}
	}

	return report, failures, nil
}

func previewDecoder(
	issues *[]FieldError,
	preferred map[string]string,
) *json.Unmarshalers {
	return json.UnmarshalFromFunc(func(dec *jsontext.Decoder, b *Block) error {
		raw, readErr := dec.ReadValue()
		if readErr != nil {
			return readErr
		}

		path := string(dec.StackPointer())
		if decodeErr := json.Unmarshal(raw, b); decodeErr != nil {
			// У неразбираемого блока для проверки сетки и входов нужны только общие поля.
			var frame struct {
				ID    string    `json:"id"`
				Type  BlockType `json:"type"`
				Width int       `json:"w"`
				Table string    `json:"table"`
				Spark *struct {
					Table string `json:"table"`
				} `json:"spark"`
			}

			if frameErr := json.Unmarshal(raw, &frame); frameErr != nil {
				return frameErr
			}

			*b = Block{
				ID:    frame.ID,
				Type:  frame.Type,
				Width: frame.Width,
				Table: frame.Table,
			}
			if frame.Spark != nil {
				b.Spark = &Spark{Table: frame.Spark.Table}
			}

			issue := schemaErrors(nil, decodeErr)[0]

			issue.Path = path + issue.Path
			*issues = append(*issues, issue)
		}

		if def, ok := ChartDefinition(
			b.Kind,
		); ok && len(def.Alternatives) > 0 &&
			b.Series == nil {
			var fields map[string]jsontext.Value

			if err := json.Unmarshal(raw, &fields); err != nil {
				return err
			}

			switch {
			case b.SplitBy != "" && b.Value == "":
				preferred[path] = "/value"
			case b.SplitBy == "" && (fields["split_by"] != nil || fields["value"] != nil):
				preferred[path] = "/split_by"
			}
		}

		return nil
	})
}
