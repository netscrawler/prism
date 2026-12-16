package metrics

import (
	"context"
	"errors"
	"math"
	"testing"

	"support_bot/internal/db/sqlcgen"

	"github.com/pashagolub/pgxmock/v4"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

func TestArtifactStorageGaugeReadsUsageAtEachCollection(t *testing.T) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	gauge := newArtifactUsageGauge(sqlcgen.New(pool))

	for _, used := range []int64{12, 24} {
		pool.ExpectQuery("ArtifactStorageUsedBytes").WillReturnRows(
			pgxmock.NewRows([]string{"used_bytes"}).AddRow(used),
		)
		require.InDelta(t, used, testutil.ToFloat64(gauge), 0)
	}

	pool.ExpectQuery("ArtifactStorageUsedBytes").
		WillReturnError(errors.New("PostgreSQL unavailable"))
	require.True(t, math.IsNaN(testutil.ToFloat64(gauge)))
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestArtifactCleanupCountsCommittedDeletesDuringPartialFailure(
	t *testing.T,
) {
	deleted := testutil.ToFloat64(artifactCleanupDeleted)
	failures := testutil.ToFloat64(artifactCleanupErrors)

	ObserveArtifactCleanup(0, context.Canceled)
	require.InDelta(t, failures, testutil.ToFloat64(artifactCleanupErrors), 0)

	ObserveArtifactCleanup(
		2,
		errors.Join(context.Canceled, errors.New("file removal failed")),
	)
	require.InDelta(t, deleted+2, testutil.ToFloat64(artifactCleanupDeleted), 0)
	require.InDelta(t, failures+1, testutil.ToFloat64(artifactCleanupErrors), 0)
}
