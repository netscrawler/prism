package httperrors

import (
	"errors"
	"net/http"
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/models"
)

// TestFromDomain проверяет преобразование доменных ошибок в HTTP-ошибки.
func TestFromDomain(t *testing.T) {
	validation := &auth.ValidationError{
		Field:   "name",
		Code:    "required",
		Message: "name is required",
	}
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// err — ошибка для проверки.
		err error
		// code — ожидаемый код состояния HTTP.
		code int
		// kind — ожидаемый тип ошибки.
		kind string
		// message — ожидаемый текст ошибки.
		message string
		// field — имя поля с ошибкой.
		field string
		// fieldCode — ожидаемый код ошибки поля.
		fieldCode string
		// fieldMessage — ожидаемый текст ошибки поля.
		fieldMessage string
	}{
		{
			"validation",
			errors.Join(errors.New("context"), validation),
			http.StatusUnprocessableEntity,
			"validation_failed",
			"request validation failed",
			"name",
			"required",
			"name is required",
		},
		{
			"not found",
			models.ErrNotFound,
			http.StatusNotFound,
			"not_found",
			"the requested resource could not be found",
			"",
			"",
			"",
		},
		{
			"last local admin",
			auth.ErrLastLocalAdmin,
			http.StatusConflict,
			"last_local_admin",
			"cannot remove or disable the last enabled local admin",
			"",
			"",
			"",
		},
		{
			"self modification",
			auth.ErrSelfModification,
			http.StatusConflict,
			"self_modification_forbidden",
			"this operation is not allowed on the current account",
			"",
			"",
			"",
		},
		{
			"ldap immutable",
			auth.ErrLdapImmutable,
			http.StatusUnprocessableEntity,
			"ldap_immutable",
			"ldap account fields except disabled are managed by AD",
			"",
			"",
			"",
		},
		{
			"login taken",
			auth.ErrLoginTaken,
			http.StatusConflict,
			"login_taken",
			"login already exists",
			"",
			"",
			"",
		},
		{
			"group name taken",
			auth.ErrGroupNameTaken,
			http.StatusConflict,
			"name_taken",
			"group name already exists",
			"",
			"",
			"",
		},
		{
			"credential limit",
			auth.ErrCredentialLimit,
			http.StatusConflict,
			"credential_limit",
			"api token limit reached",
			"",
			"",
			"",
		},
		{
			"invalid password",
			auth.ErrPasswordTooShort,
			http.StatusUnprocessableEntity,
			"validation_failed",
			"request validation failed",
			"new_password",
			"length",
			"new_password must be 12 to 128 characters and at most 512 bytes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := FromDomain(tt.err)
			if !ok || got.Code != tt.code || got.Kind != tt.kind ||
				got.Message != tt.message {
				t.Fatalf("mapped error = %#v, ok=%v", got, ok)
			}

			if tt.field == "" {
				if len(got.Fields) != 0 {
					t.Fatalf("fields=%#v", got.Fields)
				}

				return
			}

			if len(got.Fields) != 1 || got.Fields[0].Field != tt.field ||
				got.Fields[0].Code != tt.fieldCode ||
				got.Fields[0].Message != tt.fieldMessage {
				t.Fatalf("fields=%#v", got.Fields)
			}
		})
	}

	if got, ok := FromDomain(errors.New("unknown")); ok || got != nil {
		t.Fatalf("unknown mapped to %#v", got)
	}
}

// TestContextualFactories проверяет создание HTTP-ошибок с контекстом запроса.
func TestContextualFactories(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// got — полученная ошибка.
		got func() (int, string, string)
		// code — ожидаемый код состояния HTTP.
		code int
		// kind — ожидаемый тип ошибки.
		kind string
		// message — ожидаемый текст ошибки.
		message string
	}{
		{"login credentials", func() (int, string, string) {
			e := InvalidCredentials("invalid login or password")

			return e.Code, e.Kind, e.Message
		}, http.StatusUnauthorized, "invalid_credentials", "invalid login or password"},
		{"current password", func() (int, string, string) {
			e := InvalidCredentials("invalid current password")

			return e.Code, e.Kind, e.Message
		}, http.StatusUnauthorized, "invalid_credentials", "invalid current password"},
		{"custom self modification", func() (int, string, string) {
			e := SelfModification(
				"use password change with the current password instead",
			)

			return e.Code, e.Kind, e.Message
		}, http.StatusConflict, "self_modification_forbidden", "use password change with the current password instead"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, kind, message := tt.got()
			if code != tt.code || kind != tt.kind || message != tt.message {
				t.Fatalf("got=(%d,%q,%q)", code, kind, message)
			}
		})
	}
}

// TestTransportFactories проверяет создание ошибок транспортного уровня.
func TestTransportFactories(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// factory — функция создания проверяемой ошибки.
		factory func() (int, string, string)
		// code — ожидаемый код состояния HTTP.
		code int
		// kind — ожидаемый тип ошибки.
		kind string
		// message — ожидаемый текст ошибки.
		message string
	}{
		{"ambiguous auth", func() (int, string, string) {
			e := AmbiguousAuth()

			return e.Code, e.Kind, e.Message
		}, http.StatusBadRequest, "ambiguous_auth", "use either session cookie or bearer token"},
		{"csrf", func() (int, string, string) {
			e := CSRF()

			return e.Code, e.Kind, e.Message
		}, http.StatusForbidden, "csrf_failed", "CSRF check failed"},
		{"session required", func() (int, string, string) {
			e := SessionRequired()

			return e.Code, e.Kind, e.Message
		}, http.StatusForbidden, "session_required", "this operation requires a browser session"},
		{"password change required", func() (int, string, string) {
			e := PasswordChangeRequired()

			return e.Code, e.Kind, e.Message
		}, http.StatusForbidden, "password_change_required", "the password must be changed before using this operation"},
		{"permission denied", func() (int, string, string) {
			e := PermissionDenied()

			return e.Code, e.Kind, e.Message
		}, http.StatusForbidden, "permission_denied", "the account role does not grant access to this operation"},
		{"rate limited", func() (int, string, string) {
			e := RateLimited()

			return e.Code, e.Kind, e.Message
		}, http.StatusTooManyRequests, "rate_limited", "too many attempts, retry later"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, kind, message := tt.factory()
			if code != tt.code || kind != tt.kind || message != tt.message {
				t.Fatalf("got=(%d,%q,%q)", code, kind, message)
			}
		})
	}
}

// TestFromDomain_ValidationResponseMessage проверяет текст ответа при ошибке проверки полей.
func TestFromDomain_ValidationResponseMessage(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// err — ошибка для проверки.
		err error
		// message — ожидаемый текст ошибки.
		message string
		// field — имя поля с ошибкой.
		field string
		// code — ожидаемый код состояния HTTP.
		code string
	}{
		{
			"invalid role",
			&auth.ValidationError{
				Field:           "role",
				Code:            "unknown",
				Message:         `unknown role "root"`,
				ResponseMessage: "invalid role",
			},
			"invalid role",
			"role",
			"unknown",
		},
		{
			"invalid permissions",
			&auth.ValidationError{
				Field:           "permissions",
				Code:            "role",
				Message:         "permissions are granted only to the editor role",
				ResponseMessage: "invalid permissions",
			},
			"invalid permissions",
			"permissions",
			"role",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := FromDomain(tt.err)
			if !ok || got.Message != tt.message || len(got.Fields) != 1 ||
				got.Fields[0].Field != tt.field || got.Fields[0].Code != tt.code {
				t.Fatalf("mapped error = %#v, ok=%v", got, ok)
			}
		})
	}
}
