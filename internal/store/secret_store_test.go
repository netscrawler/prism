package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"testing"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newSecretStore создаёт тестовое хранилище с подготовленными зависимостями.
func newSecretStore(
	t *testing.T,
	withKey bool,
) (*SecretStore, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	s := &SecretStore{pool: pool, q: sqlcgen.New(pool)}

	if withKey {
		k := make([]byte, 32)
		_, err := rand.Read(k)
		require.NoError(t, err)

		s.cipher, err = secret.NewCipher(base64.StdEncoding.EncodeToString(k))
		require.NoError(t, err)
	}

	return s, pool
}

// TestSecretStore_SetGetRoundtrip проверяет шифрование при сохранении и расшифрование при чтении секрета.
func TestSecretStore_SetGetRoundtrip(t *testing.T) {
	s, pool := newSecretStore(t, true)

	pool.ExpectExec("insert into secrets").
		WithArgs("tok", pgxmock.AnyArg(), "billing.local:8080", pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	require.NoError(t, s.Set(
		context.Background(), "tok", " Billing.Local:8080 ", "plain-value-1"))

	// Достаём шифртекст через повторный Encrypt нельзя (nonce случайный), поэтому шифруем сами.
	stored, err := s.cipher.Encrypt(
		"tok",
		"billing.local:8080",
		"plain-value-1",
	)
	require.NoError(t, err)
	assert.NotContains(t, stored, "plain-value-1")

	pool.ExpectQuery("select value, host from secrets").
		WithArgs("tok").
		WillReturnRows(pgxmock.NewRows([]string{"value", "host"}).
			AddRow(stored, "billing.local:8080"))

	got, host, err := s.Get(context.Background(), "tok")
	require.NoError(t, err)
	assert.Equal(t, "plain-value-1", got)
	assert.Equal(t, "billing.local:8080", host)
	assert.Equal(t, "***", secret.Redact("plain-value-1"))
	require.NoError(t, pool.ExpectationsWereMet())
}

// TestSecretStore_NoKey проверяет ошибку сохранения и чтения без ключа шифрования.
func TestSecretStore_NoKey(t *testing.T) {
	s, _ := newSecretStore(t, false)

	require.ErrorContains(
		t,
		s.Set(context.Background(), "a", "h", "b"),
		"SECRETS_KEY is not set",
	)

	_, _, err := s.Get(context.Background(), "a")
	require.ErrorContains(t, err, "SECRETS_KEY is not set")
}

// TestSecretStore_GetNotFound проверяет ошибку чтения отсутствующего секрета.
func TestSecretStore_GetNotFound(t *testing.T) {
	s, pool := newSecretStore(t, true)

	pool.ExpectQuery("select value, host from secrets").
		WithArgs("nope").
		WillReturnError(pgx.ErrNoRows)

	_, _, err := s.Get(context.Background(), "nope")
	require.ErrorContains(t, err, `"nope" not found`)
}

// TestSecretStore_SetEmptyHost проверяет отказ сохранять секрет без хоста.
func TestSecretStore_SetEmptyHost(t *testing.T) {
	s, _ := newSecretStore(t, true)

	require.ErrorContains(
		t,
		s.Set(context.Background(), "a", " ", "b"),
		"host is empty",
	)
}

// TestSecretStore_GetHostTampered проверяет отказ расшифровывать секрет после подмены хоста.
func TestSecretStore_GetHostTampered(t *testing.T) {
	s, pool := newSecretStore(t, true)

	stored, err := s.cipher.Encrypt("tok", "billing.local", "v")
	require.NoError(t, err)

	pool.ExpectQuery("select value, host from secrets").
		WithArgs("tok").
		WillReturnRows(pgxmock.NewRows([]string{"value", "host"}).
			AddRow(stored, "evil.example"))

	_, _, err = s.Get(context.Background(), "tok")
	require.Error(t, err)
}

// TestSecretStore_List проверяет перечисление имён секретов и связанных хостов.
func TestSecretStore_List(t *testing.T) {
	s, pool := newSecretStore(t, false)

	pool.ExpectQuery("select name, host from secrets").
		WillReturnRows(pgxmock.NewRows([]string{"name", "host"}).
			AddRow("a", "h1").AddRow("b", "h2"))

	got, err := s.List(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []SecretInfo{{"a", "h1"}, {"b", "h2"}}, got)
}

func TestSecretStoreListMetadataIncludesArchivedUsageWithoutCipher(
	t *testing.T,
) {
	s, pool := newSecretStore(t, false)
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	reportID := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	pool.ExpectQuery("ListSecretMetadata").WithArgs("tok", int64(4), int64(2)).
		WillReturnRows(pgxmock.NewRows([]string{
			"id",
			"name",
			"host",
			"revision",
			"updated_at",
			"updated_by_id",
			"updated_by_login",
		}).AddRow(id, "tok", "billing.local", int64(3), pgtype.Timestamptz{}, pgtype.UUID{}, "ctl"))
	pool.ExpectQuery("CountSecretMetadata").WithArgs("tok").
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(8)))
	pool.ExpectQuery("ListSecretUsage").WithArgs([]string{"tok"}).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "archived", "node", "secret_name"}).
			AddRow(reportID, "report", true, []byte(`{"id":"billing","component":"src.http","connection":"api","properties":{"secret":"tok"}}`), "tok"),
		)

	pool.ExpectQuery("ListRunsUsingSecrets").WithArgs([]string{"tok"}).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))

	items, total, err := s.ListMetadata(t.Context(), "tok", 2, 4)
	require.NoError(t, err)
	require.Equal(t, int64(8), total)
	require.Len(t, items, 1)
	require.Equal(t, id, items[0].ID)
	require.Equal(t, "billing.local", items[0].Host)
	require.Equal(t, int64(3), items[0].Revision)
	require.Equal(t, "ctl", items[0].UpdatedByLogin)
	require.Len(t, items[0].Usage, 1)

	usage := items[0].Usage[0]
	require.True(t, usage.Archived)
	require.Equal(t, uuid.UUID(reportID.Bytes), usage.ReportID)
	require.Equal(t, "billing", usage.Node.ID)
	require.Equal(t, "api", usage.Node.Connection)
	require.NoError(t, pool.ExpectationsWereMet())
}

// TestSecretStore_Delete проверяет удаление секрета и обработку отсутствующей записи.
func TestSecretStore_Delete(t *testing.T) {
	s, pool := newSecretStore(t, false)

	pool.ExpectBegin()
	expectSecretLock(pool, "ok")
	pool.ExpectQuery("ReportUsesSecret").WithArgs("ok").
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
	pool.ExpectQuery("ListRunsUsingSecrets").WithArgs([]string{"ok"}).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
	pool.ExpectExec("delete from secrets").WithArgs("ok").
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectCommit()
	require.NoError(t, s.Delete(t.Context(), "ok"))

	pool.ExpectBegin()
	pool.ExpectQuery("LockSecretForDelete").
		WithArgs("gone").
		WillReturnError(pgx.ErrNoRows)
	pool.ExpectRollback()
	require.ErrorContains(t, s.Delete(t.Context(), "gone"), `"gone" not found`)

	pool.ExpectBegin()
	expectSecretLock(pool, "used")
	pool.ExpectQuery("ReportUsesSecret").WithArgs("used").
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))
	pool.ExpectRollback()
	require.ErrorContains(
		t,
		s.Delete(t.Context(), "used"),
		`secret "used" is used by reports`,
	)
	require.NoError(t, pool.ExpectationsWereMet())
}

func expectSecretLock(pool pgxmock.PgxPoolIface, name string) {
	pool.ExpectQuery("LockSecretForDelete").WithArgs(name).
		WillReturnRows(pgxmock.NewRows([]string{"name"}).AddRow(name))
}
