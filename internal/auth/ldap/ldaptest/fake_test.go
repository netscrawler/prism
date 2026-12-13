package ldaptest

import (
	"testing"

	"support_bot/internal/auth/ldap"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestFakeDirectory проверяет поиск и проверку пользователя в тестовом LDAP-каталоге.
func TestFakeDirectory(t *testing.T) {
	guid := uuid.New()
	group := ldap.Group{GUID: uuid.New(), DN: "cn=team,dc=example,dc=com"}
	user := ldap.User{
		GUID:   guid,
		Login:  "ivanov",
		DN:     "cn=ivanov,dc=example,dc=com",
		Groups: []ldap.Group{group},
	}
	directory := &Fake{
		ByLogin:   map[string]ldap.User{"ivanov": user},
		Passwords: map[string]string{"ivanov": "secret"},
	}
	got, err := directory.Authenticate("ivanov", "secret")
	require.NoError(t, err)
	require.Equal(t, user, got)

	groups, err := directory.Groups(user.DN)
	require.NoError(t, err)
	require.Equal(t, []ldap.Group{group}, groups)

	got, err = directory.Lookup(guid)
	require.NoError(t, err)
	require.Equal(t, user, got)

	_, err = directory.Authenticate("ivanov", "wrong")
	require.ErrorIs(t, err, ldap.ErrInvalidCredentials)
}
