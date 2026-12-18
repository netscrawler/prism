package dto

import (
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// TestMePreservesEmptyGroupsAndTokenCSRFNull проверяет пустой список групп и null для CSRF токенной сессии в DTO.
func TestMePreservesEmptyGroupsAndTokenCSRFNull(t *testing.T) {
	got, err := json.Marshal(
		Me(
			auth.Principal{Method: audit.MethodToken},
			[]string{},
			"America/New_York",
		),
	)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(got), `"groups":[]`) ||
		!strings.Contains(string(got), `"csrf_token":null`) ||
		!strings.Contains(string(got), `"report_timezone":"America/New_York"`) {
		t.Fatalf("JSON = %s", got)
	}
}

// TestTokenFromPreservesNullAndUTCLayout проверяет null для отсутствующих полей токена и формат времени UTC.
func TestTokenFromPreservesNullAndUTCLayout(t *testing.T) {
	at := time.Date(2024, 2, 3, 4, 5, 6, 7, time.FixedZone("+03", 3*3600))

	got, err := json.Marshal(TokenFrom(sqlcgen.ListAPITokensRow{
		ID: uuidToPG(
			uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		),
		CreatedAt: pgtype.Timestamptz{Time: at, Valid: true},
		ExpiresAt: pgtype.Timestamptz{Time: at, Valid: true},
	}))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(got), `"last_used_at":null`) ||
		!strings.Contains(string(got), `2024-02-03T01:05:06.000Z`) {
		t.Fatalf("JSON = %s", got)
	}
}

// TestCreatedTokenEmbedsTokenFields проверяет включение данных токена в ответ о его создании.
func TestCreatedTokenEmbedsTokenFields(t *testing.T) {
	got, err := json.Marshal(NewCreatedToken(auth.CreatedToken{
		ID:   uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		Name: "ci", Prefix: "api_abcdefgh", Token: "api_secret",
	}))
	if err != nil {
		t.Fatal(err)
	}

	for _, field := range []string{`"id"`, `"name"`, `"prefix"`, `"token":"api_secret"`} {
		if !strings.Contains(string(got), field) {
			t.Fatalf("JSON = %s; missing %s", got, field)
		}
	}
}

// TestUserPreservesEmptyGroupArrayAndOptionalLogin проверяет пустой список групп и необязательный логин в DTO пользователя.
func TestUserPreservesEmptyGroupArrayAndOptionalLogin(t *testing.T) {
	got, err := json.Marshal(UserFrom(auth.AdminAccount{}))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(got), `"groups":[]`) ||
		!strings.Contains(string(got), `"last_login_at":null`) {
		t.Fatalf("JSON = %s", got)
	}
}

// uuidToPG преобразует UUID в значение PostgreSQL для теста.
func uuidToPG(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}
