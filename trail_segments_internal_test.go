package stride

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestApplyElevationTarget_PreservesMonotonicClimb(t *testing.T) {
	values := []float64{100, 40}
	netDeltas := []float64{100, 0}
	distances := []float64{500, 1000}

	scaled := applyElevationTarget(values, netDeltas, distances, 120, true)

	assert.InDelta(t, 100, scaled[0], 0.001)
	assert.InDelta(t, 20, scaled[1], 0.001)
	assert.InDelta(t, 120, scaled[0]+scaled[1], 0.001)
}

func TestApplyElevationTarget_ScalesRemainderAfterExcessRemoved(t *testing.T) {
	values := []float64{100, 40}
	netDeltas := []float64{100, 0}
	distances := []float64{500, 1000}

	scaled := applyElevationTarget(values, netDeltas, distances, 70, true)

	assert.InDelta(t, 70, scaled[0], 0.001)
	assert.InDelta(t, 0, scaled[1], 0.001)
	assert.InDelta(t, 70, scaled[0]+scaled[1], 0.001)
}

func TestApplyElevationTarget_DistanceFallback(t *testing.T) {
	values := []float64{0, 0}
	netDeltas := []float64{0, 0}
	distances := []float64{300, 100}

	scaled := applyElevationTarget(values, netDeltas, distances, 40, true)

	assert.InDelta(t, 30, scaled[0], 0.001)
	assert.InDelta(t, 10, scaled[1], 0.001)
}
