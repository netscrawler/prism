package connection

import (
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestB02PostgresInput(t *testing.T) {
	t.Parallel()

	password := "p@ss /?#"
	fields := PostgresFields{
		Host:     "2001:db8::1",
		Port:     5432,
		User:     "data reader",
		Database: "sales data",
		SSLMode:  "require",
	}
	pg := PostgresInput{PostgresFields: fields, Password: &password}
	input := WriteInput{Kind: Postgres, Name: "sales", Postgres: &pg}
	cfg, err := prepareConnectionInput(input, Entry{}, nil)
	require.NoError(t, err)

	dsn := cfg.(PostgresConfig).DSN.Value()
	parsed, err := pgx.ParseConfig(dsn)
	require.NoError(t, err)
	require.Equal(t, pg.Host, parsed.Host)
	require.Equal(t, pg.Database, parsed.Database)
	require.Equal(t, pg.User, parsed.User)
	require.Equal(t, password, parsed.Password)

	previous := Entry{Kind: Postgres, Config: cfg}
	detail := connectionDetail(previous, nil)
	require.Equal(t, pg.PostgresFields, detail.Postgres.PostgresFields)
	require.True(t, detail.Postgres.HasPassword)

	data, err := json.Marshal(detail.Postgres)
	require.NoError(t, err)
	require.NotContains(t, string(data), password)
	require.NotContains(t, string(data), "postgres://")

	audit, err := json.Marshal(mutationAuditState(detail))
	require.NoError(t, err)
	require.NotContains(t, string(audit), dsn)
	require.NotContains(t, string(audit), password)

	pg.Password = nil

	same, err := input.config(previous)
	require.NoError(t, err)
	require.Equal(t, cfg, same)

	for _, field := range []*string{&pg.Host, &pg.SSLMode, &pg.User} {
		old := *field

		*field = "disable"
		_, err = input.config(previous)
		require.ErrorIs(t, err, ErrInvalidMutation)

		*field = old
	}

	pg.Port++

	_, err = input.config(previous)
	require.ErrorIs(t, err, ErrInvalidMutation)

	pg.Password = &password
	_, err = input.config(previous)
	require.NoError(t, err)

	pg.Port = 0
	_, err = input.config(Entry{})
	require.ErrorIs(t, err, ErrInvalidMutation)
}

func TestB02LegacyPostgres(t *testing.T) {
	t.Parallel()

	previous := Entry{
		Kind: Postgres,
		Config: PostgresConfig{
			DSN: "postgres://reader:legacy@db/sales?sslmode=require&application_name=test",
		},
	}
	fields := connectionDetail(previous, nil).Postgres.PostgresFields
	input := WriteInput{
		Kind:     Postgres,
		Postgres: &PostgresInput{PostgresFields: fields},
	}

	input.Postgres.Database = "reports"

	cfg, err := input.config(previous)
	require.NoError(t, err)
	require.Contains(
		t,
		cfg.(PostgresConfig).DSN.Value(),
		"application_name=test",
	)
	require.Contains(t, cfg.(PostgresConfig).DSN.Value(), "sslmode=require")

	previous.Config = PostgresConfig{DSN: "host=db user=reader password=opaque"}
	require.Nil(t, connectionDetail(previous, nil).Postgres)

	_, err = input.config(previous)
	require.ErrorIs(t, err, ErrInvalidMutation)

	input.Postgres = nil
	cfg, err = input.config(previous)
	require.NoError(t, err)
	require.Equal(t, previous.Config, cfg)
}

func TestB02RequiredAddress(t *testing.T) {
	t.Parallel()

	schema, _ := Grafana.Schema()
	require.Contains(t, schema.Required, "url")

	for _, raw := range []string{"", "not a url", "https://:443", "https://db:65536"} {
		b, _ := json.Marshal(raw)
		_, err := prepareConnectionInput(
			WriteInput{
				Name:       "dash",
				Kind:       Grafana,
				Properties: map[string]json.RawMessage{"url": b},
			},
			Entry{},
			nil,
		)
		require.ErrorIs(t, err, ErrInvalidMutation)
	}
}

func TestB02TimeoutBounds(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"-1000000", "1", "2147483648000000"} {
		input := WriteInput{
			Kind: Postgres,
			Properties: map[string]json.RawMessage{
				"statement_timeout": json.RawMessage(value),
			},
			Secrets: map[string]json.RawMessage{
				"dsn": json.RawMessage(`"postgres://db"`),
			},
		}
		_, err := input.config(Entry{})
		require.ErrorIs(t, err, ErrInvalidMutation)
	}
}
