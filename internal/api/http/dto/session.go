package dto

import (
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
)

// LoginRequest содержит учётные данные для входа.
type LoginRequest struct {
	// Login логин учётной записи.
	Login string `json:"login"`
	// Password пароль для входа.
	Password string `json:"password"`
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
	GroupDetails     []SessionGroup        `json:"group_details"`
	PersonalDelivery auth.PersonalDelivery `json:"personal_delivery"`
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
	profile auth.SessionProfile,
	reportTimezone string,
) MeResponse {
	var csrf *string

	if p.Method != audit.MethodToken {
		csrf = &p.CSRFToken
	}

	groups := profile.Groups
	versions := profile.Recipient.Versions

	if p.Email != profile.Recipient.Address {
		versions.Email = nil
	}

	if !p.TelegramLinked {
		versions.Telegram = nil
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
		PersonalDelivery: versions,
		TelegramLinked:   p.TelegramLinked, ReportTimezone: reportTimezone,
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
