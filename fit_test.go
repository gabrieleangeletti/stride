package stride

import (
	"encoding/binary"
	"encoding/json"
	"testing"
	"time"

	"github.com/muktihari/fit/kit/hash/crc16"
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

func TestFITFileToActivityTimeseriesWithEmptyHeaderCRC(t *testing.T) {
	start := time.Date(2026, 12, 11, 20, 19, 53, 0, time.UTC)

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
	require.Equal(t, byte(14), fitData[0])

	fitData[12] = 0
	fitData[13] = 0

	h := crc16.New()
	_, err = h.Write(fitData[:len(fitData)-2])
	require.NoError(t, err)
	binary.LittleEndian.PutUint16(fitData[len(fitData)-2:], h.Sum16())

	parsed, err := FITFileToActivityTimeseries(fitData)
	require.NoError(t, err)
	require.NotEmpty(t, parsed.Data)
}
