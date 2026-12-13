// Package secret маскирует пароли и токены в логах, JSON и тексте ошибок.
package secret

import (
	"log/slog"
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

// Redact заменяет зарегистрированные секреты на "***", длинные первыми.
func Redact(s string) string {
	mu.RLock()
	defer mu.RUnlock()

	for _, v := range secrets {
		s = strings.ReplaceAll(s, v, mask)
	}

	return s
}

// reset очищает список зарегистрированных секретов между тестами.
func reset() {
	mu.Lock()

	secrets = nil
	mu.Unlock()
}
