package stride

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFITFileToActivityTimeseriesWithoutAltitude(t *testing.T) {
	start := time.Date(2026, 6, 28, 19, 10, 44, 0, time.UTC)

	data := &Activity{
		Provider:    ProviderGarmin,
		Sport:       SportCycling,
		StartTime:   start,
		ElapsedTime: 60,
		MovingTime:  60,
		Distance:    1000,
	}

	ts := &ActivityTimeseries{
		StartTime: start,
		Data: []ActivityTimeseriesEntry{
			{Offset: 0, HeartRate: Optional[uint8]{Value: 120, Valid: true}},
			{Offset: 30, HeartRate: Optional[uint8]{Value: 130, Valid: true}, Distance: Optional[uint32]{Value: 500, Valid: true}},
			{Offset: 60, HeartRate: Optional[uint8]{Value: 140, Valid: true}, Distance: Optional[uint32]{Value: 1000, Valid: true}},
		},
	}

	fitData, err := CreateFITFileInMemory(data, ts, SportCycling)
	require.NoError(t, err)

	parsed, err := FITFileToActivityTimeseries(fitData)
	require.NoError(t, err)
	require.NotEmpty(t, parsed.Data)

	for _, entry := range parsed.Data {
		assert.False(t, entry.Altitude.Valid)
		assert.Zero(t, entry.Altitude.Value)
	}

	_, err = json.Marshal(parsed)
	require.NoError(t, err)
}
