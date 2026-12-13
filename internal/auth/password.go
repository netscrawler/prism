package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Константы ниже задают хеширование и проверку локальных паролей.
const (
	// argonMemory — объём памяти Argon2id в КиБ.
	argonMemory = 64 * 1024 // KiB
	// argonTime — число проходов Argon2id.
	argonTime = 3
	// argonThreads — число потоков Argon2id.
	argonThreads = 1
	// argonSaltLen — длина случайной соли в байтах.
	argonSaltLen = 16
	// argonKeyLen — длина ключа в байтах.
	argonKeyLen = 32

	// Верхние границы параметров из хеша: защита от подложенного в БД хеша.
	maxArgonMemory = 1 << 21
	// maxArgonTime — верхний предел проходов при проверке чужого хеша.
	maxArgonTime = 10
	// maxArgonThreads — верхний предел потоков при проверке чужого хеша.
	maxArgonThreads = 16

	// minPasswordRunes — минимальная длина пароля в символах.
	minPasswordRunes = 12
	// maxPasswordRunes — максимальная длина пароля в символах.
	maxPasswordRunes = 128
	// maxPasswordBytes — максимальная длина пароля в байтах.
	maxPasswordBytes = 512
)

// Ошибки различают нарушения ограничений пароля.
var (
	// ErrPasswordTooShort — ошибка слишком короткого пароля.
	ErrPasswordTooShort = errors.New("password is too short")
	// ErrPasswordTooLong — ошибка слишком длинного пароля.
	ErrPasswordTooLong = errors.New("password is too long")
	// ErrPasswordInvalid — ошибка некорректной кодировки пароля.
	ErrPasswordInvalid = errors.New("password is not valid UTF-8")
)

// HashPassword возвращает argon2id-хеш пароля в формате PHC.
func HashPassword(pw string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}

	key := argon2.IDKey(
		[]byte(pw),
		salt,
		argonTime,
		argonMemory,
		argonThreads,
		argonKeyLen,
	)
	enc := base64.RawStdEncoding

	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

// CheckPassword сверяет пароль с PHC-хешем; параметры берутся из самого хеша.
func CheckPassword(hash, pw string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false
	}

	var (
		version int
		m, t    uint32
		p       uint8
	)

	if n, err := fmt.Sscanf(parts[2], "v=%d", &version); n != 1 || err != nil ||
		version != argon2.Version {
		return false
	}

	if n, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); n != 3 ||
		err != nil {
		return false
	}

	if m == 0 || m > maxArgonMemory || t == 0 || t > maxArgonTime ||
		p == 0 || p > maxArgonThreads {
		return false
	}

	enc := base64.RawStdEncoding

	salt, err := enc.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false
	}

	want, err := enc.DecodeString(parts[5])
	if err != nil || len(want) == 0 || len(want) > 1024 {
		return false
	}

	got := argon2.IDKey(
		[]byte(pw),
		salt,
		t,
		m,
		p,
		uint32(len(want)), //nolint:gosec // длина ключа ограничена выше
	)

	return subtle.ConstantTimeCompare(got, want) == 1
}

// ValidatePassword проверяет длину (в символах и байтах) без обрезки и нормализации.
func ValidatePassword(pw string) error {
	if !utf8.ValidString(pw) {
		return ErrPasswordInvalid
	}

	n := utf8.RuneCountInString(pw)
	switch {
	case n < minPasswordRunes:
		return ErrPasswordTooShort
	case n > maxPasswordRunes, len(pw) > maxPasswordBytes:
		return ErrPasswordTooLong
	}

	return nil
}

// dummyHash — определяет dummy hash.
var dummyHash = sync.OnceValue(func() string {
	h, err := HashPassword(rand.Text())
	if err != nil {
		panic(err) // crypto/rand не отказывает на поддерживаемых платформах
	}

	return h
})

// CheckDummy тратит столько же времени, что и CheckPassword, чтобы несуществующий логин не отличался по времени ответа.
func CheckDummy(pw string) {
	CheckPassword(dummyHash(), pw)
}
