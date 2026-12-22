package dto

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"prism/internal/auth"
)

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
