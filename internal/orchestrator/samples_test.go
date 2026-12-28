package orchestrator

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"prism/internal/pipeline"
	"prism/internal/runqueue"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSourceSamples(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var cache sourceSamples

		expires := time.Now().Add(sampleLifetime)

		first := runqueue.SampleInput{
			RunID: uuid.New(),
			Scope: runqueue.SourceSample{
				AccountID: uuid.New(),
				SessionID: uuid.New(),
				DraftID:   uuid.New(),
			},
		}
		second := runqueue.SampleInput{RunID: uuid.New(), Scope: first.Scope}

		second.Scope.Fingerprint[0] = 1

		table := pipeline.TablePreview{RowCount: 501, Rows: make([][]any, 500)}

		for i := range table.Rows {
			table.Rows[i] = []any{
				nil,
				int64(9007199254740993),
				strings.Repeat("я", 512),
			}
		}

		data, err := json.Marshal(table)
		require.NoError(t, err)
		require.True(t, cache.store(first, data, expires))
		require.True(t, cache.store(second, bytes.Clone(data), expires))
		require.Contains(
			t,
			string(cache.tables[first].data),
			"[null,9007199254740993,",
		)
		require.Len(t, cache.tables, 2)

		for _, change := range []func(*runqueue.SourceSample){
			func(s *runqueue.SourceSample) { s.AccountID = uuid.New() },
			func(s *runqueue.SourceSample) { s.SessionID = uuid.New() },
			func(s *runqueue.SourceSample) { s.DraftID = uuid.New() },
			func(s *runqueue.SourceSample) { s.Fingerprint[0]++ },
		} {
			other := first
			change(&other.Scope)
			require.NotContains(t, cache.tables, other)
		}

		require.False(
			t,
			cache.store(
				runqueue.SampleInput{RunID: uuid.New(), Scope: first.Scope},
				make([]byte, sampleBudget-cache.used+1), expires,
			),
		)
		require.Len(t, cache.tables, 2)
		cache.remove(second)
		require.Contains(t, cache.tables, first)
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		require.Empty(t, cache.tables)
		require.Zero(t, cache.used)
	})
}

// @D08 № 051/2. Срок проверяется и до срабатывания таймера очистки.
func TestD08SampleLookup(t *testing.T) {
	t.Parallel()

	var cache sourceSamples

	key := runqueue.SampleInput{RunID: uuid.New()}
	data := []byte("sample")
	expires := time.Now().Add(time.Minute)
	require.True(t, cache.store(key, data, expires))

	defer cache.remove(key)

	require.Equal(t, data, cache.lookup(key, time.Now()))

	foreign := key

	foreign.Scope.SessionID = uuid.New()
	require.Nil(t, cache.lookup(foreign, time.Now()))
	require.Nil(t, cache.lookup(key, expires))
}
