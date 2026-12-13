package secret

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Тестовые значения ниже позволяют проверить маскирование секрета.
const (
	// realValue задаёт открытое тестовое значение секрета.
	realValue = "s3cr3t-value"
)

// inner содержит вложенный секрет для тестов сериализации.
type inner struct {
	// Token содержит тестовый вложенный секрет.
	Token String `json:"token" yaml:"token"`
}

// outer содержит секреты на двух уровнях вложенности для тестов сериализации.
type outer struct {
	// Key содержит тестовый ключ.
	Key String `json:"key" yaml:"key"`
	// Inner содержит вложенную структуру с секретом.
	Inner inner `json:"inner" yaml:"inner"`
}

// sample создаёт тестовую структуру с секретами на разных уровнях.
func sample() outer { return outer{Key: realValue, Inner: inner{Token: realValue}} }

// TestSlog проверяет маскирование секрета в текстовом и JSON-журнале.
func TestSlog(t *testing.T) {
	for name, mk := range map[string]func(*bytes.Buffer) slog.Handler{
		"json": func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
		"text": func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
	} {
		var buf bytes.Buffer

		slog.New(mk(&buf)).Info("x", "cfg", sample(), "p", sample().Key)

		out := buf.String()
		if strings.Contains(out, realValue) || !strings.Contains(out, mask) {
			t.Errorf("%s: %s", name, out)
		}
	}
}

// TestFmt проверяет маскирование секрета при форматировании разными глаголами fmt.
func TestFmt(t *testing.T) {
	for _, v := range []any{sample(), &[]outer{sample()}[0], sample().Key} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
			if out := fmt.Sprintf(verb, v); strings.Contains(out, realValue) {
				t.Errorf("%s: %s", verb, out)
			}
		}
	}
}

// TestJSONYAMLValue проверяет маскирование при JSON-сериализации и сохранение значения для YAML-конфигурации.
func TestJSONYAMLValue(t *testing.T) {
	b, err := json.Marshal(sample())
	if err != nil || strings.Contains(string(b), realValue) ||
		!strings.Contains(string(b), mask) {
		t.Errorf("json: %s %v", b, err)
	}

	y, err := yaml.Marshal(sample())
	if err != nil || !strings.Contains(string(y), realValue) {
		t.Errorf("yaml: %s %v", y, err)
	}

	if sample().Key.Value() != realValue {
		t.Error("Value")
	}
}

// TestRedact проверяет удаление зарегистрированных секретов из произвольного текста.
func TestRedact(t *testing.T) {
	reset()
	t.Cleanup(reset)
	Register("abcd", "xxabcdyy", "abc", "", "abcd")

	if got := Redact("a xxabcdyy b abcd c abc"); got != "a *** b *** c abc" {
		t.Errorf("got %q", got)
	}

	if len(secrets) != 2 {
		t.Errorf("secrets: %v", secrets)
	}
}

// TestRedactError проверяет короткие и пересекающиеся секреты источников.
func TestRedactError(t *testing.T) {
	cause := errors.New("connection failed")
	err := fmt.Errorf("credentials abcd and ab: %w", cause)

	if got := RedactError(
		err,
		"ab",
		"abcd",
	); got.Error() != "credentials *** and ***: connection failed" ||
		!errors.Is(got, cause) || errors.Unwrap(got) != nil {
		t.Errorf("unexpected redaction: %v", got)
	}

	if got := RedactError(err, "other"); !errors.Is(got, err) {
		t.Errorf("unexpected replacement: %v", got)
	}
}

func TestRedactJSONEscapedSecret(t *testing.T) {
	const value String = `one"two\three`

	got := RedactValues(`{"error":"one\"two\\three"}`, value)
	if got != `{"error":"***"}` {
		t.Errorf("unexpected redaction: %s", got)
	}
}
