package ldap

import (
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"support_bot/internal/web"

	golap "github.com/go-ldap/ldap/v3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeConn подменяет LDAP-операции, сохраняя проверяемый порядок bind.
type fakeConn struct {
	// search — подмена обычного LDAP-поиска.
	search func(*golap.SearchRequest) (*golap.SearchResult, error)
	// paging — подмена постраничного LDAP-поиска.
	paging func(*golap.SearchRequest) (*golap.SearchResult, error)
	// binds — порядок выполненных операций bind.
	binds []string
}

// Bind записывает DN каждого bind для проверки порядка входа.
func (f *fakeConn) Bind(user, _ string) error {
	f.binds = append(f.binds, user)

	return nil
}

// Search возвращает заданный тестом результат LDAP-поиска.
func (f *fakeConn) Search(
	r *golap.SearchRequest,
) (*golap.SearchResult, error) {
	if golap.FindControl(r.Controls, golap.ControlTypePaging) == nil {
		return f.search(r)
	}

	result, err := f.paging(r)
	if result != nil && result.Controls == nil {
		result.Controls = []golap.Control{golap.NewControlPaging(0)}
	}

	return result, err
}

// StartTLS для теста всегда завершается успешно.
func (f *fakeConn) StartTLS(*tls.Config) error { return nil }

// SetTimeout оставляет тестовый транспорт без ожидания.
func (f *fakeConn) SetTimeout(time.Duration) {}

// Close завершает тестовое соединение без ошибки.
func (f *fakeConn) Close() error { return nil }

// testClient создаёт два сервера для проверки переключения и общего таймаута.
func testClient(t *testing.T) *Client {
	t.Helper()

	client, err := New(web.LDAPConfig{
		Servers:      []string{"one.example.com:636", "two.example.com:636"},
		Mode:         "ldaps",
		BaseDN:       "dc=example,dc=com",
		BindDN:       "cn=service,dc=example,dc=com",
		BindPassword: "secret",
	})
	require.NoError(t, err)

	return client
}

// entry формирует AD-запись с двоичным objectGUID.
func entry(dn string, guid uuid.UUID, attrs map[string]string) *golap.Entry {
	e := &golap.Entry{DN: dn, Attributes: []*golap.EntryAttribute{{
		Name: "objectGUID", ByteValues: [][]byte{guidBytes(guid)},
	}}}
	for name, value := range attrs {
		e.Attributes = append(e.Attributes, &golap.EntryAttribute{
			Name:       name,
			Values:     []string{value},
			ByteValues: [][]byte{[]byte(value)},
		})
	}

	return e
}

// TestAuthenticateGroupsAndFailover проверяет оба вида вложенности и резервный сервер.
func TestAuthenticateGroupsAndFailover(t *testing.T) {
	client := testClient(t)
	userGUID := uuid.New()
	aGUID := uuid.New()
	bGUID := uuid.New()
	primaryGUID := uuid.New()
	primaryParentGUID := uuid.New()
	userDN := "cn=Ivan,ou=staff,dc=example,dc=com"
	sid := make([]byte, 12)

	sid[0] = 1
	sid[1] = 1
	binary.LittleEndian.PutUint32(sid[8:], 1000)

	user := entry(userDN, userGUID, map[string]string{
		"sAMAccountName": "IVANOV",
		"displayName":    "Ivan Ivanov",
		"mail":           "ivanov@example.com",
		"primaryGroupID": "513",
	})

	user.Attributes = append(
		user.Attributes,
		&golap.EntryAttribute{Name: "objectSid", ByteValues: [][]byte{sid}},
	)

	nested := []*golap.Entry{
		entry("cn=A,dc=example,dc=com", aGUID, nil),
		entry("cn=B,dc=example,dc=com", bGUID, nil),
	}
	primary := entry("cn=Domain Users,dc=example,dc=com", primaryGUID, nil)
	primaryParent := entry(
		"cn=All Staff,dc=example,dc=com",
		primaryParentGUID,
		nil,
	)
	conn := &fakeConn{}

	conn.search = func(r *golap.SearchRequest) (*golap.SearchResult, error) {
		switch r.Filter {
		case "(sAMAccountName=ivanov)", "(objectClass=*)":
			return &golap.SearchResult{Entries: []*golap.Entry{user}}, nil
		default:
			require.Contains(t, r.Filter, "(objectClass=group)")
			require.Contains(t, r.Filter, "objectSid=")

			return &golap.SearchResult{Entries: []*golap.Entry{primary}}, nil
		}
	}
	conn.paging = func(r *golap.SearchRequest) (*golap.SearchResult, error) {
		require.Contains(t, r.Filter, "(objectClass=group)")
		require.Contains(t, r.Filter, "1.2.840.113556.1.4.1941")

		if strings.Contains(r.Filter, golap.EscapeFilter(primary.DN)) {
			return &golap.SearchResult{
				Entries: []*golap.Entry{primaryParent},
			}, nil
		}

		return &golap.SearchResult{Entries: nested}, nil
	}

	attempts := []string{}

	client.dial = func(server string, _ time.Duration) (connection, error) {
		attempts = append(attempts, server)
		if len(attempts) == 1 {
			return nil, errors.New("network down")
		}

		return conn, nil
	}

	got, err := client.Authenticate("ivanov", "password")
	require.NoError(t, err)
	require.Equal(t, userGUID, got.GUID)
	require.Equal(t, "ivanov", got.Login)
	require.ElementsMatch(t, []Group{
		{GUID: aGUID, DN: nested[0].DN},
		{GUID: bGUID, DN: nested[1].DN},
		{GUID: primaryGUID, DN: primary.DN},
		{GUID: primaryParentGUID, DN: primaryParent.DN},
	}, got.Groups)
	require.Equal(
		t,
		[]string{"one.example.com:636", "two.example.com:636"},
		attempts,
	)
	require.Equal(
		t,
		[]string{client.cfg.BindDN, userDN, client.cfg.BindDN},
		conn.binds,
	)
}

// TestAuthenticateEscapesFilterAndRejectsEmptyPassword проверяет границу ввода LDAP.
func TestAuthenticateEscapesFilterAndRejectsEmptyPassword(t *testing.T) {
	client := testClient(t)
	calls := 0
	conn := &fakeConn{
		search: func(r *golap.SearchRequest) (*golap.SearchResult, error) {
			require.Equal(t, "(sAMAccountName=a\\2a\\29\\28uid=\\2a)", r.Filter)

			return &golap.SearchResult{}, nil
		},
	}

	client.dial = func(string, time.Duration) (connection, error) {
		calls++

		return conn, nil
	}

	_, err := client.Authenticate("user", "")
	require.ErrorIs(t, err, ErrInvalidCredentials)
	require.Zero(t, calls)

	_, err = client.Authenticate("a*)(uid=*", "password")
	require.ErrorIs(t, err, ErrInvalidCredentials)
	require.Equal(t, 1, calls)
}

// TestAuthenticateGroupFailureIsError запрещает вход при неполных группах.
func TestAuthenticateGroupFailureIsError(t *testing.T) {
	client := testClient(t)
	id := uuid.New()
	user := entry(
		"cn=user,dc=example,dc=com",
		id,
		map[string]string{"sAMAccountName": "user"},
	)
	conn := &fakeConn{
		search: func(*golap.SearchRequest) (*golap.SearchResult, error) {
			return &golap.SearchResult{Entries: []*golap.Entry{user}}, nil
		},
		paging: func(*golap.SearchRequest) (*golap.SearchResult, error) {
			return nil, errors.New("access denied")
		},
	}

	client.dial = func(string, time.Duration) (connection, error) { return conn, nil }

	_, err := client.Authenticate("user", "password")
	require.ErrorIs(t, err, ErrDirectory)
}

// TestSearchFailureFailsOver переключает сервер после обрыва уже открытого соединения.
func TestSearchFailureFailsOver(t *testing.T) {
	client := testClient(t)
	attempts := 0

	client.dial = func(string, time.Duration) (connection, error) {
		attempts++
		if attempts == 1 {
			return &fakeConn{
				search: func(*golap.SearchRequest) (*golap.SearchResult, error) {
					return nil, io.EOF
				},
			}, nil
		}

		return &fakeConn{
			search: func(*golap.SearchRequest) (*golap.SearchResult, error) {
				return &golap.SearchResult{}, nil
			},
		}, nil
	}

	_, err := client.Authenticate("user", "password")
	require.ErrorIs(t, err, ErrInvalidCredentials)
	require.Equal(t, 2, attempts)
}

// TestSearchFailureReturnsUnavailable проверяет ошибку после отказа всех серверов.
func TestSearchFailureReturnsUnavailable(t *testing.T) {
	client := testClient(t)

	client.dial = func(string, time.Duration) (connection, error) {
		return &fakeConn{
			search: func(*golap.SearchRequest) (*golap.SearchResult, error) {
				return nil, io.EOF
			},
		}, nil
	}

	_, err := client.Authenticate("user", "password")
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestLookupGroupRejectsIncompleteSearch(t *testing.T) {
	guid := uuid.UUID{1}
	groupEntry := entry("CN=Renamed", guid, nil)
	cases := []struct {
		name   string
		result *golap.SearchResult
		want   error
	}{
		{
			"found",
			&golap.SearchResult{Entries: []*golap.Entry{groupEntry}},
			nil,
		},
		{"absent", &golap.SearchResult{}, ErrNotFound},
		{
			"referral",
			&golap.SearchResult{
				Referrals: []string{"ldap://other.example.com"},
			},
			ErrDirectory,
		},
		{
			"ambiguous",
			&golap.SearchResult{
				Entries: []*golap.Entry{groupEntry, groupEntry},
			},
			ErrDirectory,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t)
			conn := &fakeConn{
				search: func(req *golap.SearchRequest) (*golap.SearchResult, error) {
					require.Equal(
						t,
						"(&(objectClass=group)(objectGUID="+escapeBinary(
							guidBytes(guid),
						)+"))",
						req.Filter,
					)

					return tc.result, nil
				},
			}

			c.dial = func(string, time.Duration) (connection, error) { return conn, nil }

			got, err := c.LookupGroup(guid)
			require.ErrorIs(t, err, tc.want)
			require.Equal(
				t,
				[]string{"cn=service,dc=example,dc=com"},
				conn.binds,
			)

			if tc.want == nil {
				require.Equal(t, Group{GUID: guid, DN: groupEntry.DN}, got)
			}
		})
	}
}
