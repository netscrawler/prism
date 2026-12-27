package connection

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

// PostgresFields — открытая часть однозначного адреса PostgreSQL.
type PostgresFields struct {
	Host     string `json:"host"`
	Port     uint16 `json:"port"`
	User     string `json:"user"`
	Database string `json:"database"`
	SSLMode  string `json:"sslmode"`
}

// PostgresInput различает пропуск и явную очистку пароля.
type PostgresInput struct {
	PostgresFields

	Password *string `json:"password"`
}

// PostgresDetail не содержит строки подключения, параметров запроса и пароля.
type PostgresDetail struct {
	PostgresFields

	HasPassword bool `json:"has_password"`
}

func (p PostgresFields) valid() bool {
	if p.Port == 0 || p.Host == "" ||
		strings.ContainsAny(p.Host, " ,/@?#%[]\\\t\r\n") ||
		(strings.Contains(p.Host, ":") && net.ParseIP(p.Host) == nil) ||
		strings.TrimSpace(p.User) == "" ||
		strings.HasPrefix(p.Database, "/") ||
		strings.ContainsRune(p.Host+p.User+p.Database, 0) {
		return false
	}

	switch p.SSLMode {
	case "",
		"disable",
		"allow",
		"prefer",
		"require",
		"verify-ca",
		"verify-full":
		return true
	default:
		return false
	}
}

// Параметры, подменяющие адрес или авторизацию, оставляем непрозрачными.
func postgresAddress(dsn string) (*PostgresDetail, *url.URL) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") ||
		u.Fragment != "" {
		return nil, nil
	}

	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, nil
	}

	for key, values := range q {
		if len(values) != 1 {
			return nil, nil
		}

		switch key {
		case "host",
			"hostaddr",
			"port",
			"user",
			"password",
			"database",
			"dbname",
			"service",
			"servicefile",
			"passfile",
			"sslpassword",
			"sslkey",
			"sslcert":
			return nil, nil
		}
	}

	port := uint64(5432)
	if u.Port() != "" {
		port, err = strconv.ParseUint(u.Port(), 10, 16)
		if err != nil {
			return nil, nil
		}
	}

	fields := PostgresFields{
		Host:     u.Hostname(),
		Port:     uint16(port),
		User:     u.User.Username(),
		Database: strings.TrimPrefix(u.Path, "/"),
		SSLMode:  q.Get("sslmode"),
	}
	if !fields.valid() {
		return nil, nil
	}

	password, _ := u.User.Password()

	return &PostgresDetail{
		PostgresFields: fields,
		HasPassword:    password != "",
	}, u
}

func (p PostgresInput) dsn(previous string) (string, error) {
	if !p.valid() {
		return "", invalidMutation("invalid postgres address")
	}

	old, u := postgresAddress(previous)

	var password string

	if old == nil {
		if previous != "" && p.Password == nil {
			return "", invalidMutation("explicit postgres replacement required")
		}

		u = &url.URL{Scheme: "postgres"}
	} else {
		password, _ = u.User.Password()
		if old.HasPassword && p.Password == nil &&
			(old.User != p.User || old.Host != p.Host || old.Port != p.Port || old.SSLMode != p.SSLMode) {
			return "", invalidMutation("new postgres credentials required")
		}

		if old.PostgresFields == p.PostgresFields &&
			(p.Password == nil || *p.Password == password) {
			return previous, nil
		}
	}

	if p.Password != nil {
		password = *p.Password
	}

	if strings.ContainsRune(password, 0) {
		return "", invalidMutation("invalid postgres password")
	}

	u.User = url.UserPassword(p.User, password)
	u.Host = net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port)))
	u.Path = "/" + p.Database

	q := u.Query()
	q.Del("sslmode")

	if p.SSLMode != "" {
		q.Set("sslmode", p.SSLMode)
	}

	u.RawQuery = q.Encode()

	return u.String(), nil
}
