// Package ldap подключается к LDAP для поиска и проверки пользователей.
package ldap

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"support_bot/internal/web"

	"github.com/go-ldap/ldap/v3"
	"github.com/google/uuid"
)

// Имена ниже задают LDAP-атрибуты для идентификаторов пользователя и группы.
const (
	// objectGUIDAttribute — имя LDAP-атрибута с GUID объекта.
	objectGUIDAttribute = "objectGUID"
	// primaryGroupIDAttribute — имя LDAP-атрибута основной группы.
	primaryGroupIDAttribute = "primaryGroupID"
	// objectSIDAttribute — имя LDAP-атрибута с SID объекта.
	objectSIDAttribute = "objectSid"
	// accountControlAttribute содержит флаги учётной записи AD.
	accountControlAttribute = "userAccountControl"
	// accountExpiresAttribute содержит дату окончания действия учётной записи AD.
	accountExpiresAttribute = "accountExpires"
)

// Ошибки различают отказ в доступе, сбой сервера и некорректный ответ каталога.
var (
	// ErrInvalidCredentials — ошибка неверного логина или пароля.
	ErrInvalidCredentials = errors.New("invalid ldap credentials")
	// ErrUnavailable — ошибка недоступного LDAP-сервера.
	ErrUnavailable = errors.New("ldap unavailable")
	// ErrDirectory — ошибка ответа LDAP-каталога.
	ErrDirectory = errors.New("ldap directory error")
)

// Group хранит устойчивый идентификатор и DN группы AD.
type Group struct {
	// GUID — неизменяемый идентификатор объекта AD.
	GUID uuid.UUID `json:"guid"`
	// DN — полное LDAP-имя объекта.
	DN string `json:"dn"`
}

// User содержит подтверждённую AD-личность и полный набор её групп.
type User struct {
	// GUID — неизменяемый идентификатор объекта AD.
	GUID uuid.UUID
	// Login — нормализованный логин учётной записи.
	Login string
	// DisplayName — отображаемое имя пользователя.
	DisplayName string
	// Email — адрес электронной почты.
	Email string
	// DN — полное LDAP-имя объекта.
	DN string
	// Groups — группы доступа пользователя.
	Groups []Group
	// Disabled — учётка отключена в AD, независимо от настроек ЛК.
	Disabled bool
	// ExpiresAt — срок действия учётки в AD. Нулевое время означает бессрочную учётку.
	ExpiresAt time.Time
}

// Directory отделяет вход и чтение AD от проверки учётки в БД.
type Directory interface {
	// Authenticate проверяет учётные данные пользователя в каталоге LDAP.
	Authenticate(login, password string) (User, error)
	// Lookup находит пользователя каталога по постоянному идентификатору GUID.
	Lookup(guid uuid.UUID) (User, error)
	// Groups возвращает группы пользователя каталога по его DN.
	Groups(dn string) ([]Group, error)
}

// connection задаёт минимальные операции LDAP для сетевого клиента и тестов.
type connection interface {
	// Bind проверяет учётные данные при подключении к каталогу.
	Bind(username, password string) error
	// Search выполняет поиск записей каталога.
	Search(*ldap.SearchRequest) (*ldap.SearchResult, error)
	// StartTLS включает защищённое соединение с каталогом.
	StartTLS(*tls.Config) error
	// SetTimeout ограничивает время операций с каталогом.
	SetTimeout(time.Duration)
	// Close закрывает соединение с каталогом.
	Close() error
}

// Client использует один общий таймаут на перебор всех настроенных серверов.
type Client struct {
	// cfg — настройки LDAP-клиента.
	cfg web.LDAPConfig
	// roots — доверенные корневые сертификаты.
	roots *x509.CertPool
	// dial — функция открытия LDAP-соединения.
	dial func(server string, timeout time.Duration) (connection, error)
}

// New проверяет конфиг и готовит доверенные CA до первого входа.
func New(cfg web.LDAPConfig) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	for _, server := range cfg.Servers {
		host, _, err := net.SplitHostPort(server)
		if err != nil || host == "" {
			return nil, fmt.Errorf(
				"web.ldap.servers: invalid host:port %q",
				server,
			)
		}
	}

	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, fmt.Errorf("load system CAs: %w", err)
	}

	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read web.ldap.ca_file: %w", err)
		}

		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("web.ldap.ca_file: no valid certificates")
		}
	}

	c := &Client{cfg: cfg, roots: roots}

	c.dial = c.dialServer

	return c, nil
}

// dialServer открывает LDAPS или выполняет StartTLS до любого bind.
func (c *Client) dialServer(
	server string,
	timeout time.Duration,
) (connection, error) {
	scheme := "ldap://"
	if c.cfg.Mode == "ldaps" {
		scheme = "ldaps://"
	}

	host, _, err := net.SplitHostPort(server)
	if err != nil {
		return nil, fmt.Errorf("invalid LDAP server address: %w", err)
	}

	tlsConfig := &tls.Config{
		RootCAs:    c.roots,
		ServerName: host,
		MinVersion: tls.VersionTLS12,
	}

	conn, err := ldap.DialURL(
		scheme+server,
		ldap.DialWithDialer(&net.Dialer{Timeout: timeout}),
		ldap.DialWithTLSConfig(tlsConfig),
	)
	if err != nil {
		return nil, err
	}

	conn.SetTimeout(timeout)

	if c.cfg.Mode == "starttls" {
		if err := conn.StartTLS(tlsConfig); err != nil {
			if closeErr := conn.Close(); closeErr != nil {
				return nil, errors.Join(err, closeErr)
			}

			return nil, err
		}
	}

	return conn, nil
}

// withConnection пробует следующий сервер только при недоступности текущего.
func (c *Client) withConnection(
	fn func(connection, time.Time) (User, error),
) (User, error) {
	deadline := time.Now().Add(c.cfg.EffectiveTimeout())
	for _, server := range c.cfg.Servers {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}

		conn, err := c.dial(server, remaining)
		if err != nil {
			continue
		}

		user, err := fn(conn, deadline)
		if closeErr := conn.Close(); closeErr != nil && err == nil {
			err = directoryError("close connection", closeErr)
		}

		if errors.Is(err, ErrUnavailable) {
			continue
		}

		return user, err
	}

	return User{}, ErrUnavailable
}

// directoryError отличает сетевой сбой от ошибки данных каталога.
func directoryError(operation string, err error) error {
	kind := ErrDirectory

	var netErr net.Error

	if errors.Is(err, io.EOF) || errors.As(err, &netErr) || ldap.IsErrorAnyOf(
		err,
		ldap.LDAPResultServerDown,
		ldap.LDAPResultTimeout,
		ldap.LDAPResultUnavailable,
	) {
		kind = ErrUnavailable
	}

	return fmt.Errorf("%w: %s: %w", kind, operation, err)
}

// serviceBind возвращает соединение к сервисной учётке после проверки пароля пользователя.
func (c *Client) serviceBind(conn connection, deadline time.Time) error {
	if err := setRemaining(conn, deadline); err != nil {
		return err
	}

	if err := conn.Bind(c.cfg.BindDN, c.cfg.BindPassword.Value()); err != nil {
		return directoryError("service bind", err)
	}

	return nil
}

// setRemaining ограничивает каждую LDAP-операцию остатком общего таймаута.
func setRemaining(conn connection, deadline time.Time) error {
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return ErrUnavailable
	}

	conn.SetTimeout(remaining)

	return nil
}

// Authenticate проверяет пароль bind найденного DN и читает группы только после успеха.
func (c *Client) Authenticate(login, password string) (User, error) {
	if password == "" {
		return User{}, ErrInvalidCredentials
	}

	return c.withConnection(
		func(conn connection, deadline time.Time) (User, error) {
			if bindErr := c.serviceBind(conn, deadline); bindErr != nil {
				return User{}, bindErr
			}

			user, err := c.searchUser(
				conn,
				deadline,
				"("+c.cfg.EffectiveLoginAttribute()+"="+ldap.EscapeFilter(
					login,
				)+")",
			)
			if errors.Is(err, ErrNotFound) {
				return User{}, ErrInvalidCredentials
			}

			if err != nil {
				return User{}, err
			}

			if timeoutErr := setRemaining(conn, deadline); timeoutErr != nil {
				return User{}, timeoutErr
			}

			if bindErr := conn.Bind(user.DN, password); bindErr != nil {
				if ldap.IsErrorAnyOf(
					bindErr,
					ldap.LDAPResultInvalidCredentials,
				) {
					return User{}, ErrInvalidCredentials
				}

				return User{}, directoryError("user bind", bindErr)
			}

			if bindErr := c.serviceBind(conn, deadline); bindErr != nil {
				return User{}, bindErr
			}

			user.Groups, err = c.groups(conn, deadline, user.DN, user.GUID)

			return user, err
		},
	)
}

// Lookup ищет пользователя по неизменяемому objectGUID.
func (c *Client) Lookup(guid uuid.UUID) (User, error) {
	return c.withConnection(
		func(conn connection, deadline time.Time) (User, error) {
			if err := c.serviceBind(conn, deadline); err != nil {
				return User{}, err
			}

			user, err := c.searchUser(
				conn,
				deadline,
				"(objectGUID="+escapeBinary(guidBytes(guid))+")",
				accountControlAttribute, accountExpiresAttribute,
			)
			if err != nil {
				return User{}, err
			}

			if user.GUID != guid {
				return User{}, fmt.Errorf(
					"%w: mismatched objectGUID",
					ErrDirectory,
				)
			}

			if user.Disabled {
				return user, nil
			}

			user.Groups, err = c.groups(conn, deadline, user.DN, user.GUID)

			return user, err
		},
	)
}

// Groups перечитывает членство пользователя по DN.
func (c *Client) Groups(dn string) ([]Group, error) {
	user, err := c.withConnection(
		func(conn connection, deadline time.Time) (User, error) {
			if err := c.serviceBind(conn, deadline); err != nil {
				return User{}, err
			}

			user, err := c.searchUserAtDN(conn, deadline, dn)
			if err != nil {
				return User{}, err
			}

			user.Groups, err = c.groups(conn, deadline, user.DN, user.GUID)

			return user, err
		},
	)

	return user.Groups, err
}

// searchUser ограничивает поиск двумя записями, чтобы обнаружить неоднозначный логин.
func (c *Client) searchUser(
	conn connection,
	deadline time.Time,
	filter string,
	extraAttributes ...string,
) (User, error) {
	req := ldap.NewSearchRequest(
		c.cfg.BaseDN,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		2,
		0,
		false,
		filter,
		append([]string{
			objectGUIDAttribute,
			c.cfg.EffectiveLoginAttribute(),
			"displayName",
			"mail",
			primaryGroupIDAttribute,
			objectSIDAttribute,
		}, extraAttributes...),
		nil,
	)

	return c.doUserSearch(conn, deadline, req)
}

// searchUserAtDN проверяет конкретную запись перед чтением групп.
func (c *Client) searchUserAtDN(
	conn connection,
	deadline time.Time,
	dn string,
) (User, error) {
	req := ldap.NewSearchRequest(
		dn,
		ldap.ScopeBaseObject,
		ldap.NeverDerefAliases,
		1,
		0,
		false,
		"(objectClass=*)",
		[]string{
			objectGUIDAttribute,
			c.cfg.EffectiveLoginAttribute(),
			"displayName",
			"mail",
			primaryGroupIDAttribute,
			objectSIDAttribute,
		},
		nil,
	)

	return c.doUserSearch(conn, deadline, req)
}

// doUserSearch принимает только одну запись с корректными GUID и логином.
func (c *Client) doUserSearch(
	conn connection,
	deadline time.Time,
	req *ldap.SearchRequest,
) (User, error) {
	if err := setRemaining(conn, deadline); err != nil {
		return User{}, err
	}

	result, err := conn.Search(req)
	if err != nil {
		return User{}, directoryError("user search", err)
	}

	if result == nil || len(result.Referrals) != 0 || len(result.Entries) > 1 {
		return User{}, fmt.Errorf(
			"%w: incomplete or ambiguous user search",
			ErrDirectory,
		)
	}

	if len(result.Entries) == 0 {
		return User{}, ErrNotFound
	}

	entry := result.Entries[0]

	guid, err := parseGUID(entry.GetRawAttributeValue(objectGUIDAttribute))
	if err != nil {
		return User{}, err
	}

	login := strings.ToLower(
		entry.GetAttributeValue(c.cfg.EffectiveLoginAttribute()),
	)
	if login == "" || utf8.RuneCountInString(login) > 256 {
		return User{}, fmt.Errorf("%w: invalid AD login", ErrDirectory)
	}

	user := User{
		GUID:        guid,
		Login:       login,
		DisplayName: entry.GetAttributeValue("displayName"),
		Email:       entry.GetAttributeValue("mail"),
		DN:          entry.DN,
	}
	if slices.Contains(req.Attributes, accountControlAttribute) {
		if err := readAccountStatus(entry, &user); err != nil {
			return User{}, err
		}
	}

	return user, nil
}

// readAccountStatus проверяет обязательные однозначные атрибуты AD.
func readAccountStatus(entry *ldap.Entry, user *User) error {
	control := entry.GetEqualFoldAttributeValues(accountControlAttribute)
	expires := entry.GetEqualFoldAttributeValues(accountExpiresAttribute)

	if len(control) != 1 || len(expires) != 1 {
		return fmt.Errorf("%w: incomplete account status", ErrDirectory)
	}

	flags, err := strconv.ParseUint(control[0], 10, 32)
	if err != nil {
		return fmt.Errorf("%w: invalid userAccountControl", ErrDirectory)
	}

	ticks, err := strconv.ParseInt(expires[0], 10, 64)
	if err != nil || ticks < 0 {
		return fmt.Errorf("%w: invalid accountExpires", ErrDirectory)
	}

	user.Disabled = flags&0x2 != 0
	if ticks != 0 && ticks != math.MaxInt64 {
		const (
			ticksPerSecond  = 10_000_000
			unixEpochOffset = 11_644_473_600
		)

		user.ExpiresAt = time.Unix(
			ticks/ticksPerSecond-unixEpochOffset,
			ticks%ticksPerSecond*100,
		)
	}

	return nil
}

// groups объединяет обычные, основные и унаследованные от основной группы членства.
func (c *Client) groups(
	conn connection,
	deadline time.Time,
	dn string,
	guid uuid.UUID,
) ([]Group, error) {
	user, err := c.searchUserAtDN(conn, deadline, dn)
	if errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf(
			"%w: user disappeared during group lookup",
			ErrDirectory,
		)
	}

	if err != nil {
		return nil, err
	}

	if user.GUID != guid {
		return nil, fmt.Errorf(
			"%w: user changed during group lookup",
			ErrDirectory,
		)
	}

	nested, err := c.nestedGroups(conn, deadline, dn)
	if err != nil {
		return nil, err
	}

	sid := userSID(conn, deadline, dn)
	if sid.err != nil {
		return nil, sid.err
	}

	if len(sid.bytes) < 12 {
		return nil, fmt.Errorf("%w: invalid objectSid", ErrDirectory)
	}

	rid, err := strconv.ParseUint(sid.primaryRID, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid primaryGroupID", ErrDirectory)
	}

	primarySID := append([]byte(nil), sid.bytes...)
	binary.LittleEndian.PutUint32(primarySID[len(primarySID)-4:], uint32(rid))

	if timeoutErr := setRemaining(conn, deadline); timeoutErr != nil {
		return nil, timeoutErr
	}

	primaryReq := ldap.NewSearchRequest(
		c.cfg.BaseDN,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		2,
		0,
		false,
		"(&(objectClass=group)(objectSid="+escapeBinary(primarySID)+"))",
		[]string{objectGUIDAttribute},
		nil,
	)

	primary, err := conn.Search(primaryReq)
	if err != nil {
		return nil, directoryError("primary group lookup", err)
	}

	if primary == nil || len(primary.Referrals) != 0 ||
		len(primary.Entries) != 1 {
		return nil, fmt.Errorf("%w: primary group lookup", ErrDirectory)
	}

	primaryParents, err := c.nestedGroups(conn, deadline, primary.Entries[0].DN)
	if err != nil {
		return nil, err
	}

	byGUID := make(map[uuid.UUID]Group)

	for _, entry := range slices.Concat(nested, primary.Entries, primaryParents) {
		id, err := parseGUID(entry.GetRawAttributeValue(objectGUIDAttribute))
		if err != nil {
			return nil, err
		}

		byGUID[id] = Group{GUID: id, DN: entry.DN}
	}

	out := make([]Group, 0, len(byGUID))
	for _, group := range byGUID {
		out = append(out, group)
	}

	return out, nil
}

// nestedGroups получает всех предков DN через правило AD LDAP_MATCHING_RULE_IN_CHAIN.
func (c *Client) nestedGroups(
	conn connection,
	deadline time.Time,
	dn string,
) ([]*ldap.Entry, error) {
	paging := ldap.NewControlPaging(500)
	req := ldap.NewSearchRequest(
		c.cfg.BaseDN,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		0,
		0,
		false,
		"(&(objectClass=group)(member:1.2.840.113556.1.4.1941:="+ldap.EscapeFilter(
			dn,
		)+"))",
		[]string{objectGUIDAttribute},
		[]ldap.Control{paging},
	)

	var entries []*ldap.Entry

	for {
		if err := setRemaining(conn, deadline); err != nil {
			return nil, err
		}

		result, err := conn.Search(req)
		if err != nil {
			return nil, directoryError("nested groups", err)
		}

		if result == nil || len(result.Referrals) != 0 {
			return nil, fmt.Errorf(
				"%w: incomplete nested groups search",
				ErrDirectory,
			)
		}

		page, ok := ldap.FindControl(result.Controls, ldap.ControlTypePaging).(*ldap.ControlPaging)
		if !ok {
			return nil, fmt.Errorf(
				"%w: missing nested groups paging response",
				ErrDirectory,
			)
		}

		entries = append(entries, result.Entries...)
		if len(page.Cookie) == 0 {
			return entries, nil
		}

		paging.SetCookie(page.Cookie)
	}
}

// sidValues сохраняет SID и RID основной группы из записи пользователя.
type sidValues struct {
	// bytes — байты SID, полученные из LDAP.
	bytes []byte
	// primaryRID — идентификатор основной группы в SID.
	primaryRID string
	// err — ошибка тестового отзыва.
	err error
}

// userSID читает SID и RID отдельным запросом к исходной записи.
func userSID(conn connection, deadline time.Time, dn string) sidValues {
	if err := setRemaining(conn, deadline); err != nil {
		return sidValues{err: err}
	}

	req := ldap.NewSearchRequest(
		dn,
		ldap.ScopeBaseObject,
		ldap.NeverDerefAliases,
		1,
		0,
		false,
		"(objectClass=*)",
		[]string{objectSIDAttribute, primaryGroupIDAttribute},
		nil,
	)

	result, err := conn.Search(req)
	if err != nil {
		return sidValues{err: directoryError("user SID lookup", err)}
	}

	if result == nil || len(result.Referrals) != 0 || len(result.Entries) != 1 {
		return sidValues{err: fmt.Errorf("%w: user SID lookup", ErrDirectory)}
	}

	return sidValues{
		bytes: result.Entries[0].GetRawAttributeValue(objectSIDAttribute),
		primaryRID: result.Entries[0].GetAttributeValue(
			primaryGroupIDAttribute,
		),
	}
}

// parseGUID переводит смешанный порядок байтов AD objectGUID в UUID.
func parseGUID(raw []byte) (uuid.UUID, error) {
	if len(raw) != 16 {
		return uuid.Nil, fmt.Errorf("%w: invalid objectGUID", ErrDirectory)
	}

	reordered := append([]byte(nil), raw...)

	reordered[0], reordered[1], reordered[2], reordered[3] = raw[3], raw[2], raw[1], raw[0]
	reordered[4], reordered[5] = raw[5], raw[4]
	reordered[6], reordered[7] = raw[7], raw[6]

	id, err := uuid.FromBytes(reordered)
	if err != nil {
		return uuid.Nil, fmt.Errorf(
			"%w: invalid objectGUID: %w",
			ErrDirectory,
			err,
		)
	}

	return id, nil
}

// guidBytes кодирует UUID в порядок байтов LDAP objectGUID.
func guidBytes(id uuid.UUID) []byte {
	raw := append([]byte(nil), id[:]...)

	raw[0], raw[1], raw[2], raw[3] = id[3], id[2], id[1], id[0]
	raw[4], raw[5] = id[5], id[4]
	raw[6], raw[7] = id[7], id[6]

	return raw
}

// escapeBinary кодирует двоичное значение для LDAP-фильтра по RFC 4515.
func escapeBinary(raw []byte) string {
	var b strings.Builder

	for _, v := range raw {
		fmt.Fprintf(&b, "\\%02x", v)
	}

	return b.String()
}
