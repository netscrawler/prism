package jira

import "support_bot/internal/pkg/funcs"

// Ключи служебных записей в результате поиска Jira.
const (
	// MetaKey отделяет метаданные поиска от задач.
	MetaKey = "_meta"
)

// SearchRPL представляет ответ Jira на JQL-поиск задач.
type SearchRPL struct {
	// Expand перечисляет включённые дополнительные поля.
	Expand string `json:"expand"`
	// StartAt задаёт смещение первой возвращённой задачи.
	StartAt int `json:"startAt"`
	// MaxResults ограничивает размер страницы результатов.
	MaxResults int `json:"maxResults"`
	// Total содержит полное число найденных задач.
	Total int `json:"total"`
	// Issues содержит найденные задачи Jira.
	Issues []map[string]any `json:"issues"`
}

// Flatten переносит поля задач из вложенного объекта fields на верхний уровень.
func (f *SearchRPL) Flatten() {
	for i := range f.Issues {
		f.Issues[i] = funcs.Flatten(f.Issues[i], "fields")
	}
}

// GetMap возвращает запись с метаданными поиска перед строками задач.
func (f *SearchRPL) GetMap() []map[string]any {
	result := make([]map[string]any, 0, len(f.Issues)+1)

	// первая запись — метаданные
	result = append(result, map[string]any{
		MetaKey: map[string]any{
			"total":      f.Total,
			"startAt":    f.StartAt,
			"maxResults": f.MaxResults,
		},
	})

	return result
}
