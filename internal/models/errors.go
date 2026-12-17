package models

import (
	"errors"
	"fmt"
)

// Ошибки описывают типовые результаты операций с доменными объектами.
var (
	// ErrNotFound означает, что запрошенный объект не найден.
	ErrNotFound = errors.New("ErrNotFound")
	// ErrInternal означает внутренний сбой при работе с объектом.
	ErrInternal = errors.New("InternalError")
	// ErrAlreadyExist означает, что объект с теми же ключевыми данными уже существует.
	ErrAlreadyExist = errors.New("AlreadyExist")
	// ErrLinkExpired означает, что срок действия ссылки истёк.
	ErrLinkExpired = errors.New("LinkExpired")
)

// VersionConflictError означает, что ревизия записи не совпала с ожидаемой.
type VersionConflictError struct {
	// Current содержит актуальную версию записи при конфликте обновления.
	Current int64
}

// Error возвращает текст ошибки конфликта версий.
func (e *VersionConflictError) Error() string {
	return fmt.Sprintf("version conflict: current revision %d", e.Current)
}
