package ldap

import (
	"errors"
	"fmt"
	"time"

	ldap "github.com/go-ldap/ldap/v3"
	"github.com/google/uuid"
)

// ErrNotFound означает, что полный поиск не нашёл объект в AD.
var ErrNotFound = errors.New("LDAP object not found")

// MappingDirectory читает объекты AD сервисной учёткой для ведения сопоставлений.
type MappingDirectory interface {
	// LookupLogin находит пользователя и его группы по логину.
	LookupLogin(login string) (User, error)
	// LookupGroup находит группу по неизменяемому идентификатору.
	LookupGroup(guid uuid.UUID) (Group, error)
}

// LookupLogin читает пользователя и его группы без проверки его пароля.
func (c *Client) LookupLogin(login string) (User, error) {
	return c.withConnection(
		func(conn connection, deadline time.Time) (User, error) {
			if err := c.serviceBind(conn, deadline); err != nil {
				return User{}, err
			}

			filter := "(" + c.cfg.EffectiveLoginAttribute() + "=" + ldap.EscapeFilter(
				login,
			) + ")"

			user, err := c.searchUser(conn, deadline, filter)
			if err != nil {
				return User{}, err
			}

			user.Groups, err = c.groups(conn, deadline, user.DN, user.GUID)

			return user, err
		},
	)
}

// LookupGroup читает текущий DN группы AD после поиска по objectGUID.
func (c *Client) LookupGroup(guid uuid.UUID) (Group, error) {
	result, err := c.withConnection(
		func(conn connection, deadline time.Time) (User, error) {
			if err := c.serviceBind(conn, deadline); err != nil {
				return User{}, err
			}

			return c.searchGroup(conn, deadline, guid)
		},
	)

	return Group{GUID: result.GUID, DN: result.DN}, err
}

// searchGroup возвращает DN единственной найденной группы.
func (c *Client) searchGroup(
	conn connection,
	deadline time.Time,
	guid uuid.UUID,
) (User, error) {
	if err := setRemaining(conn, deadline); err != nil {
		return User{}, err
	}

	filter := "(&(objectClass=group)(objectGUID=" + escapeBinary(
		guidBytes(guid),
	) + "))"

	result, err := conn.Search(ldap.NewSearchRequest(
		c.cfg.BaseDN,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		2,
		0,
		false,
		filter,
		[]string{objectGUIDAttribute},
		nil,
	))
	if err != nil {
		return User{}, directoryError("search AD group", err)
	}

	if len(result.Referrals) != 0 || len(result.Entries) > 1 {
		return User{}, fmt.Errorf(
			"%w: incomplete or ambiguous group search",
			ErrDirectory,
		)
	}

	if len(result.Entries) == 0 {
		return User{}, ErrNotFound
	}

	entry := result.Entries[0]
	found, err := parseGUID(entry.GetRawAttributeValue(objectGUIDAttribute))

	if err != nil || found != guid || entry.DN == "" {
		return User{}, fmt.Errorf("%w: invalid AD group identity", ErrDirectory)
	}

	return User{GUID: found, DN: entry.DN}, nil
}
