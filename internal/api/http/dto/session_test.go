package dto

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"prism/internal/audit"
	"prism/internal/auth"
)

// TestMePreservesEmptyGroupsAndTokenCSRFNull проверяет пустой список групп и null для CSRF токенной сессии в DTO.
func TestMePreservesEmptyGroupsAndTokenCSRFNull(t *testing.T) {
	got, err := json.Marshal(
		Me(
			auth.Principal{Method: audit.MethodToken},
			auth.SessionProfile{},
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
