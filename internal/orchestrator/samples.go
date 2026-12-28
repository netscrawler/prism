package orchestrator

import (
	"sync"
	"time"

	"prism/internal/runqueue"
)

const (
	// Резерв на ключ, запись карты и таймер ограничивает и число пустых таблиц.
	sampleOverhead = 512
	sampleBudget   = 64 << 20
	sampleLifetime = 5 * time.Minute
)

type sampleInfo struct {
	RowCount  int       `json:"row_count"`
	Truncated bool      `json:"truncated"`
	ExpiresAt time.Time `json:"expires_at"`
}

type storedSample struct {
	data    []byte
	expires time.Time
}

type sourceSamples struct {
	mu     sync.Mutex
	used   int
	tables map[runqueue.SampleInput]storedSample
}

func (s *sourceSamples) store(
	key runqueue.SampleInput,
	data []byte,
	expires time.Time,
) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	size := cap(data) + sampleOverhead
	if size > sampleBudget-s.used || s.tables[key].data != nil {
		return false
	}

	if s.tables == nil {
		s.tables = make(map[runqueue.SampleInput]storedSample)
	}

	s.tables[key] = storedSample{data, expires}

	s.used += size
	time.AfterFunc(time.Until(expires), func() { s.remove(key) })

	return true
}

func (s *sourceSamples) lookup(key runqueue.SampleInput, now time.Time) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	sample := s.tables[key]
	if !now.Before(sample.expires) {
		return nil
	}

	return sample.data
}

func (s *sourceSamples) remove(key runqueue.SampleInput) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sample, ok := s.tables[key]; ok {
		s.used -= cap(sample.data) + sampleOverhead
		delete(s.tables, key)
	}
}
