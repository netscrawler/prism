package auth

import "testing"

// TestParseTrustedInvalid проверяет отказ при неверном списке доверенных прокси.
func TestParseTrustedInvalid(t *testing.T) {
	if _, err := ParseTrusted([]string{"nope"}); err == nil {
		t.Fatal("expected error")
	}
}
