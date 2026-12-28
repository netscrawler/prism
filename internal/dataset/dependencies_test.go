package dataset

import (
	"testing"

	"github.com/google/uuid"
)

func TestHasDependencyCycle(t *testing.T) {
	a, b, c, d := uuid.UUID{1}, uuid.UUID{2}, uuid.UUID{3}, uuid.UUID{4}
	for _, tc := range []struct {
		name string
		deps map[uuid.UUID][]uuid.UUID
		want bool
	}{
		{"empty", nil, false},
		{"independent", map[uuid.UUID][]uuid.UUID{a: nil, b: nil}, false},
		{"shared source", map[uuid.UUID][]uuid.UUID{a: {b, c}, b: {d}, c: {d}}, false},
		{"self reference", map[uuid.UUID][]uuid.UUID{a: {a}}, true},
		{"indirect cycle", map[uuid.UUID][]uuid.UUID{a: {b}, b: {c}, c: {a}}, true},
		{"disconnected cycle", map[uuid.UUID][]uuid.UUID{a: nil, b: {c}, c: {b}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := HasDependencyCycle(tc.deps); got != tc.want {
				t.Fatalf("HasDependencyCycle() = %v, want %v", got, tc.want)
			}
		})
	}
}
