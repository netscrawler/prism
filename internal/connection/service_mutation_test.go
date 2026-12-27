package connection

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	"prism/internal/audit"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestServiceUpdatePreservesDSNAndAuditsWithoutIt(t *testing.T) {
	t.Parallel()

	const dsn = "postgres://reader:fixture-password@example.test/report"

	ctx, service, pool, cipher := mutationFixture(
		t,
		[]Usage{{ReportID: uuid.New()}},
	)
	id := uuid.New()
	dbID := pgtype.UUID{Bytes: id, Valid: true}

	fields := map[string]string{"dsn": dsn}
	ciphertext, err := service.source.store.encryptSecrets(
		Postgres,
		"metrics",
		fields,
	)
	require.NoError(t, err)

	pool.ExpectBegin()
	expectMutationLock(pool, dbID, ciphertext)
	pool.ExpectQuery("UpdateConnection").
		WithArgs([]byte(`{"max_conns":0,"read_only":false,"statement_timeout":0}`),
			mutationBytes(func(data []byte) {
				decrypted, decryptErr := NewStore(
					nil,
					cipher,
				).decryptSecrets(Postgres, "metrics", data)
				require.NoError(t, decryptErr)
				require.Equal(t, fields, decrypted)
			}), pgtype.UUID{}, "admin", dbID, (*string)(nil)).
		WillReturnRows(pgxmock.NewRows([]string{"revision", "updated_at"}).AddRow(int64(5), pgtype.Timestamptz{}))
	pool.ExpectExec("InsertAuditEvent").WithArgs(
		pgtype.UUID{}, "admin", pgxmock.AnyArg(), "session", "connection.update", "connection",
		id.String(), "success", mutationBytes(func(data []byte) {
			require.NotContains(t, string(data), "fixture-password")
			require.Contains(t, string(data), `"dsn":true`)
			require.Contains(t, string(data), `"report_ids"`)
		}), "",
	).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	detail, err := service.Update(ctx, id, 4, WriteInput{
		Name: "metrics",
		Kind: Postgres,
		Properties: map[string]json.RawMessage{
			"read_only": json.RawMessage("false"),
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(5), detail.Revision)
	require.True(t, detail.Secrets["dsn"])
	require.Len(t, detail.Usage, 1)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestServiceRejectsNullDSN(t *testing.T) {
	t.Parallel()

	ctx, service, pool, _ := mutationFixture(t, nil)
	id := uuid.New()

	pool.ExpectBegin()
	expectMutationLock(pool, pgtype.UUID{Bytes: id, Valid: true}, nil)
	pool.ExpectRollback()

	_, err := service.Update(ctx, id, 4, WriteInput{
		Name: "metrics", Kind: Postgres,
		Secrets: map[string]json.RawMessage{"dsn": json.RawMessage("null")},
	})
	require.ErrorIs(t, err, ErrInvalidMutation)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestServiceDeleteOfConnectionUsedByArchivedReport(t *testing.T) {
	t.Parallel()

	usage := Usage{
		ReportID: uuid.New(),
		Archived: true,
		NodeIDs:  []string{"node"},
	}
	ctx, service, pool, _ := mutationFixture(t, []Usage{usage})
	id := uuid.New()

	pool.ExpectBegin()
	expectMutationLock(pool, pgtype.UUID{Bytes: id, Valid: true}, nil)
	pool.ExpectQuery("ListRunsUsingConnection").
		WithArgs(pgxmock.AnyArg(), pgtype.UUID{Bytes: id, Valid: true}).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))
	pool.ExpectRollback()

	var inUse *InUseError

	require.ErrorAs(t, service.Delete(ctx, id, 4), &inUse)
	require.Equal(t, []Usage{usage}, inUse.Usage)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestServiceReturnsCurrentRevisionOnConflict(t *testing.T) {
	t.Parallel()

	ctx, service, pool, _ := mutationFixture(t, nil)
	id := uuid.New()

	pool.ExpectBegin()
	expectMutationLock(pool, pgtype.UUID{Bytes: id, Valid: true}, nil)
	pool.ExpectRollback()

	var conflict *RevisionConflictError

	require.ErrorAs(t, service.Delete(ctx, id, 3), &conflict)
	require.Equal(t, int64(4), conflict.Current)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestServiceRollsBackOnAuditFailureAndRedactsError(t *testing.T) {
	t.Parallel()

	ctx, service, pool, _ := mutationFixture(t, nil)
	id := uuid.New()
	arg := pgtype.UUID{Bytes: id, Valid: true}

	pool.ExpectBegin()
	expectMutationLock(pool, arg, nil)
	pool.ExpectQuery("ListRunsUsingConnection").
		WithArgs(pgxmock.AnyArg(), arg).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))
	pool.ExpectExec("DeleteConnection").WithArgs(arg).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec("InsertAuditEvent").WithArgs(
		pgtype.UUID{}, "admin", pgxmock.AnyArg(), "session", "connection.delete", "connection",
		id.String(), "success", pgxmock.AnyArg(), "",
	).
		WillReturnError(errors.New("fixture-password"))
	pool.ExpectRollback()

	err := service.Delete(ctx, id, 4)
	require.ErrorIs(t, err, ErrMutationFailed)
	require.NotContains(t, err.Error(), "fixture-password")
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMutationRequiresFreshCredentials(t *testing.T) {
	t.Parallel()

	previous := PrometheusConfig{
		URL:       "https://prom.example",
		BasicAuth: &PrometheusBasicAuth{User: "reader", Password: "password"},
	}
	input := WriteInput{
		Kind: Prometheus,
		Properties: map[string]json.RawMessage{
			"url": json.RawMessage(`"https://other.example"`),
		},
	}
	_, err := input.config(Entry{Config: previous})
	require.ErrorIs(t, err, ErrInvalidMutation)

	input.Properties["url"] = json.RawMessage(`"https://prom.example"`)
	input.Properties["basic_auth"] = json.RawMessage(`{"user":"reader"}`)

	cfg, err := input.config(Entry{Config: previous})
	require.NoError(t, err)
	require.Equal(t, previous, cfg)

	for _, tc := range []struct {
		kind  Kind
		prior any
		patch string
	}{
		{HTTP, HTTPConfig{BaseURL: "https://a", Auth: "bearer", Token: "old"}, `{"base_url":"https://a:444","auth":"bearer"}`},
		{HTTP, HTTPConfig{BaseURL: "https://a", Auth: "bearer", Token: "old"}, `{"base_url":"https://a","auth":"bearer","headers":{"Host":"b"}}`},
		{HTTP, HTTPConfig{BaseURL: "https://a", Auth: "basic", User: "old", Password: "old"}, `{"base_url":"https://a","auth":"basic","user":"new"}`},
		{Jira, JiraConfig{JiraHost: "https://a", AuthToken: "old"}, `{"JiraHost":"http://a"}`},
		{Grafana, GrafanaConfig{URL: "https://a", Token: "old"}, `{"url":"https://a/path"}`},
		{Zabbix, ZabbixConfig{URL: "https://a", Token: "old"}, `{"url":"https://b"}`},
		{Prometheus, previous, `{"url":"https://prom.example","basic_auth":{"user":"other"}}`},
		{Prometheus, PrometheusConfig{Grafana: "g", DatasourceUID: "d", BearerToken: "old"}, `{"grafana":"g","datasource_uid":"other"}`},
	} {
		in := WriteInput{Kind: tc.kind}
		require.NoError(t, json.Unmarshal([]byte(tc.patch), &in.Properties))

		_, err := in.config(Entry{Config: tc.prior})
		require.ErrorIs(t, err, ErrInvalidMutation, tc.patch)
	}
}

type mutationBytes func([]byte)

func TestWriteInputDoesNotRegisterUnstoredSecret(t *testing.T) {
	t.Parallel()

	const value = "fixture-secret-only-in-request"

	input := WriteInput{
		Kind: Grafana,
		Secrets: map[string]json.RawMessage{
			"token": json.RawMessage(`"` + value + `"`),
		},
	}
	cfg, err := input.config(Entry{})
	require.NoError(t, err)
	require.Equal(t, GrafanaConfig{Token: value}, cfg)
	require.Equal(t, value, secret.Redact(value))
}

func (check mutationBytes) Match(v any) bool {
	data, ok := v.([]byte)
	if ok {
		check(data)
	}

	return ok
}

func mutationFixture(
	t *testing.T,
	usage []Usage,
) (context.Context, *Service, pgxmock.PgxPoolIface, *secret.Cipher) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	source := &Source{
		store: NewStore(sqlcgen.New(pool), cipher),
	}
	service := NewService(
		source,
		pool,
		func(*sqlcgen.Queries) UsageFinder {
			return usageFinderFunc(
				func(context.Context, Kind, string) ([]Usage, error) {
					return usage, nil
				},
			)
		},
	)
	ctx := audit.WithActor(
		t.Context(),
		audit.Actor{Login: "admin", Method: audit.MethodSession},
	)

	return ctx, service, pool, cipher
}

func expectMutationLock(
	pool pgxmock.PgxPoolIface,
	id pgtype.UUID,
	ciphertext []byte,
) {
	pool.ExpectQuery("LockConnectionEditor").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgtype.UUID{}))
	pool.ExpectQuery("LockConnectionByID").WithArgs(id).
		WillReturnRows(pgxmock.NewRows([]string{
			"id",
			"name",
			"kind",
			"properties",
			"secrets",
			"revision",
			"updated_at",
			"updated_by_id",
			"updated_by_login", "http_secret_name",
		}).AddRow(id, "metrics", string(Postgres), []byte("{}"), ciphertext, int64(4), pgtype.Timestamptz{}, pgtype.UUID{}, "admin", (*string)(nil)))

	pool.ExpectQuery("ListManagedConnections").
		WithArgs(pgxmock.AnyArg(), id, "", false).
		WillReturnRows(pgxmock.NewRows([]string{
			"id",
			"name",
			"kind",
			"properties",
			"secrets",
			"revision",
			"updated_at",
			"updated_by_id",
			"updated_by_login", "http_secret_name",
			"mask",
			"can_manage",
			"link_allowed", "credential_id",
		}).AddRow(id, "metrics", string(Postgres), []byte("{}"), ciphertext, int64(4), pgtype.Timestamptz{}, pgtype.UUID{}, "admin", (*string)(nil), int32(7), true, true, pgtype.UUID{}))
}

func TestHTTPLinkedInput(t *testing.T) {
	t.Parallel()

	previous := Entry{
		Config:         HTTPConfig{BaseURL: "https://a", Auth: "bearer"},
		HTTPSecretName: "shared",
	}
	input := WriteInput{Kind: HTTP, Properties: map[string]json.RawMessage{
		"base_url": json.RawMessage(
			`"https://a"`,
		),
		"auth": json.RawMessage(`"bearer"`),
	}}
	cfg, err := input.config(previous)
	require.NoError(t, err)
	require.Equal(t, previous.Config, cfg)

	input.Properties["base_url"] = json.RawMessage(`"https://a:444"`)
	_, err = input.config(previous)
	require.ErrorIs(t, err, ErrInvalidMutation)

	id := uuid.New()
	for _, cmd := range []HTTPCredential{
		{},
		{Action: "use"},
		{Action: "use", ID: id, Value: "ignored"},
		{Action: "local", ID: id},
		{Action: "replace", ID: id, Host: "a", Value: "new", ETag: "old"},
		{Action: "create", Name: "new", Host: "a"},
	} {
		input.HTTPCredential = &cmd
		_, err = input.config(previous)
		require.ErrorIs(t, err, ErrInvalidMutation)
	}

	input.HTTPCredential = &HTTPCredential{Action: "use", ID: id}
	input.Secrets = map[string]json.RawMessage{
		"token": json.RawMessage(`"new"`),
	}
	_, err = input.config(previous)
	require.ErrorIs(t, err, ErrInvalidMutation)

	input.HTTPCredential = &HTTPCredential{Action: "local"}
	cfg, err = input.config(previous)
	require.NoError(t, err)
	require.Equal(
		t,
		HTTPConfig{BaseURL: "https://a:444", Auth: "bearer", Token: "new"},
		cfg,
	)
	delete(input.Properties, "auth")

	input.Secrets = nil
	cfg, err = input.config(previous)
	require.NoError(t, err)
	require.Equal(t, HTTPConfig{BaseURL: "https://a:444"}, cfg)
}

func TestHTTPConfigEquality(t *testing.T) {
	t.Parallel()

	before := HTTPConfig{Token: "old"}
	after := before

	after.Headers = map[string]string{}
	require.True(t, sameHTTPConfig(before, after))

	after.Headers["X-Label"] = "one"
	require.False(t, sameHTTPConfig(before, after))

	before.Headers = map[string]string{"X-Other": "two", "X-Label": "one"}
	after.Headers["X-Other"] = "two"
	require.True(t, sameHTTPConfig(before, after))

	after.Token = ""
	require.False(t, sameHTTPConfig(before, after))

	after.Token = "new"
	require.False(t, sameHTTPConfig(before, after))
}
