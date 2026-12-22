package dto

import (
	"github.com/google/uuid"
)

// LDAPTombstoneResponse задаёт публичные поля записи tombstone.
type LDAPTombstoneResponse struct {
	// ID идентификатор ресурса в строковом представлении.
	ID uuid.UUID `json:"id"`
	// ObjectGUID идентификатор объекта в каталоге LDAP.
	ObjectGUID uuid.UUID `json:"object_guid"`
	// Login логин учётной записи.
	Login string `json:"login"`
	// DeletedAt время удаления в формате ответа API.
	DeletedAt string `json:"deleted_at"`
	// DeletedBy идентификатор удалившего пользователя, если известен.
	DeletedBy *uuid.UUID `json:"deleted_by"`
}
