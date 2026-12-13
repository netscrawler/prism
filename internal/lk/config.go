// Package lk — личный кабинет: веб-интерфейс и API /api/v1/auth, /api/v1/lk.
package lk

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
)

// Config задаёт маршруты личного кабинета, доверенные прокси, cookie и LDAP.
type Config struct {
	// Enabled включает личный кабинет.
	Enabled bool `comment:"Включает маршруты /api/v1/auth и /api/v1/lk; меняется только с рестартом." env:"LK_ENABLED" env-default:"false" yaml:"enabled"`
	// PublicOrigin задаёт внешний адрес личного кабинета.
	PublicOrigin string `comment:"Внешний адрес ЛК: схема, хост и порт без пути (https://lk.example.com); нужен для проверки Origin." env:"LK_PUBLIC_ORIGIN" yaml:"public_origin"`
	// TrustedProxies задаёт доверенные адреса прокси.
	TrustedProxies []string `comment:"CIDR обратных прокси, которым доверяем X-Forwarded-For (Forwarded не читается); по умолчанию пусто." env:"LK_TRUSTED_PROXIES" yaml:"trusted_proxies"`
	// CookieSecure требует передачу cookie только по HTTPS.
	CookieSecure bool `comment:"Флаг Secure у cookie сессии; false — только для локальной разработки по http." env:"LK_COOKIE_SECURE" env-default:"true" yaml:"cookie_secure"`
	// LDAP содержит настройки LDAP-аутентификации.
	LDAP *LDAPConfig `comment:"Подключение к Active Directory; без секции LDAP выключен." yaml:"ldap"`
}

// Validate проверяет LDAP всегда, остальные настройки ЛК — только при enabled: true.
func (c *Config) Validate() error {
	var ldapErr error

	if c.LDAP != nil {
		ldapErr = c.LDAP.Validate()
	}

	if !c.Enabled {
		return ldapErr
	}

	var errs []error

	if c.PublicOrigin == "" {
		errs = append(errs, errors.New("lk.public_origin: not set"))
	} else if !validOrigin(c.PublicOrigin) {
		errs = append(errs, errors.New(
			"lk.public_origin: must be an absolute URL with scheme and host, without path",
		))
	}

	for i, p := range c.TrustedProxies {
		if _, err := netip.ParsePrefix(p); err != nil {
			errs = append(
				errs,
				fmt.Errorf("lk.trusted_proxies[%d]: invalid CIDR %q", i, p),
			)
		}
	}

	return errors.Join(append(errs, ldapErr)...)
}

// validOrigin проверяет, что публичный адрес кабинета имеет допустимую схему и хост.
func validOrigin(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}

	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" &&
		(u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == "" && u.User == nil
}
