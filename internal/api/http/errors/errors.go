// Package httperrors maps LK domain errors to transport errors.
package httperrors

import (
	stderrors "errors"
	"net/http"

	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/pkg/httplib"
)

// Константы задают ограничения и имена, используемые HTTP-обработчиками.
const (
	// validationMessage содержит текст ошибки проверки HTTP-запроса.
	validationMessage = "request validation failed"
)

// FromDomain returns the stable HTTP representation of an LK domain error
// whose response does not depend on the calling operation. Context-specific
// responses use the factories below at the HTTP boundary.
func FromDomain(err error) (*httplib.HTTPError, bool) {
	if validation, ok := stderrors.AsType[*auth.ValidationError](err); ok {
		message := validation.ResponseMessage
		if message == "" {
			message = validationMessage
		}

		return httplib.ValidationFailed(message, httplib.FieldError{
			Field:   validation.Field,
			Code:    validation.Code,
			Message: validation.Message,
		}), true
	}

	switch {
	case stderrors.Is(err, auth.ErrLDAPUnavailable):
		return httplib.NewHTTPError(
			http.StatusServiceUnavailable,
			"ldap_unavailable",
			"LDAP unavailable",
		), true

	case stderrors.Is(err, auth.ErrInvalidCredentials):
		return httplib.ErrUnauthorized, true
	case stderrors.Is(err, models.ErrNotFound):
		return httplib.ErrNotFound, true
	case stderrors.Is(err, auth.ErrLastLocalAdmin):
		return LastLocalAdmin(), true
	case stderrors.Is(err, auth.ErrSelfModification):
		return SelfModification(
			"this operation is not allowed on the current account",
		), true

	case stderrors.Is(err, auth.ErrLdapImmutable):
		return LDAPImmutable(), true
	case stderrors.Is(err, auth.ErrLoginTaken):
		return LoginTaken(), true
	case stderrors.Is(err, auth.ErrGroupNameTaken):
		return GroupNameTaken(), true
	case stderrors.Is(err, auth.ErrCredentialLimit):
		return CredentialLimit(), true
	case stderrors.Is(err, auth.ErrTelegramLinkRateLimited):
		return RateLimited(), true
	case stderrors.Is(err, auth.ErrTelegramAlreadyLinked):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"telegram_already_linked",
			"unlink Telegram first",
		), true

	case stderrors.Is(err, auth.ErrPasswordChangeRequired):
		return PasswordChangeRequired(), true
	case stderrors.Is(err, auth.ErrPermissionDenied):
		return PermissionDenied(), true
	case stderrors.Is(err, auth.ErrPasswordTooShort),
		stderrors.Is(err, auth.ErrPasswordTooLong),
		stderrors.Is(err, auth.ErrPasswordInvalid):
		return InvalidNewPassword(), true
	default:
		return nil, false
	}
}

// InvalidCredentials возвращает HTTP 401 при неверных учётных данных.
func InvalidCredentials(message string) *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusUnauthorized,
		"invalid_credentials",
		message,
	)
}

// InvalidNewPassword возвращает HTTP 422 с ошибкой поля нового пароля.
func InvalidNewPassword() *httplib.HTTPError {
	return httplib.ValidationFailed(validationMessage, httplib.FieldError{
		Field:   "new_password",
		Code:    "length",
		Message: "new_password must be 12 to 128 characters and at most 512 bytes",
	})
}

// CredentialLimit возвращает HTTP 409 при достижении лимита API-токенов.
func CredentialLimit() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusConflict,
		"credential_limit",
		"api token limit reached",
	)
}

// LastLocalAdmin возвращает HTTP 409 при попытке удалить или отключить последнего локального администратора.
func LastLocalAdmin() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusConflict,
		"last_local_admin",
		"cannot remove or disable the last enabled local admin",
	)
}

// SelfModification возвращает HTTP 409 при запрещённом изменении собственной учётной записи.
func SelfModification(message string) *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusConflict,
		"self_modification_forbidden",
		message,
	)
}

// LDAPImmutable возвращает HTTP 422 при попытке изменить поля LDAP-учётной записи.
func LDAPImmutable() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusUnprocessableEntity,
		"ldap_immutable",
		"ldap account fields except disabled are managed by AD",
	)
}

// LoginTaken возвращает HTTP 409 при занятом логине.
func LoginTaken() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusConflict,
		"login_taken",
		"login already exists",
	)
}

// GroupNameTaken возвращает HTTP 409 при занятом имени группы.
func GroupNameTaken() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusConflict,
		"name_taken",
		"group name already exists",
	)
}

// AmbiguousAuth reports simultaneous cookie and Bearer authentication.
func AmbiguousAuth() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusBadRequest,
		"ambiguous_auth",
		"use either session cookie or bearer token",
	)
}

// CSRF reports a failed origin or CSRF-token check.
func CSRF() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusForbidden,
		"csrf_failed",
		"CSRF check failed",
	)
}

// SessionRequired reports an operation unavailable to API tokens.
func SessionRequired() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusForbidden,
		"session_required",
		"this operation requires a browser session",
	)
}

// PasswordChangeRequired reports a principal that must change its password first.
func PasswordChangeRequired() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusForbidden,
		"password_change_required",
		"the password must be changed before using this operation",
	)
}

// PermissionDenied reports a principal without the route permission.
func PermissionDenied() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusForbidden,
		"permission_denied",
		"the account role does not grant access to this operation",
	)
}

// RateLimited reports an exhausted authentication rate limit.
func RateLimited() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusTooManyRequests,
		"rate_limited",
		"too many attempts, retry later",
	)
}
