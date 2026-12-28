// Package dsl описывает граф и настройки отчёта второй версии.
package dsl

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"

	"prism/internal/export/layout"
	"prism/internal/params"
)

const (
	// Version — версия DSL, которую принимает Parse.
	Version = 2

	maxXUIBytes    = 256 << 10
	maxFieldErrors = 100
	defaultPeriod  = "today"

	defaultHistoryDays        = 90
	defaultHistoryMaxVersions = 200
	maxHistoryDays            = 3650
	maxHistoryVersions        = 10000
	defaultLiveCacheTTL       = 10
	maxLiveCacheTTL           = 1440
)

// Report задаёт граф отчёта и ссылки на общие сущности по имени.
type Report struct {
	SchemaVersion int            `json:"schema_version"`
	Name          string         `json:"name"`
	Title         string         `json:"title"`
	Active        bool           `json:"active"`
	Evaluation    string         `json:"evaluation"`
	Dedup         bool           `json:"dedup"`
	UsesPeriod    bool           `json:"uses_period"`
	DefaultPeriod string         `json:"default_period"`
	History       History        `json:"history,omitzero"`
	Live          Live           `json:"live,omitzero"`
	Parameters    []params.Decl  `json:"parameters,omitempty"`
	Nodes         []Node         `json:"nodes"`
	Recipients    []string       `json:"recipients,omitempty"`
	Crons         []string       `json:"crons,omitempty"`
	XUI           jsontext.Value `json:"x-ui,omitempty"`
}

// ParameterOptions возвращает источник вариантов объявленного параметра.
func (r Report) ParameterOptions(name string) *params.OptionsFrom {
	for _, decl := range r.Parameters {
		if decl.Name == name {
			return decl.OptionsFrom
		}
	}

	return nil
}

// History задаёт срок и число сохраняемых версий каждого дашборда отчёта.
type History struct {
	Days        int `json:"days"`
	MaxVersions int `json:"max_versions"`
}

// Live задаёт доступность живого дашборда и срок свежести результата.
type Live struct {
	Enabled         bool `json:"enabled"`
	CacheTTLMinutes int  `json:"cache_ttl_minutes"`
}

// Node описывает одну операцию графа.
type Node struct {
	ID         string         `json:"id"`
	Component  string         `json:"component"`
	Inputs     []string       `json:"inputs,omitempty"`
	Output     string         `json:"output,omitempty"`
	Connection string         `json:"connection,omitempty"`
	Properties jsontext.Value `json:"properties"`
}

// EffectiveOutput возвращает заданное имя таблицы либо ID узла.
func (n Node) EffectiveOutput() string {
	return cmp.Or(n.Output, n.ID)
}

// FieldError указывает на ошибку DSL по пути JSON Pointer.
type FieldError = layout.FieldError

var errJSONType = errors.New("invalid JSON type")

var strictTypes = json.WithUnmarshalers(json.UnmarshalFromFunc(checkType))

func checkType(dec *jsontext.Decoder, target any) error {
	// Ограничения на сырые значения параметров задаёт схема.
	_, raw := target.(*jsontext.Value)
	kind := dec.PeekKind()

	if kind == 'n' || (raw && kind != '{' &&
		!jsontext.Pointer("/parameters").Contains(dec.StackPointer()) &&
		!jsontext.Pointer("/materialization").Contains(dec.StackPointer())) {
		return errJSONType
	}

	return errors.ErrUnsupported
}

// Parse читает структуру DSL v2, сохраняет сырые JSON-объекты и применяет значения по умолчанию.
func Parse(raw []byte) (Report, error) {
	report := Report{
		UsesPeriod:    true,
		DefaultPeriod: defaultPeriod,
		History: History{
			Days:        defaultHistoryDays,
			MaxVersions: defaultHistoryMaxVersions,
		},
		Live: Live{CacheTTLMinutes: defaultLiveCacheTTL},
	}
	if err := json.Unmarshal(
		raw,
		&report,
		json.RejectUnknownMembers(true),
		strictTypes,
	); err != nil {
		return Report{}, decodeError(err)
	}

	if issue := checkEnvelope(report.SchemaVersion, report.XUI); issue != nil {
		return Report{}, *issue
	}

	return report, nil
}

func checkEnvelope(version int, xui jsontext.Value) *FieldError {
	if version != Version {
		return &FieldError{
			Path:    "/schema_version",
			Code:    "invalid_schema_version",
			Message: "Требуется версия DSL 2.",
		}
	}

	if len(xui) > maxXUIBytes {
		return &FieldError{
			Path:    "/x-ui",
			Code:    "x_ui_too_large",
			Message: "Размер x-ui превышает 256 КиБ.",
		}
	}

	return nil
}

func decodeError(err error) FieldError {
	if syntax, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		issue := FieldError{
			Path:    string(syntax.JSONPointer),
			Code:    "invalid_json",
			Message: "Некорректный JSON.",
		}
		if errors.Is(syntax.Err, jsontext.ErrDuplicateName) {
			issue.Code = "duplicate_field"
			issue.Message = "Поле встречается несколько раз."
		}

		return issue
	}

	if semantic, ok := errors.AsType[*json.SemanticError](err); ok {
		issue := FieldError{
			Path:    string(semantic.JSONPointer),
			Code:    "invalid_type",
			Message: "Недопустимый тип значения.",
		}
		if errors.Is(semantic.Err, json.ErrUnknownName) {
			issue.Code = "unknown_field"
			issue.Message = "Неизвестное поле."
		}

		return issue
	}

	return FieldError{Code: "invalid_json", Message: "Некорректный JSON."}
}
