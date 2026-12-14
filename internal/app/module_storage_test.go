package app

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestCheckSchemaVersion(t *testing.T) {
	t.Parallel()

	const guide = "docs/system/v2-release.md"

	for _, tc := range []struct {
		name    string
		version int
		absent  bool
		noRow   bool
		want    string
	}{
		{name: "missing marker table", absent: true, want: "v1/unknown"},
		{name: "marker not unique", noRow: true, want: "v1/unknown"},
		{name: "v1", version: 1, want: "version 1"},
		{name: "v3", version: 3, want: "version 3"},
		{name: "v2", version: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pool, err := pgxmock.NewPool()
			require.NoError(t, err)
			t.Cleanup(pool.Close)

			query := pool.ExpectQuery("select version from schema_info where")
			switch {
			case tc.absent:
				query.WillReturnError(&pgconn.PgError{Code: "42P01"})
			case tc.noRow:
				query.WillReturnError(pgx.ErrNoRows)
			default:
				query.WillReturnRows(
					pgxmock.NewRows([]string{"version"}).AddRow(tc.version),
				)
			}

			err = checkSchemaVersion(t.Context(), pool)
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
				require.ErrorContains(t, err, guide)
			}

			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}
