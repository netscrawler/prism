package dto

import (
	"prism/internal/auth"
)

// UserCreateRequest содержит данные новой учётной записи.
type UserCreateRequest struct {
	// Login логин учётной записи.
	Login string `json:"login"`
	// DisplayName отображаемое имя пользователя.
	DisplayName string `json:"display_name"`
	// Email адрес электронной почты.
	Email string `json:"email"`
	// Role роль пользователя.
	Role string `json:"role"`
	// Permissions разрешения пользователя.
	Permissions []string `json:"permissions"`
	// Groups группы доступа пользователя.
	Groups []string `json:"groups"`
	// Password пароль для входа.
	Password string `json:"password"`
}

// UserUpdateRequest принимает статус LDAP или полную форму.
type UserUpdateRequest struct {
	// UserUpdateFields создаётся декодером при наличии хотя бы одного поля полной формы.
	*UserUpdateFields

	// Disabled обязателен в обеих формах.
	Disabled *bool `json:"disabled"`
}

// UserUpdateFields содержит обязательные поля полной замены учётки.
type UserUpdateFields struct {
	// DisplayName отображаемое имя пользователя.
	DisplayName *string `json:"display_name"`
	// Email адрес электронной почты.
	Email *string `json:"email"`
	// Role роль пользователя.
	Role *string `json:"role"`
	// Permissions разрешения пользователя.
	Permissions []string `json:"permissions"`
	// Groups группы доступа пользователя.
	Groups []string `json:"groups"`
}

// User представляет учётную запись в HTTP-ответе.
type User struct {
	// ID идентификатор ресурса в строковом представлении.
	ID string `json:"id"`
	// Login логин учётной записи.
	Login string `json:"login"`
	// DisplayName отображаемое имя пользователя.
	DisplayName string `json:"display_name"`
	// Email адрес электронной почты.
	Email string `json:"email"`
	// Source источник учётной записи.
	Source string `json:"source"`
	// Role роль пользователя.
	Role string `json:"role"`
	// Permissions разрешения пользователя.
	Permissions []string `json:"permissions"`
	// Groups группы доступа пользователя.
	Groups []GroupRef `json:"groups"`
	// Disabled признак отключённой учётной записи.
	Disabled bool `json:"disabled"`
	// Locked признак временной блокировки входа.
	Locked bool `json:"locked"`
	// TelegramLinked признак привязанной учётной записи Telegram.
	TelegramLinked bool `json:"telegram_linked"`
	// LastLoginAt время последнего входа, если он был.
	LastLoginAt *string `json:"last_login_at"`
	// CreatedAt время создания в формате ответа API.
	CreatedAt string `json:"created_at"`
	// Revision номер версии ресурса для условного обновления.
	Revision int64 `json:"revision"`
}

// UserFrom создаёт ответ с данными учётной записи.
func UserFrom(acc auth.AdminAccount) User {
	groups := make([]GroupRef, 0, len(acc.Groups))
	for _, g := range acc.Groups {
		groups = append(groups, GroupRef{ID: g.ID.String(), Name: g.Name})
	}

	out := User{
		ID:             acc.ID.String(),
		Login:          acc.Login,
		DisplayName:    acc.DisplayName,
		Email:          acc.Email,
		Source:         acc.Source,
		Role:           acc.Role,
		Permissions:    auth.EffectivePermissions(acc.Role, acc.Permissions),
		Groups:         groups,
		Disabled:       acc.Disabled,
		Locked:         acc.Locked,
		TelegramLinked: acc.TelegramLinked,
		CreatedAt: acc.CreatedAt.UTC().
			Format(TimeLayout),
		Revision: acc.Revision,
	}
	if !acc.LastLoginAt.IsZero() {
		lastLogin := acc.LastLoginAt.UTC().Format(TimeLayout)

		out.LastLoginAt = &lastLogin
	}

	return out
}
