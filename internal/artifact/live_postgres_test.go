package artifact

import (
	"crypto/sha256"
	"path/filepath"
	"testing"
	"time"

	"support_bot/internal/pipeline"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresCleanupLiveKeepsOtherArtifactsAndActiveViews(t *testing.T) {
	t.Parallel()

	store, pool := newTestStore(t, 100)
	ctx := t.Context()
	now := time.Now()
	expired, fresh := now.Add(-time.Hour), now.Add(time.Hour)

	type fixture struct {
		id       uuid.UUID
		filePath string
		view     bool
		remove   bool
	}

	cases := []struct {
		kind, state string
		expires     time.Time
		html        bool
		remove      bool
	}{
		{
			kind:    "view",
			state:   "succeeded",
			expires: expired,
			html:    true,
			remove:  true,
		},
		{kind: "view", state: "skipped", expires: expired, remove: true},
		{kind: "view", state: "cancelled", expires: expired, remove: true},
		{kind: "view", state: "running", expires: expired, html: true},
		{kind: "view", state: "succeeded", expires: fresh, html: true},
		{kind: "web", state: "succeeded", expires: expired, html: true},
	}
	fixtures := make([]fixture, 0, len(cases))

	for _, tt := range cases {
		runID := uuid.New()
		view := tt.kind == "view"
		entry := fixture{id: runID, view: view, remove: tt.remove}
		report := uuid.New()

		_, err := pool.Exec(
			ctx,
			"insert into runs(id,kind,state,report_id) values ($1,$2,$3,$4)",
			runID,
			tt.kind,
			tt.state,
			report,
		)
		require.NoError(t, err)

		var artifactID *uuid.UUID

		if tt.html {
			file := testFile("dashboard.html")

			file.ID = uuid.New()
			artifactID = &file.ID
			entry.filePath = filepath.Join(
				store.path,
				artifactDir,
				runID.String(),
				file.ID.String(),
			)

			require.NoError(
				t,
				store.Publish(
					ctx,
					runID,
					[]pipeline.Artifact{file},
					tt.expires,
				),
			)
		}

		if view {
			key := sha256.Sum256(runID[:])
			state := "succeeded"

			switch tt.state {
			case "cancelled":
				state = "failed"
			case "running":
				state = "running"
			}

			_, err = pool.Exec(ctx, `
				insert into live_results(id,live_key,run_id,report_id,revision,node_id,state,artifact_id,expires_at)
				values ($1,$2,$3,$4,1,'dashboard',$5,$6,$7)
			`, uuid.New(), key[:], runID, report, state, artifactID, tt.expires)
			require.NoError(t, err)
		}

		fixtures = append(fixtures, entry)
	}

	size := int64(len(testFile("dashboard.html").Bytes))
	require.Equal(t, 4*size, usedStorage(t, pool))

	removed, err := store.CleanupLive(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, removed)
	require.Equal(t, 3*size, usedStorage(t, pool))

	for _, entry := range fixtures {
		var exists bool

		require.NoError(
			t,
			pool.QueryRow(ctx, "select exists(select 1 from live_results where run_id=$1)", entry.id).
				Scan(&exists),
		)
		require.Equal(t, entry.view && !entry.remove, exists)

		if entry.filePath == "" {
			continue
		}

		if entry.remove {
			require.NoFileExists(t, entry.filePath)
		} else {
			require.FileExists(t, entry.filePath)
		}
	}

	removed, err = store.CleanupLive(ctx)
	require.NoError(t, err)
	require.Zero(t, removed)
	require.Equal(t, 3*size, usedStorage(t, pool))
}
