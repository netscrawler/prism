package store

import (
	"context"
	"testing"

	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/dsl"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestNormalizeSecretHost(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{raw: " Billing.Local:8080 ", want: "billing.local:8080"},
		{raw: "localhost", want: "localhost"},
		{raw: "127.0.0.1:8000", want: "127.0.0.1:8000"},
		{raw: "[2001:DB8::1]", want: "2001:db8::1"},
		{raw: "[::1]:8000", want: "[::1]:8000"},
		{raw: "https://billing.local"},
		{raw: "billing.local/path"},
		{raw: "user@billing.local"},
		{raw: "billing.local?x=1"},
		{raw: "billing.local#section"},
		{raw: "billing.local:"},
		{raw: "billing.local:0"},
		{raw: "billing.local:65536"},
		{raw: "billing.local:https"},
		{raw: "[billing.local]:443"},
		{raw: "bad host"},
		{raw: "."},
		{raw: " "},
	} {
		got, err := NormalizeSecretHost(tc.raw)
		if tc.want == "" {
			require.ErrorIs(t, err, ErrInvalidSecretHost, "%q", tc.raw)

			continue
		}

		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
}

func TestCheckSecretHostChangeUsesDirectAndNamedURLPorts(t *testing.T) {
	t.Parallel()

	provider := secretHostConnections{"api": "https://BILLING.local:8080/base"}
	usage := []deps.SecretUsage{
		{Node: dsl.Node{
			ID:        "direct",
			Component: "src.http",
			Properties: []byte(
				`{"card_uuid":"https://billing.local:8081/data"}`,
			),
		}},
		{
			Archived: true,
			Node: dsl.Node{
				ID:         "named",
				Component:  "src.http",
				Connection: "api",
			},
		},
		{
			Node: dsl.Node{
				ID:         "missing",
				Component:  "src.http",
				Connection: "old",
			},
		},
	}

	for _, tc := range []struct {
		host         string
		incompatible []deps.SecretUsage
	}{
		{host: "billing.local", incompatible: usage[2:]},
		{host: "billing.local:8080", incompatible: []deps.SecretUsage{usage[0], usage[2]}},
		{host: "other.local", incompatible: usage},
		{host: "old.local"},
	} {
		got, err := CheckSecretHostChange(
			t.Context(),
			provider,
			"old.local",
			tc.host,
			usage,
		)
		require.NoError(t, err)
		require.Equal(t, tc.incompatible, got, "%s", tc.host)
	}
}

func TestCheckSecretHostChangeTreatsMissingDBConnectionAsIncompatible(
	t *testing.T,
) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	pool.ExpectQuery("GetConnection").WithArgs("http", "missing").
		WillReturnError(pgx.ErrNoRows)

	usage := []deps.SecretUsage{
		{
			Node: dsl.Node{
				ID:         "named",
				Component:  "src.http",
				Connection: "missing",
			},
		},
	}
	got, err := CheckSecretHostChange(
		t.Context(), connection.NewStore(sqlcgen.New(pool), nil),
		"old.local", "new.local", usage,
	)
	require.NoError(t, err)
	require.Equal(t, usage, got)
	require.NoError(t, pool.ExpectationsWereMet())
}

type secretHostConnections map[string]string

func (c secretHostConnections) Get(
	_ context.Context,
	kind connection.Kind,
	name string,
) (connection.Entry, error) {
	raw, ok := c[name]
	if !ok || kind != connection.HTTP {
		return connection.Entry{}, connection.ErrNotFound
	}

	return connection.Entry{Config: connection.HTTPConfig{BaseURL: raw}}, nil
}
