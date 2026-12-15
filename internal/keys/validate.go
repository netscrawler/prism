// Package keys проверяет бизнес-ключи общих сущностей.
package keys

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Validate проверяет ключ без изменения его исходного значения.
func Validate(key string) error {
	const maxLength = 128

	if !utf8.ValidString(key) {
		return errors.New("key must be valid UTF-8")
	}

	if key == "" || utf8.RuneCountInString(key) > maxLength {
		return errors.New("key must contain 1–128 characters")
	}

	if strings.TrimSpace(key) != key {
		return errors.New("key must not have leading or trailing whitespace")
	}

	if strings.ContainsFunc(key, unicode.IsControl) {
		return errors.New("key must not contain control characters")
	}

	return nil
}
