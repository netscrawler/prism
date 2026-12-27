package connection

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"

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
	cfg Entry,
	finder UsageFinder,
) (*Service, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	t.Cleanup(func() { require.NoError(t, pool.ExpectationsWereMet()) })

	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	store := NewStore(sqlcgen.New(pool), cipher)
	properties, ciphertext, err := store.encodeConfig(
		cfg.Kind,
		cfg.Name,
		cfg.Config,
	)
	require.NoError(t, err)

	pool.ExpectQuery("ListManagedConnections").
		WithArgs(pgxmock.AnyArg(), cfg.ID, "", false).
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
		}).AddRow(cfg.ID, cfg.Name, string(cfg.Kind), properties, ciphertext,
			int64(
				1,
			), pgtype.Timestamptz{}, pgtype.UUID{}, "admin", (*string)(nil), int32(7), true, true, pgtype.UUID{}),
		)

	service := NewService(
		&Source{store: store},
		pool,
		func(*sqlcgen.Queries) UsageFinder {
			return finder
		},
	)

	return service, pool
}

func TestServiceGetReturnsUsageAndOnlySecretPresence(t *testing.T) {
	t.Parallel()

	const password = "fixture-password"

	key := connectionKey{kind: Prometheus, name: DefaultName}
	id := uuid.New()
	entry := Entry{
		ID:   pgtype.UUID{Bytes: id, Valid: true},
		Kind: key.kind,
		Name: key.name,
		Config: PrometheusConfig{
			URL: "https://prom.example",
			BasicAuth: &PrometheusBasicAuth{
				User:     "reader",
				Password: password,
			},
		},
	}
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
	service, pool := readService(t, entry, finder)

	pool.ExpectQuery("ListRunsUsingConnection").
		WithArgs(pgxmock.AnyArg(), entry.ID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	detail, err := service.Get(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, id, detail.ID)
	require.Equal(t, DBMode, detail.Source)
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

	pool.ExpectQuery("ListManagedConnections").
		WithArgs(pgxmock.AnyArg(), entry.ID, "", false).
		WillReturnRows(pgxmock.NewRows([]string{"id"}))

	_, err = service.Get(t.Context(), id)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestServiceGetPropagatesUsageFinderError(t *testing.T) {
	t.Parallel()

	key := connectionKey{kind: Prometheus, name: "metrics"}
	id := uuid.New()
	entry := Entry{
		ID:   pgtype.UUID{Bytes: id, Valid: true},
		Kind: key.kind,
		Name: key.name,
		Config: PrometheusConfig{
			URL: "https://prom.example",
		},
	}
	findErr := errors.New("usage lookup failed")
	service, _ := readService(
		t, entry,
		usageFinderFunc(func(context.Context, Kind, string) ([]Usage, error) {
			return nil, findErr
		}),
	)

	_, err := service.Get(t.Context(), id)
	require.ErrorIs(t, err, findErr)
}

func TestServiceGetRejectsCredentialsInPublicProperties(t *testing.T) {
	t.Parallel()

	const password = "fixture-password"

	key := connectionKey{kind: HTTP, name: "legacy"}
	headers := map[string]string{
		httplib.Accept:        "application/json",
		httplib.Authorization: password,
		"x-token":             password,
	}
	id := uuid.New()
	entry := Entry{
		ID:   pgtype.UUID{Bytes: id, Valid: true},
		Kind: key.kind,
		Name: key.name,
		Config: HTTPConfig{
			BaseURL:    "https://user:" + password + "@example.test",
			AuthHeader: httplib.XToken,
			Headers:    headers,
		},
	}
	service, _ := readService(
		t, entry,
		usageFinderFunc(func(context.Context, Kind, string) ([]Usage, error) {
			return nil, nil
		}),
	)

	_, err := service.Get(t.Context(), id)
	require.ErrorIs(t, err, ErrUnsafeProperties)
	require.NotContains(t, err.Error(), password)
}
