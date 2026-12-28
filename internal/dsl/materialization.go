package dsl

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/params"

	"github.com/google/uuid"
)

// DatasetMaterialization задаёт источник комбинаций параметров и обновление готовых таблиц.
type DatasetMaterialization struct {
	Incremental   map[string]IncrementalLoad   `json:"incremental,omitempty"`
	Cron          string                       `json:"cron,omitempty"`
	OnError       string                       `json:"on_error,omitempty"`
	MaxAgeSeconds int                          `json:"max_age_seconds,omitzero"`
	Combinations  []map[string]json.RawMessage `json:"combinations,omitempty"`
	Dictionary    *MaterializationDictionary   `json:"dictionary,omitempty"`
	Dataset       *MaterializationSource       `json:"dataset,omitempty"`
}

const (
	// DatasetAppend сохраняет все строки очередной порции.
	DatasetAppend = "append"
	// DatasetUpsert заменяет строки с совпавшими ключами.
	DatasetUpsert = "upsert"
	// DatasetLastValue задаёт имя позиции предыдущей успешной загрузки в графе.
	DatasetLastValue = "last_value"
)

// IncrementalLoad задаёт способ объединения порций одной выходной таблицы.
type IncrementalLoad struct {
	Mode   string `json:"mode"`
	Cursor string `json:"cursor"`
	Key    string `json:"key,omitempty"`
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
		"incremental": schema{
			typeKey:         objectType,
			"minProperties": 1,
			additionalKey: objectSchema(schema{
				"mode": schema{
					typeKey: stringType,
					enumKey: []string{DatasetAppend, DatasetUpsert},
				},
				"cursor": resourceNameSchema(),
				"key":    resourceNameSchema(),
			}, "mode", "cursor"),
		},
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

// ExecutionParameters добавляет позицию только в граф, сохраняя публичный контракт набора.
func (d Dataset) ExecutionParameters() ([]params.Decl, error) {
	if d.Materialization == nil || len(d.Materialization.Incremental) == 0 {
		return d.Parameters, nil
	}

	for _, decl := range d.Parameters {
		if table.IdentifierKey(decl.Name) == DatasetLastValue {
			return nil, errors.New(
				"имя last_value зарезервировано для инкрементальной загрузки",
			)
		}
	}

	var cursor table.Type

	matched := 0

	for _, out := range d.Outputs {
		load, ok := d.Materialization.Incremental[out.Table]
		if !ok {
			continue
		}

		matched++

		if (load.Mode == DatasetUpsert) != (load.Key != "") {
			return nil, errors.New(
				"ключ обязателен только для upsert и запрещён для append",
			)
		}

		var kind table.Type

		foundKey := false

		for _, col := range out.Columns {
			if col.Name == load.Cursor {
				kind = col.Type
			}

			if col.Name == load.Key {
				foundKey = true
			}
		}

		if load.Key != "" && !foundKey {
			return nil, fmt.Errorf(
				"в таблице %q не найдена колонка ключа %q",
				out.Table,
				load.Key,
			)
		}

		if kind != table.Integer && kind != table.Date &&
			kind != table.DateTime {
			return nil, fmt.Errorf(
				"в таблице %q укажите колонку позиции типа integer, date или datetime",
				out.Table,
			)
		}

		if cursor != "" && cursor != kind {
			return nil, errors.New(
				"тип позиции должен совпадать у всех инкрементальных выходов",
			)
		}

		cursor = kind
	}

	if matched != len(d.Materialization.Incremental) {
		return nil, errors.New(
			"для инкрементальной загрузки указана неизвестная таблица",
		)
	}

	return append(
		slices.Clip(d.Parameters),
		params.Decl{Name: DatasetLastValue, Type: params.Type(cursor)},
	), nil
}
