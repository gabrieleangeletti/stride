package stride_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gabrieleangeletti/stride"
)

func optFloat(value float64) stride.Optional[float64] {
	return stride.Optional[float64]{Value: value, Valid: true}
}

func optUint32(value uint32) stride.Optional[uint32] {
	return stride.Optional[uint32]{Value: value, Valid: true}
}

func optUint8(value uint8) stride.Optional[uint8] {
	return stride.Optional[uint8]{Value: value, Valid: value > 0}
}

func syntheticTimeseries(count int, stepDist float64, dt int, altitude func(distance float64) float64, heartRate func(i int) uint8, cadence func(i int) uint8) *stride.ActivityTimeseries {
	data := make([]stride.ActivityTimeseriesEntry, count)
	for i := 0; i < count; i++ {
		distance := float64(i) * stepDist
		entry := stride.ActivityTimeseriesEntry{
			Offset:   i * dt,
			Distance: optUint32(uint32(math.Round(distance))),
			Altitude: optFloat(altitude(distance)),
		}
		if heartRate != nil {
			entry.HeartRate = optUint8(heartRate(i))
		}
		if cadence != nil {
			entry.Cadence = optUint8(cadence(i))
		}
		data[i] = entry
	}

	return &stride.ActivityTimeseries{
		StartTime: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
		Data:      data,
	}
}

func TestSegmentTrailWorkout_LongClimbSubdivision(t *testing.T) {
	ts := syntheticTimeseries(401, 10, 4, func(distance float64) float64 {
		return 100 + distance*0.10
	}, func(i int) uint8 { return 145 }, func(i int) uint8 { return 84 })

	act := &stride.Activity{
		Sport:     stride.SportTrailRunning,
		StartTime: ts.StartTime,
	}

	result, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{}, stride.TrailWorkoutMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, result.Segments, 7)

	totalDist := 0
	for _, seg := range result.Segments {
		assert.LessOrEqual(t, seg.DistM, 600)
		assert.GreaterOrEqual(t, seg.DistM, 500)
		totalDist += seg.DistM
		assert.NotNil(t, seg.AvgHR)
		assert.NotNil(t, seg.AvgCadence)
		if seg.AvgCadence != nil {
			assert.InDelta(t, 168, *seg.AvgCadence, 1)
		}
	}
	assert.Equal(t, 4000, totalDist)
	assert.Equal(t, 500, result.Segments[len(result.Segments)-1].EndElevM)
}

func TestSegmentTrailWorkout_MorphologyAndConservation(t *testing.T) {
	altitude := func(d float64) float64 {
		switch {
		case d < 1000:
			return 100 + d*0.03
		case d < 2500:
			return 130 + (d-1000)*0.18
		case d < 3200:
			return 400 - (d-2500)*0.08
		case d < 5000:
			return 344 - (d-3200)*0.12
		case d < 6500:
			return 128 + (d-5000)*0.20
		case d < 8000:
			return 428 - (d-6500)*0.15
		case d < 10000:
			return 203 + (d-8000)*0.16
		default:
			return 523 - (d-10000)*0.26
		}
	}

	ts := syntheticTimeseries(1201, 10, 4, func(d float64) float64 {
		jitter := math.Sin(d*0.7) * 1.5
		return altitude(d) + jitter
	}, func(i int) uint8 { return uint8(138 + i%8) }, func(i int) uint8 { return 86 })

	act := &stride.Activity{
		Sport:     stride.SportTrailRunning,
		StartTime: ts.StartTime,
	}

	result, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{}, stride.TrailWorkoutMetadataOptions{
		ActivityID: "2026-12-20_test_loop",
		Date:       "2026-12-20",
		Sport:      "trail_run",
	})
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(result.Segments), 10)
	require.LessOrEqual(t, len(result.Segments), 45)
	require.NoError(t, stride.ValidateTrailWorkout(result))

	sumDist := 0
	sumElapsed := 0
	for _, seg := range result.Segments {
		sumDist += seg.DistM
		sumElapsed += seg.ElapsedTimeS
		if len(result.Segments) > 1 {
			assert.GreaterOrEqual(t, seg.DistM, 100)
		}
		assert.NotNil(t, seg.AvgHR)
		assert.NotNil(t, seg.AvgCadence)
		if seg.AvgCadence != nil {
			assert.Greater(t, *seg.AvgCadence, 140)
		}
	}
	assert.Equal(t, result.Metadata.TotalDistM, sumDist)
	assert.Equal(t, result.Metadata.TotalElapsedTimeS, sumElapsed)
	assert.Equal(t, 12000, result.Metadata.TotalDistM)
}

func TestSegmentTrailWorkout_ElevationSmoothingRemovesJitter(t *testing.T) {
	rawAltitude := func(i int) float64 {
		base := 100 + float64(i)*0.5
		if i%5 == 0 {
			base += 10
		}
		return base
	}

	data := make([]stride.ActivityTimeseriesEntry, 201)
	for i := range data {
		data[i] = stride.ActivityTimeseriesEntry{
			Offset:   i * 4,
			Distance: optUint32(uint32(i * 5)),
			Altitude: optFloat(rawAltitude(i)),
		}
	}
	ts := &stride.ActivityTimeseries{
		StartTime: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
		Data:      data,
	}

	act := &stride.Activity{Sport: stride.SportTrailRunning, StartTime: ts.StartTime}
	result, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{RDLEpsilonM: 25}, stride.TrailWorkoutMetadataOptions{})
	require.NoError(t, err)
	assert.Less(t, result.Metadata.TotalElevGainM, 200)
	assert.Greater(t, result.Metadata.TotalElevGainM, 80)
}

func TestSegmentTrailWorkout_TinySegmentMerge(t *testing.T) {
	data := []stride.ActivityTimeseriesEntry{
		{Offset: 0, Distance: optUint32(0), Altitude: optFloat(0)},
		{Offset: 100, Distance: optUint32(500), Altitude: optFloat(100)},
		{Offset: 110, Distance: optUint32(540), Altitude: optFloat(0)},
		{Offset: 210, Distance: optUint32(1040), Altitude: optFloat(100)},
	}
	ts := &stride.ActivityTimeseries{
		StartTime: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
		Data:      data,
	}
	act := &stride.Activity{Sport: stride.SportTrailRunning, StartTime: ts.StartTime}

	result, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{
		ElevationWindowM:       1,
		RDLEpsilonM:            18,
		MinSegmentDistM:        100,
		MaxSegmentDistM:        600,
		MovingSpeedThresholdMS: 0.5,
	}, stride.TrailWorkoutMetadataOptions{})
	require.NoError(t, err)
	for _, seg := range result.Segments {
		assert.GreaterOrEqual(t, seg.DistM, 100)
	}
	assert.Equal(t, 1040, result.Metadata.TotalDistM)
}

func TestSegmentTrailWorkout_TimeWeightedSensorsAndNulls(t *testing.T) {
	ts := &stride.ActivityTimeseries{
		StartTime: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
		Data: []stride.ActivityTimeseriesEntry{
			{Offset: 0, Distance: optUint32(0), Altitude: optFloat(100), HeartRate: optUint8(100), Cadence: optUint8(90)},
			{Offset: 10, Distance: optUint32(20), Altitude: optFloat(100), HeartRate: optUint8(200), Cadence: optUint8(120)},
			{Offset: 11, Distance: optUint32(22), Altitude: optFloat(100)},
		},
	}
	act := &stride.Activity{Sport: stride.SportHiking, StartTime: ts.StartTime}

	result, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{
		ElevationWindowM: 1,
		RDLEpsilonM:      1000,
		MinSegmentDistM:  1,
		MaxSegmentDistM:  6000,
	}, stride.TrailWorkoutMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, result.Segments, 1)
	require.NotNil(t, result.Segments[0].AvgHR)
	require.NotNil(t, result.Segments[0].AvgCadence)
	assert.Equal(t, 109, *result.Segments[0].AvgHR)
	assert.Equal(t, 93, *result.Segments[0].AvgCadence)

	invalidTS := &stride.ActivityTimeseries{
		StartTime: ts.StartTime,
		Data: []stride.ActivityTimeseriesEntry{
			{Offset: 0, Distance: optUint32(0), Altitude: optFloat(100), HeartRate: optUint8(20), Cadence: optUint8(0)},
			{Offset: 10, Distance: optUint32(20), Altitude: optFloat(100), HeartRate: optUint8(240), Cadence: optUint8(0)},
			{Offset: 20, Distance: optUint32(40), Altitude: optFloat(100)},
		},
	}
	invalidResult, err := stride.SegmentTrailWorkout(act, invalidTS, stride.TrailSegmentationConfig{
		ElevationWindowM: 1,
		RDLEpsilonM:      1000,
		MinSegmentDistM:  1,
		MaxSegmentDistM:  6000,
	}, stride.TrailWorkoutMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, invalidResult.Segments, 1)
	assert.Nil(t, invalidResult.Segments[0].AvgHR)
	assert.Nil(t, invalidResult.Segments[0].AvgCadence)

	rendered, err := invalidResult.Render()
	require.NoError(t, err)
	assert.Contains(t, rendered, ",,\n")
}

func TestSegmentTrailWorkout_PauseAndMovingTime(t *testing.T) {
	ts := &stride.ActivityTimeseries{
		StartTime: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
		Data: []stride.ActivityTimeseriesEntry{
			{Offset: 0, Distance: optUint32(0), Altitude: optFloat(100)},
			{Offset: 10, Distance: optUint32(20), Altitude: optFloat(100)},
			{Offset: 20, Distance: optUint32(20), Altitude: optFloat(100), Paused: true},
			{Offset: 30, Distance: optUint32(20), Altitude: optFloat(100), Paused: true},
			{Offset: 40, Distance: optUint32(40), Altitude: optFloat(100)},
			{Offset: 50, Distance: optUint32(60), Altitude: optFloat(100)},
		},
	}
	act := &stride.Activity{Sport: stride.SportTrailRunning, StartTime: ts.StartTime}

	result, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{
		ElevationWindowM: 1,
		RDLEpsilonM:      1000,
		MinSegmentDistM:  1,
		MaxSegmentDistM:  6000,
	}, stride.TrailWorkoutMetadataOptions{})
	require.NoError(t, err)
	assert.Equal(t, 50, result.Metadata.TotalElapsedTimeS)
	assert.Equal(t, 20, result.Metadata.TotalMovingTimeS)
	assert.Equal(t, 50, result.Segments[0].ElapsedTimeS)
	assert.Equal(t, 20, result.Segments[0].MovingTimeS)
}

func TestSegmentTrailWorkout_GPSDistanceFallback(t *testing.T) {
	data := make([]stride.ActivityTimeseriesEntry, 21)
	for i := range data {
		data[i] = stride.ActivityTimeseriesEntry{
			Offset:    i * 10,
			Latitude:  stride.Optional[float64]{Value: 45.0 + float64(i)*0.0001, Valid: true},
			Longitude: stride.Optional[float64]{Value: 6.0, Valid: true},
			Altitude:  optFloat(100 + float64(i)*5),
		}
	}
	ts := &stride.ActivityTimeseries{
		StartTime: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
		Data:      data,
	}
	act := &stride.Activity{Sport: stride.SportHiking, StartTime: ts.StartTime}

	result, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{}, stride.TrailWorkoutMetadataOptions{})
	require.NoError(t, err)
	assert.Greater(t, result.Metadata.TotalDistM, 150)
	assert.Less(t, result.Metadata.TotalDistM, 300)
	assert.GreaterOrEqual(t, result.Metadata.TotalElevGainM, 95)
}

func TestParseFITFileFromMemory_TrailSport(t *testing.T) {
	start := time.Date(2026, 12, 20, 8, 30, 0, 0, time.UTC)
	activity := &stride.Activity{
		Provider:    stride.ProviderGarmin,
		Sport:       stride.SportTrailRunning,
		StartTime:   start,
		ElapsedTime: 120,
		MovingTime:  120,
		Distance:    1000,
	}
	ts := &stride.ActivityTimeseries{
		StartTime: start,
		Data: []stride.ActivityTimeseriesEntry{
			{Offset: 0, HeartRate: optUint8(130), Cadence: optUint8(84), Distance: optUint32(0), Altitude: optFloat(500), Latitude: optFloat(45.0), Longitude: optFloat(6.0)},
			{Offset: 60, HeartRate: optUint8(140), Cadence: optUint8(85), Distance: optUint32(500), Altitude: optFloat(510), Latitude: optFloat(45.001), Longitude: optFloat(6.001)},
			{Offset: 120, HeartRate: optUint8(150), Cadence: optUint8(86), Distance: optUint32(1000), Altitude: optFloat(520), Latitude: optFloat(45.002), Longitude: optFloat(6.002)},
		},
	}

	data, err := stride.CreateFITFileInMemory(activity, ts, stride.SportTrailRunning)
	require.NoError(t, err)

	parsedActivity, parsedTS, err := stride.ParseFITFileFromMemory(data)
	require.NoError(t, err)
	assert.Equal(t, stride.SportTrailRunning, parsedActivity.Sport)
	require.Len(t, parsedTS.Data, 3)
	assert.Equal(t, 0, parsedTS.Data[0].Offset)
	assert.Equal(t, 120, parsedTS.Data[2].Offset)
	assert.InDelta(t, 520, parsedTS.Data[2].Altitude.Value, 0.2)
	assert.Greater(t, parsedTS.Data[2].Distance.Value, uint32(0))
}

func TestParseGPXFileFromMemory_MultipleSegments(t *testing.T) {
	gpxData := `<?xml version="1.0" encoding="UTF-8"?>
<gpx version="1.1" creator="test" xmlns="http://www.topografix.com/GPX/1/1">
  <trk>
    <name>Trail Running</name>
    <type>trail_running</type>
    <trkseg>
      <trkpt lat="45.0000" lon="6.0000"><ele>500</ele><time>2026-12-20T09:00:00Z</time></trkpt>
      <trkpt lat="45.0001" lon="6.0000"><ele>510</ele><time>2026-12-20T09:00:10Z</time></trkpt>
    </trkseg>
    <trkseg>
      <trkpt lat="45.0002" lon="6.0000"><ele>520</ele><time>2026-12-20T09:00:30Z</time></trkpt>
      <trkpt lat="45.0003" lon="6.0000"><ele>530</ele><time>2026-12-20T09:00:40Z</time></trkpt>
    </trkseg>
  </trk>
</gpx>`

	act, ts, err := stride.ParseGPXFileFromMemory([]byte(gpxData))
	require.NoError(t, err)
	assert.Equal(t, stride.SportTrailRunning, act.Sport)
	require.Len(t, ts.Data, 4)
	assert.Equal(t, 0, ts.Data[0].Offset)
	assert.Equal(t, 30, ts.Data[2].Offset)
}

func TestTrailWorkoutExport_RenderFormat(t *testing.T) {
	hr := 150
	cadence := 170
	export := &stride.TrailWorkoutExport{
		Metadata: stride.TrailWorkoutMetadata{
			ActivityID:        "2026-12-20_test",
			Date:              "2026-12-20",
			Sport:             "trail_run",
			TotalDistM:        580,
			TotalElevGainM:    14,
			TotalElevLossM:    2,
			TotalMovingTimeS:  195,
			TotalElapsedTimeS: 195,
		},
		Segments: []stride.TrailWorkoutSegment{
			{
				SegmentID:    1,
				DistM:        580,
				EndElevM:     842,
				ElevGainM:    14,
				ElevLossM:    2,
				AvgGradePct:  2.1,
				MovingTimeS:  195,
				ElapsedTimeS: 195,
				AvgHR:        &hr,
				AvgCadence:   &cadence,
			},
		},
	}

	rendered, err := export.Render()
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(rendered), "\n")
	require.Len(t, lines, 3)
	assert.True(t, strings.HasPrefix(lines[0], "# ACTIVITY: {"))
	assert.Equal(t, "segment_id,dist_m,end_elev_m,elev_gain_m,elev_loss_m,avg_grade_pct,moving_time_s,elapsed_time_s,avg_hr,avg_cadence", lines[1])
	assert.Equal(t, "1,580,842,14,2,2.1,195,195,150,170", lines[2])
}

func TestSegmentTrailWorkout_ElevationHysteresis(t *testing.T) {
	data := make([]stride.ActivityTimeseriesEntry, 21)
	for i := range data {
		altitude := 800.0
		if i%2 == 1 {
			altitude += 2.5
		}
		data[i] = stride.ActivityTimeseriesEntry{
			Offset:   i * 4,
			Distance: optUint32(uint32(i * 10)),
			Altitude: optFloat(altitude),
		}
	}
	ts := &stride.ActivityTimeseries{
		StartTime: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
		Data:      data,
	}
	act := &stride.Activity{Sport: stride.SportTrailRunning, StartTime: ts.StartTime}

	raw, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{
		ElevationWindowM:     1,
		ElevationHysteresisM: 0.001,
		RDLEpsilonM:          1000,
		MinSegmentDistM:      1,
		MaxSegmentDistM:      6000,
	}, stride.TrailWorkoutMetadataOptions{})
	require.NoError(t, err)
	assert.Greater(t, raw.Metadata.TotalElevGainM, 20)
	assert.Greater(t, raw.Metadata.TotalElevLossM, 20)

	filtered, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{
		ElevationWindowM:     1,
		ElevationHysteresisM: 3,
		RDLEpsilonM:          1000,
		MinSegmentDistM:      1,
		MaxSegmentDistM:      6000,
	}, stride.TrailWorkoutMetadataOptions{})
	require.NoError(t, err)
	assert.Equal(t, 0, filtered.Metadata.TotalElevGainM)
	assert.Equal(t, 0, filtered.Metadata.TotalElevLossM)
}

func TestSegmentTrailWorkout_AuthoritativeElevationTarget(t *testing.T) {
	ts := syntheticTimeseries(101, 10, 4, func(distance float64) float64 {
		return 100 + distance*0.10
	}, nil, nil)
	act := &stride.Activity{Sport: stride.SportTrailRunning, StartTime: ts.StartTime}

	targetGain := 80
	targetLoss := 0
	result, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{
		ElevationWindowM:     1,
		ElevationHysteresisM: 3,
		RDLEpsilonM:          1000,
		MinSegmentDistM:      1,
		MaxSegmentDistM:      6000,
	}, stride.TrailWorkoutMetadataOptions{
		TotalElevGainM: &targetGain,
		TotalElevLossM: &targetLoss,
	})
	require.NoError(t, err)
	assert.Equal(t, 80, result.Metadata.TotalElevGainM)
	assert.Equal(t, 0, result.Metadata.TotalElevLossM)

	sumGain := 0
	for _, seg := range result.Segments {
		sumGain += seg.ElevGainM
	}
	assert.Equal(t, targetGain, sumGain)
}

func TestSegmentTrailWorkout_AuthoritativeTargetFlatProfile(t *testing.T) {
	ts := &stride.ActivityTimeseries{
		StartTime: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
		Data: []stride.ActivityTimeseriesEntry{
			{Offset: 0, Distance: optUint32(0), Altitude: optFloat(1000)},
			{Offset: 40, Distance: optUint32(200), Altitude: optFloat(1000)},
			{Offset: 80, Distance: optUint32(400), Altitude: optFloat(1000)},
		},
	}
	act := &stride.Activity{Sport: stride.SportTrailRunning, StartTime: ts.StartTime}
	targetGain := 50
	targetLoss := 25

	result, err := stride.SegmentTrailWorkout(act, ts, stride.TrailSegmentationConfig{
		ElevationWindowM:     1,
		ElevationHysteresisM: 3,
		RDLEpsilonM:          1000,
		MinSegmentDistM:      1,
		MaxSegmentDistM:      6000,
	}, stride.TrailWorkoutMetadataOptions{
		TotalElevGainM: &targetGain,
		TotalElevLossM: &targetLoss,
	})
	require.NoError(t, err)
	assert.Equal(t, 50, result.Metadata.TotalElevGainM)
	assert.Equal(t, 25, result.Metadata.TotalElevLossM)
	require.Len(t, result.Segments, 1)
	assert.Equal(t, 50, result.Segments[0].ElevGainM)
	assert.Equal(t, 25, result.Segments[0].ElevLossM)
	assert.Equal(t, 6.3, result.Segments[0].AvgGradePct)
}
