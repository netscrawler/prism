package dto

import (
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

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

// uuidToPG преобразует UUID в значение PostgreSQL для теста.
func uuidToPG(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}
