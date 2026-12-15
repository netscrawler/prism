package connection

import (
	"context"
	"errors"
	"testing"

	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

type usageFinderFunc func(context.Context, Kind, string) ([]Usage, error)

func (find usageFinderFunc) Find(
	ctx context.Context,
	kind Kind,
	name string,
) ([]Usage, error) {
	return find(ctx, kind, name)
}

func readService(
	t *testing.T,
	source *Source,
	finder UsageFinder,
) (*Service, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	t.Cleanup(func() { require.NoError(t, pool.ExpectationsWereMet()) })

	service := NewService(
		source,
		pool,
		func(*sqlcgen.Queries, *Source) UsageFinder {
			return finder
		},
	)

	return service, pool
}

func TestServiceGetReturnsUsageAndOnlySecretPresence(t *testing.T) {
	t.Parallel()

	const password = "fixture-password"

	key := connectionKey{kind: Prometheus, name: DefaultName}
	source := &Source{config: staticProvider([]Entry{{
		Kind: key.kind,
		Name: key.name,
		Config: PrometheusConfig{
			URL: "https://prom.example",
			BasicAuth: &PrometheusBasicAuth{
				User:     "reader",
				Password: password,
			},
		},
	}})}
	uses := []Usage{{
		ReportID:   uuid.New(),
		ReportName: "archived report",
		Archived:   true,
		NodeIDs:    []string{"metrics"},
	}}
	finder := usageFinderFunc(
		func(_ context.Context, kind Kind, name string) ([]Usage, error) {
			require.Equal(t, key.kind, kind)
			require.Equal(t, key.name, name)

			return uses, nil
		},
	)
	service, pool := readService(t, source, finder)
	id := configConnectionID(key)

	pool.ExpectQuery("ListRunsUsingConnection").
		WithArgs(true, string(key.kind), key.name, pgtype.UUID{Valid: true}).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	detail, err := service.Get(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, id, detail.ID)
	require.Equal(t, ConfigMode, detail.Source)
	require.Equal(t, uses, detail.Usage)
	require.Equal(
		t,
		map[string]bool{"bearer_token": false, "basic_auth.password": true},
		detail.Secrets,
	)
	require.Equal(
		t,
		map[string]any{"user": "reader"},
		detail.Properties["basic_auth"],
	)

	delete(source.config, key)

	_, err = service.Get(t.Context(), id)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestServiceGetPropagatesUsageFinderError(t *testing.T) {
	t.Parallel()

	key := connectionKey{kind: Prometheus, name: "metrics"}
	source := &Source{config: staticProvider([]Entry{{
		Kind: key.kind,
		Name: key.name,
		Config: PrometheusConfig{
			URL: "https://prom.example",
		},
	}})}
	findErr := errors.New("usage lookup failed")
	service, _ := readService(
		t, source,
		usageFinderFunc(func(context.Context, Kind, string) ([]Usage, error) {
			return nil, findErr
		}),
	)

	_, err := service.Get(t.Context(), configConnectionID(key))
	require.ErrorIs(t, err, findErr)
}

func TestServiceGetRedactsCredentialsInLegacyConfig(t *testing.T) {
	t.Parallel()

	const password = "fixture-password"

	key := connectionKey{kind: HTTP, name: "legacy"}
	headers := map[string]string{
		"Accept":        "application/json",
		"Authorization": password,
		"x-token":       password,
	}
	source := &Source{config: staticProvider([]Entry{{
		Kind: key.kind,
		Name: key.name,
		Config: HTTPConfig{
			BaseURL:    "https://user:" + password + "@example.test",
			AuthHeader: "X-Token",
			Headers:    headers,
		},
	}})}
	service, pool := readService(
		t, source,
		usageFinderFunc(func(context.Context, Kind, string) ([]Usage, error) {
			return nil, nil
		}),
	)

	pool.ExpectQuery("ListRunsUsingConnection").
		WithArgs(true, string(key.kind), key.name, pgtype.UUID{Valid: true}).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	detail, err := service.Get(t.Context(), configConnectionID(key))
	require.NoError(t, err)
	require.NotContains(t, detail.Properties, "base_url")
	require.Equal(
		t,
		map[string]string{"Accept": "application/json"},
		detail.Properties["headers"],
	)
	require.Equal(
		t,
		map[string]bool{"token": false, "password": false},
		detail.Secrets,
	)
	require.Len(t, headers, 3)
}
