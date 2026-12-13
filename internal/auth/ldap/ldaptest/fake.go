// Package ldaptest provides a deterministic in-memory directory for auth tests.
package ldaptest

import (
	"errors"
	"sync"

	"support_bot/internal/auth/ldap"

	"github.com/google/uuid"
)

// Fake воспроизводит ответы каталога и записывает вызовы для сценариев входа.
type Fake struct {
	// mu — мьютекс защиты изменяемого состояния.
	mu sync.Mutex
	// ByLogin — пользователи каталога по логину.
	ByLogin map[string]ldap.User
	// Passwords — тестовые пароли пользователей.
	Passwords map[string]string
	// AuthError — ошибка, возвращаемая при проверке пароля.
	AuthError error
	// LookupError — ошибка, возвращаемая при поиске пользователя.
	LookupError error
	// GroupsError — ошибка, возвращаемая при чтении групп.
	GroupsError error
	// Calls — последовательность выполненных вызовов.
	Calls []string
}

// Authenticate сверяет пароль без сетевого подключения.
func (f *Fake) Authenticate(login, password string) (ldap.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.Calls = append(f.Calls, "authenticate:"+login)
	if f.AuthError != nil {
		return ldap.User{}, f.AuthError
	}

	user, ok := f.ByLogin[login]
	if !ok || password == "" || f.Passwords[login] != password {
		return ldap.User{}, ldap.ErrInvalidCredentials
	}

	return user, nil
}

// Lookup ищет пользователя по GUID независимо от текущего логина.
func (f *Fake) Lookup(guid uuid.UUID) (ldap.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.Calls = append(f.Calls, "lookup:"+guid.String())
	if f.LookupError != nil {
		return ldap.User{}, f.LookupError
	}

	for _, user := range f.ByLogin {
		if user.GUID == guid {
			return user, nil
		}
	}

	return ldap.User{}, ldap.ErrNotFound
}

// Groups возвращает копию групп или заданную тестом ошибку.
func (f *Fake) Groups(dn string) ([]ldap.Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.Calls = append(f.Calls, "groups:"+dn)
	if f.GroupsError != nil {
		return nil, f.GroupsError
	}

	for _, user := range f.ByLogin {
		if user.DN == dn {
			return append([]ldap.Group(nil), user.Groups...), nil
		}
	}

	return nil, errors.New("user not found")
}
