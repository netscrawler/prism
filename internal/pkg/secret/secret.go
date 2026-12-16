// Package secret маскирует пароли и токены в логах, JSON и тексте ошибок.
package secret

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// Параметры ниже задают маску и ограничения на длину секретов и ключа.
const (
	// mask задаёт строку, показываемую вместо секретного значения.
	mask = "***"
	// minLen: более короткие значения не регистрируются, чтобы не испортить весь текст.
	minLen = 4
	// keyLen — размер ключа AES-256 в байтах.
	keyLen = 32
)

// String — секрет; все способы печати дают "***", реальное значение — через Value.
// MarshalYAML намеренно нет: config update должен писать реальное значение.
type String string

// Value возвращает исходное секретное значение для явного использования.
func (s String) Value() string { return string(s) }

// String возвращает маску вместо секретного значения при печати.
func (String) String() string { return mask }

// GoString возвращает маску при форматировании секретного значения через %#v.
func (String) GoString() string { return mask }

// LogValue передаёт в slog маску вместо секретного значения.
func (String) LogValue() slog.Value { return slog.StringValue(mask) }

// MarshalJSON кодирует секретное значение в JSON как маску.
func (String) MarshalJSON() ([]byte, error) { return []byte(`"` + mask + `"`), nil }

var (
	// mu защищает список зарегистрированных секретов при параллельном доступе.
	mu      sync.RWMutex
	secrets []string // по убыванию длины
)

// Register добавляет значения в список для Redact.
func Register(values ...String) {
	mu.Lock()
	defer mu.Unlock()

	for _, v := range values {
		if len(v) < minLen || slices.Contains(secrets, string(v)) {
			continue
		}

		secrets = append(secrets, string(v))
	}

	slices.SortStableFunc(
		secrets,
		func(a, b string) int { return len(b) - len(a) },
	)
}

// RegisterDSN регистрирует DSN целиком и пароль из PostgreSQL URI.
func RegisterDSN(dsn String) {
	Register(dsn)

	if u, err := url.Parse(dsn.Value()); err == nil && u.User != nil {
		if pw, ok := u.User.Password(); ok {
			Register(String(pw))
		}
	}
}

// BasicAuthCredential возвращает секретную часть заголовка Basic Auth.
func BasicAuthCredential(user string, password String) String {
	return String(
		base64.StdEncoding.EncodeToString(
			[]byte(user + ":" + password.Value()),
		),
	)
}

// Redact заменяет зарегистрированные секреты на "***", длинные первыми.
func Redact(s string) string {
	mu.RLock()
	defer mu.RUnlock()

	for _, v := range secrets {
		s = strings.ReplaceAll(s, v, mask)
	}

	return s
}

// RedactValues маскирует конкретные значения, включая их JSON-представление.
func RedactValues(text string, values ...String) string {
	if len(values) == 0 {
		return text
	}

	return ValueRedactor(values...).Replace(text)
}

// ValueRedactor маскирует указанные значения и их экранированные формы в JSON.
func ValueRedactor(values ...String) *strings.Replacer {
	patterns := make([]string, 0, len(values)*2)
	for _, value := range values {
		if value == "" {
			continue
		}

		plain := value.Value()

		patterns = append(patterns, plain)

		// В тексте JSON-ответа сервер может вернуть экранированное значение.
		if quoted, err := json.Marshal(plain); err == nil {
			escaped := string(quoted[1 : len(quoted)-1])
			if escaped != plain {
				patterns = append(patterns, escaped)
			}
		}
	}

	slices.SortFunc(patterns, func(a, b string) int { return len(b) - len(a) })

	pairs := make([]string, 0, len(patterns)*2)
	for _, pattern := range patterns {
		pairs = append(pairs, pattern, mask)
	}

	return strings.NewReplacer(pairs...)
}

// RedactError маскирует сообщение и сохраняет проверку через errors.Is.
func RedactError(err error, values ...String) error {
	if err == nil {
		return nil
	}

	message := err.Error()
	if redacted := RedactValues(message, values...); redacted != message {
		return redactedError{message: redacted, cause: err}
	}

	return err
}

// redactedError не раскрывает исходное сообщение через Unwrap или форматирование.
type redactedError struct {
	message string
	cause   error
}

func (e redactedError) Error() string { return e.message }

func (e redactedError) GoString() string { return e.message }

func (e redactedError) Is(target error) bool {
	return errors.Is(e.cause, target)
}

// reset очищает список зарегистрированных секретов между тестами.
func reset() {
	mu.Lock()

	secrets = nil
	mu.Unlock()
}
