package component_test

import (
	"strconv"
	"strings"
	"testing"

	"prism/internal/component"

	"github.com/stretchr/testify/require"
)

// № 037 @D11.17.7.
func TestBucketIntervals(t *testing.T) {
	t.Parallel()

	opts := component.BucketOptions{}
	bounds, labels, _, err := opts.Intervals()
	require.NoError(t, err)
	require.Nil(t, labels)
	require.Equal(
		t,
		[]float64{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100},
		bounds,
	)

	opts.High = new(1.0)
	bounds, _, _, err = opts.Intervals()
	require.NoError(t, err)
	require.InDelta(t, 0.3, bounds[3], 0)

	opts = component.BucketOptions{Bounds: new(" 18, 65 ")}
	bounds, labels, _, err = opts.Intervals()
	require.NoError(t, err)
	require.Equal(t, []float64{18, 65}, bounds)
	require.Equal(t, []string{"<18", "18–65", "≥65"}, labels)

	parts := make([]string, 101)
	for i := range parts {
		parts[i] = strconv.Itoa(i)
	}

	opts.Bounds = new(strings.Join(parts[:100], ","))
	_, labels, _, err = opts.Intervals()
	require.NoError(t, err)
	require.Len(t, labels, 101)

	opts.Bounds = new(strings.Join(parts, ","))

	_, _, field, err := opts.Intervals()
	require.Error(t, err)
	require.Equal(t, "bounds", field)
}
