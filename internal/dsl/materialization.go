package dsl

import (
	"encoding/json"
	"errors"
	"fmt"

	"prism/internal/models"
	"prism/internal/params"

	"github.com/google/uuid"
)

// DatasetMaterialization задаёт источник комбинаций параметров и обновление готовых таблиц.
type DatasetMaterialization struct {
	Cron          string                       `json:"cron,omitempty"`
	OnError       string                       `json:"on_error,omitempty"`
	MaxAgeSeconds int                          `json:"max_age_seconds,omitzero"`
	Combinations  []map[string]json.RawMessage `json:"combinations,omitempty"`
	Dictionary    *MaterializationDictionary   `json:"dictionary,omitempty"`
	Dataset       *MaterializationSource       `json:"dataset,omitempty"`
}

// MaterializationDictionary сопоставляет параметрам колонки встроенного справочника.
type MaterializationDictionary struct {
	Rows    []map[string]json.RawMessage `json:"rows"`
	Columns map[string]string            `json:"columns"`
}

// MaterializationSource выбирает таблицу публикации и колонки для параметров.
type MaterializationSource struct {
	ID      uuid.UUID         `json:"dataset_id"`
	Table   string            `json:"table"`
	Version *int              `json:"version,omitempty"`
	Columns map[string]string `json:"columns"`
}

func materializationSchema(seconds, policy schema) schema {
	rows := schema{
		typeKey:    arrayType,
		"minItems": 1,
		itemsKey: schema{
			typeKey: objectType,
			additionalKey: schema{
				typeKey: []string{stringType, numberType, booleanType},
			},
		},
	}
	columns := schema{
		typeKey:         objectType,
		"minProperties": 1,
		additionalKey:   resourceNameSchema(),
	}
	result := objectSchema(schema{
		"cron":            schema{typeKey: stringType, minLengthKey: 1},
		"on_error":        policy,
		"max_age_seconds": seconds,
		"combinations":    rows,
		"dictionary": objectSchema(
			schema{"rows": rows, columnsKey: columns},
			"rows",
			columnsKey,
		),
		"dataset": objectSchema(schema{
			"dataset_id": schema{
				typeKey:    stringType,
				patternKey: `^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`,
				notKey:     schema{constKey: uuid.Nil.String()},
			},
			tableKey:   schema{typeKey: stringType, minLengthKey: 1},
			"version":  schema{typeKey: integerType, minimumKey: 1},
			columnsKey: columns,
		}, "dataset_id", tableKey, columnsKey),
	})

	result[oneOfKey] = []schema{
		{requiredKey: []string{"combinations"}},
		{requiredKey: []string{"dictionary"}},
		{requiredKey: []string{"dataset"}},
	}

	return result
}

// StaticCombinations возвращает значения параметров для явного списка или справочника.
func (m *DatasetMaterialization) StaticCombinations() []map[string]json.RawMessage {
	if m.Dictionary == nil {
		return m.Combinations
	}

	rows := make([]map[string]json.RawMessage, len(m.Dictionary.Rows))
	for i, row := range m.Dictionary.Rows {
		rows[i] = make(map[string]json.RawMessage, len(m.Dictionary.Columns))
		for name, col := range m.Dictionary.Columns {
			rows[i][name] = row[col]
		}
	}

	return rows
}

func (d Dataset) validateMaterialization() error {
	m := d.Materialization
	if d.Cache != nil {
		return errors.New("кеш и материализация несовместимы")
	}

	if (m.OnError == DatasetLastSuccess) != (m.MaxAgeSeconds > 0) {
		return errors.New(
			"укажите предельный возраст только для выдачи последнего успеха",
		)
	}

	if m.Cron != "" {
		if _, err := models.ParseCron(m.Cron); err != nil {
			return errors.New("проверьте расписание обновления")
		}
	}

	var columns map[string]string

	if m.Dataset != nil {
		columns = m.Dataset.Columns
	} else if m.Dictionary != nil {
		columns = m.Dictionary.Columns
	}

	if columns != nil {
		mapped := 0
		for _, decl := range d.Parameters {
			if _, ok := columns[decl.Name]; ok {
				mapped++
			} else if decl.Required && decl.Default == nil {
				return fmt.Errorf(
					"укажите колонку для параметра %q",
					decl.Name,
				)
			}
		}

		if mapped != len(columns) {
			return errors.New(
				"в сопоставлении колонок указан неизвестный параметр",
			)
		}
	}

	for i, row := range m.StaticCombinations() {
		if _, issues := params.Validate(d.Parameters, row); len(issues) > 0 {
			return fmt.Errorf("комбинация %d: %w", i+1, issues[0])
		}
	}

	return nil
}
