// Package dto contains the JSON wire types used by HTTP handlers.
package dto

import (
	"encoding/json/v2"
	"errors"
	"strings"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
)

// Константы задают ограничения и имена, используемые HTTP-обработчиками.
const (
	// TimeLayout задаёт формат времени в JSON-ответах.
	TimeLayout = "2006-01-02T15:04:05.000Z07:00"
)

// LoginRequest содержит учётные данные для входа.
type LoginRequest struct {
	// Login логин учётной записи.
	Login string `json:"login"`
	// Password пароль для входа.
	Password string `json:"password"`
}

// ChangePasswordRequest содержит текущий и новый пароли для смены.
type ChangePasswordRequest struct {
	// CurrentPassword действующий пароль.
	CurrentPassword string `json:"current_password"`
	// NewPassword новый пароль.
	NewPassword string `json:"new_password"`
}

// ResetPasswordRequest содержит новый пароль для административного сброса.
type ResetPasswordRequest struct {
	// NewPassword новый пароль.
	NewPassword string `json:"new_password"`
}

// MeResponse is the current account profile.
type MeResponse struct {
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
	Groups []string `json:"groups"`
	// GroupDetails содержит сведения о тех же группах в порядке Groups.
	GroupDetails []SessionGroup `json:"group_details"`
	// TelegramLinked признак привязанной учётной записи Telegram.
	TelegramLinked bool `json:"telegram_linked"`
	// CSRFToken токен защиты запросов с сессионной авторизацией.
	CSRFToken *string `json:"csrf_token"`
	// MustChangePassword признак обязательной смены пароля.
	MustChangePassword bool `json:"must_change_password"`
	// ReportTimezone задаёт настроенную IANA-зону периодов отчётов и расписаний.
	ReportTimezone string `json:"report_timezone"`
}

// Me создаёт ответ с данными текущей учётной записи.
func Me(
	p auth.Principal,
	groups []sqlcgen.ListSessionGroupsRow,
	reportTimezone string,
) MeResponse {
	var csrf *string

	if p.Method != audit.MethodToken {
		csrf = &p.CSRFToken
	}

	names := make([]string, len(groups))
	details := make([]SessionGroup, len(groups))

	for i, g := range groups {
		names[i] = g.Name
		details[i] = SessionGroup{
			ID:          uuid.UUID(g.ID.Bytes).String(),
			Name:        g.Name,
			Description: g.Description,
		}
	}

	return MeResponse{
		ID: p.AccountID.String(), Login: p.Login, DisplayName: p.DisplayName,
		Email: p.Email, Source: p.Source, Role: p.Role,
		Permissions: p.Permissions, Groups: names, GroupDetails: details,
		CSRFToken: csrf, MustChangePassword: p.MustChangePassword,
		TelegramLinked: p.TelegramLinked, ReportTimezone: reportTimezone,
	}
}

// Session представляет серверную сессию в HTTP-ответе.
type Session struct {
	// ID идентификатор ресурса в строковом представлении.
	ID string `json:"id"`
	// CreatedAt время создания в формате ответа API.
	CreatedAt string `json:"created_at"`
	// LastRequestAt время последнего запроса в формате ответа API.
	LastRequestAt string `json:"last_request_at"`
	// IP IP-адрес клиента, если он известен.
	IP *string `json:"ip"`
	// UserAgent значение заголовка User-Agent.
	UserAgent string `json:"user_agent"`
	// Current признак текущей сессии.
	Current bool `json:"current"`
}

// SessionFrom преобразует строку базы данных в ответ о сессии.
func SessionFrom(row sqlcgen.ListSessionsRow, current uuid.UUID) Session {
	out := Session{
		ID:            uuid.UUID(row.ID.Bytes).String(),
		CreatedAt:     row.CreatedAt.Time.UTC().Format(TimeLayout),
		LastRequestAt: row.LastRequestAt.Time.UTC().Format(TimeLayout),
		UserAgent:     row.UserAgent,
		Current:       row.ID.Bytes == current,
	}
	if row.Ip != nil {
		ip := row.Ip.String()

		out.IP = &ip
	}

	return out
}

// CreateTokenRequest задаёт имя и срок действия нового API-токена.
type CreateTokenRequest struct {
	// Name имя ресурса.
	Name string `json:"name"`
	// TTLDays срок действия токена в днях, если задан.
	TTLDays *int `json:"ttl_days"`
}

// Token представляет API-токен без его секретного значения.
type Token struct {
	// ID идентификатор ресурса в строковом представлении.
	ID string `json:"id"`
	// Name имя ресурса.
	Name string `json:"name"`
	// Prefix открытый префикс токена для его распознавания.
	Prefix string `json:"prefix"`
	// CreatedAt время создания в формате ответа API.
	CreatedAt string `json:"created_at"`
	// ExpiresAt время окончания действия в формате ответа API.
	ExpiresAt string `json:"expires_at"`
	// LastUsedAt время последнего использования, если оно известно.
	LastUsedAt *string `json:"last_used_at"`
}

// TokenFrom преобразует строку базы данных в ответ об API-токене.
func TokenFrom(row sqlcgen.ListAPITokensRow) Token {
	out := Token{
		ID:        uuid.UUID(row.ID.Bytes).String(),
		Name:      row.Name,
		Prefix:    row.Prefix,
		CreatedAt: row.CreatedAt.Time.UTC().Format(TimeLayout),
		ExpiresAt: row.ExpiresAt.Time.UTC().Format(TimeLayout),
	}
	if row.LastUsedAt.Valid {
		used := row.LastUsedAt.Time.UTC().Format(TimeLayout)

		out.LastUsedAt = &used
	}

	return out
}

// CreatedToken представляет выданный API-токен с секретным значением.
type CreatedToken struct {
	// Token данные выданного API-токена.
	Token

	// Value открытое значение токена, выдаваемое при создании.
	Value string `json:"token"`
}

// NewCreatedToken создаёт ответ с открытым значением нового API-токена.
func NewCreatedToken(token auth.CreatedToken) CreatedToken {
	return CreatedToken{
		ID: token.ID.String(), Name: token.Name, Prefix: token.Prefix,
		CreatedAt: token.CreatedAt.UTC().Format(TimeLayout),
		ExpiresAt: token.ExpiresAt.UTC().Format(TimeLayout),
		Value:     token.Token,
	}
}

// TelegramLinkCode содержит одноразовый код и момент окончания его действия.
type TelegramLinkCode struct {
	// BotUsername — публичное имя бота без @, если известно.
	BotUsername string `json:"bot_username,omitempty"`
	// Code — значение для команды /link.
	Code string `json:"code"`
	// ExpiresAt — срок действия в UTC.
	ExpiresAt string `json:"expires_at"`
}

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
