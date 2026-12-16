// Package outcome classifies the result of an external delivery attempt.
package outcome

import (
	"errors"
	"fmt"
)

// Outcome describes whether an external delivery was accepted.
type Outcome uint8

const (
	// Sent means the channel confirmed acceptance.
	Sent Outcome = iota
	// NotSent means the channel did not accept the delivery.
	NotSent
	// Unknown means acceptance could not be determined.
	Unknown
)

// ErrUnknown indicates that a delivery may already have reached its target.
var ErrUnknown = errors.New("delivery outcome unknown")

// MarkUnknown preserves the original error and marks its outcome as unknown.
func MarkUnknown(err error) error {
	if errors.Is(err, ErrUnknown) {
		return err
	}

	return fmt.Errorf("%w: %w", ErrUnknown, err)
}

// Of returns the outcome reported by an adapter. Unknown takes precedence in joined errors.
func Of(err error) Outcome {
	if err == nil {
		return Sent
	}

	if errors.Is(err, ErrUnknown) {
		return Unknown
	}

	return NotSent
}
