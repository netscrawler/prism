package dto

import (
	"encoding/json/v2"
	"errors"
	"strings"

	"prism/internal/auth"
)

// GroupRef is the compact group representation embedded in user responses
// and returned to editors in the groups list.
type GroupRef struct {
	// ID идентификатор ресурса в строковом представлении.
	ID string `json:"id"`
	// Name имя ресурса.
	Name string `json:"name"`
}

// GroupRefFrom создаёт краткое представление группы доступа.
func GroupRefFrom(g auth.Group) GroupRef {
	return GroupRef{ID: g.ID.String(), Name: g.Name}
}

// SessionGroup описывает собственную группу без административных сведений.
type SessionGroup struct {
	// ID сохраняется при переименовании.
	ID string `json:"id"`
	// Name — отображаемое имя.
	Name string `json:"name"`
	// Description поясняет назначение группы.
	Description string `json:"description"`
}

// Group представляет группу доступа в HTTP-ответе.
type Group struct {
	// Description поясняет назначение группы.
	Description string `json:"description"`
	// ID идентификатор ресурса в строковом представлении.
	ID string `json:"id"`
	// Name имя ресурса.
	Name string `json:"name"`
	// Revision номер версии ресурса для условного обновления.
	Revision int64 `json:"revision"`
	// CreatedAt время создания в формате ответа API.
	CreatedAt string `json:"created_at"`
}

// GroupFrom создаёт ответ с данными группы доступа.
func GroupFrom(g auth.Group) Group {
	return Group{
		ID:          g.ID.String(),
		Name:        g.Name,
		Description: g.Description,
		Revision:    g.Revision,
		CreatedAt:   g.CreatedAt.UTC().Format(TimeLayout),
	}
}

// GroupDescription отличает пропуск описания при изменении от недопустимого null.
type GroupDescription struct {
	// Value равен nil только при отсутствии поля.
	Value *string
}

// UnmarshalJSON принимает строки, представимые в PostgreSQL text.
func (d *GroupDescription) UnmarshalJSON(raw []byte) error {
	if err := json.Unmarshal(raw, &d.Value); err != nil {
		return err
	}

	if d.Value == nil || strings.ContainsRune(*d.Value, 0) {
		return errors.New("description must be a string without NUL")
	}

	return nil
}

// GroupRequest содержит данные создаваемой или обновляемой группы.
type GroupRequest struct {
	// Description при отсутствии в PUT оставляет прежнее описание.
	Description GroupDescription `json:"description"`
	// Name имя ресурса.
	Name string `json:"name"`
}
