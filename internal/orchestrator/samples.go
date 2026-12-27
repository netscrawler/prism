package orchestrator

import (
	"sync"
	"time"

	"prism/internal/runqueue"

	"github.com/google/uuid"
)

const (
	// Резерв на ключ, запись карты и таймер ограничивает и число пустых таблиц.
	sampleOverhead = 512
	sampleBudget   = 64 << 20
	sampleLifetime = 5 * time.Minute
)

type sampleKey struct {
	runID uuid.UUID
	scope runqueue.SourceSample
}

type sampleInfo struct {
	RowCount  int       `json:"row_count"`
	Truncated bool      `json:"truncated"`
	ExpiresAt time.Time `json:"expires_at"`
}

type sourceSamples struct {
	mu     sync.Mutex
	used   int
	tables map[sampleKey][]byte
}

func (s *sourceSamples) store(
	key sampleKey,
	data []byte,
	expires time.Time,
) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	size := cap(data) + sampleOverhead
	if size > sampleBudget-s.used || s.tables[key] != nil {
		return false
	}

	if s.tables == nil {
		s.tables = make(map[sampleKey][]byte)
	}

	s.tables[key] = data

	s.used += size
	time.AfterFunc(time.Until(expires), func() { s.remove(key) })

	return true
}

func (s *sourceSamples) remove(key sampleKey) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if data, ok := s.tables[key]; ok {
		s.used -= cap(data) + sampleOverhead
		delete(s.tables, key)
	}
}
