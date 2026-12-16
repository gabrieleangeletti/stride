package stride

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

var (
	ErrNoAltitudeData     = errors.New("activity has no altitude data")
	ErrNoDistanceData     = errors.New("activity has no distance or GPS data")
	ErrInsufficientData   = errors.New("insufficient timeseries data")
	ErrInvalidSegmentData = errors.New("invalid segment data")
)

type TrailSegmentationConfig struct {
	ElevationWindowM           float64
	ElevationHysteresisM       float64
	RDLEpsilonM                float64
	MaxSegmentDistM            float64
	LongWorkoutMaxSegmentDistM float64
	LongWorkoutThresholdM      float64
	MinSegmentDistM            float64
	MovingSpeedThresholdMS     float64
}

func (c TrailSegmentationConfig) ApplyDefaults() TrailSegmentationConfig {
	config := c

	if config.ElevationWindowM == 0 {
		config.ElevationWindowM = 20
	}
	if config.ElevationHysteresisM == 0 {
		config.ElevationHysteresisM = 3
	}
	if config.RDLEpsilonM == 0 {
		config.RDLEpsilonM = 18
	}
	if config.MaxSegmentDistM == 0 {
		config.MaxSegmentDistM = 600
	}
	if config.LongWorkoutMaxSegmentDistM == 0 {
		config.LongWorkoutMaxSegmentDistM = 750
	}
	if config.LongWorkoutThresholdM == 0 {
		config.LongWorkoutThresholdM = 35000
	}
	if config.MinSegmentDistM == 0 {
		config.MinSegmentDistM = 100
	}
	if config.MovingSpeedThresholdMS == 0 {
		config.MovingSpeedThresholdMS = 0.5
	}

	return config
}

type TrailWorkoutMetadataOptions struct {
	ActivityID         string
	Date               string
	Sport              string
	SurfaceConditions  *string
	PolesUsed          *bool
	RPE1To10           *int
	RightPeroneal0To10 *int
	TotalElevGainM     *int
	TotalElevLossM     *int
}

type TrailWorkoutMetadata struct {
	ActivityID         string  `json:"activity_id"`
	Date               string  `json:"date"`
	Sport              string  `json:"sport"`
	TotalDistM         int     `json:"total_dist_m"`
	TotalElevGainM     int     `json:"total_elev_gain_m"`
	TotalElevLossM     int     `json:"total_elev_loss_m"`
	TotalMovingTimeS   int     `json:"total_moving_time_s"`
	TotalElapsedTimeS  int     `json:"total_elapsed_time_s"`
	SurfaceConditions  *string `json:"surface_conditions,omitempty"`
	PolesUsed          *bool   `json:"poles_used,omitempty"`
	RPE1To10           *int    `json:"rpe_1_to_10,omitempty"`
	RightPeroneal0To10 *int    `json:"right_peroneal_0_to_10,omitempty"`
}

// EndElevM is the smoothed source altitude at the segment end.
// When authoritative elevation totals are applied, elev_gain_m, elev_loss_m and avg_grade_pct are corrected independently, so end_elev_m differences may not equal elev_gain_m - elev_loss_m.
type TrailWorkoutSegment struct {
	SegmentID    int     `json:"segment_id"`
	DistM        int     `json:"dist_m"`
	EndElevM     int     `json:"end_elev_m"`
	ElevGainM    int     `json:"elev_gain_m"`
	ElevLossM    int     `json:"elev_loss_m"`
	AvgGradePct  float64 `json:"avg_grade_pct"`
	MovingTimeS  int     `json:"moving_time_s"`
	ElapsedTimeS int     `json:"elapsed_time_s"`
	AvgHR        *int    `json:"avg_hr"`
	AvgCadence   *int    `json:"avg_cadence"`
}

type TrailWorkoutExport struct {
	Metadata TrailWorkoutMetadata  `json:"metadata"`
	Segments []TrailWorkoutSegment `json:"segments"`
}

type trailPoint struct {
	offset       int
	dist         float64
	altitude     float64
	smoothed     float64
	heartRate    int
	hasHeartRate bool
	cadence      float64
	hasCadence   bool
	paused       bool
	moving       bool
}

type trailSpan struct {
	start int
	end   int
}

func SegmentTrailWorkout(act *Activity, ts *ActivityTimeseries, config TrailSegmentationConfig, options TrailWorkoutMetadataOptions) (*TrailWorkoutExport, error) {
	if act == nil {
		act = &Activity{}
	}
	if ts == nil || len(ts.Data) < 2 {
		return nil, ErrInsufficientData
	}

	config = config.ApplyDefaults()

	points, err := buildTrailPoints(ts, act.Sport, config.MovingSpeedThresholdMS)
	if err != nil {
		return nil, err
	}

	smoothed := smoothAltitudes(points, config.ElevationWindowM)
	for i := range points {
		points[i].smoothed = smoothed[i]
	}

	totalDist := points[len(points)-1].dist - points[0].dist
	if totalDist <= 0 {
		return nil, ErrNoDistanceData
	}

	maxSegmentDist := config.MaxSegmentDistM
	if totalDist > config.LongWorkoutThresholdM {
		maxSegmentDist = config.LongWorkoutMaxSegmentDistM
	}

	indices := rdpIndices(points, config.RDLEpsilonM)
	spans := spansFromIndices(indices)

	subdivided := make([]trailSpan, 0, len(spans))
	for _, s := range spans {
		subdivided = append(subdivided, subdivideSpan(s.start, s.end, points, maxSegmentDist)...)
	}

	spans = mergeTinySegments(subdivided, points, config.MinSegmentDistM, maxSegmentDist)

	segments := buildTrailWorkoutSegments(spans, points, config.ElevationHysteresisM, options.TotalElevGainM, options.TotalElevLossM)
	metadata := buildTrailWorkoutMetadata(act, options, segments)

	result := &TrailWorkoutExport{
		Metadata: metadata,
		Segments: segments,
	}

	if err := ValidateTrailWorkout(result); err != nil {
		return nil, err
	}

	return result, nil
}

func buildTrailPoints(ts *ActivityTimeseries, sport Sport, movingSpeedThreshold float64) ([]trailPoint, error) {
	entries := append([]ActivityTimeseriesEntry(nil), ts.Data...)
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Offset < entries[j].Offset
	})

	unique := make([]ActivityTimeseriesEntry, 0, len(entries))
	for _, entry := range entries {
		if len(unique) > 0 && entry.Offset == unique[len(unique)-1].Offset {
			continue
		}
		unique = append(unique, entry)
	}
	if len(unique) < 2 {
		return nil, ErrInsufficientData
	}

	distances, err := resolveDistances(unique)
	if err != nil {
		return nil, err
	}

	altitudes, err := resolveAltitudes(unique, distances)
	if err != nil {
		return nil, err
	}

	points := make([]trailPoint, len(unique))
	for i, entry := range unique {
		p := trailPoint{
			offset:   entry.Offset,
			dist:     distances[i],
			altitude: altitudes[i],
			paused:   entry.Paused,
		}

		if entry.HeartRate.Valid {
			hr := int(entry.HeartRate.Value)
			if hr > 30 && hr < 230 {
				p.heartRate = hr
				p.hasHeartRate = true
			}
		}

		if entry.Cadence.Valid && entry.Cadence.Value > 0 {
			p.cadence = float64(entry.Cadence.Value)
			p.hasCadence = true
		}

		points[i] = p
	}

	for i := 0; i < len(points)-1; i++ {
		dt := points[i+1].offset - points[i].offset
		if dt <= 0 {
			continue
		}
		speed := (points[i+1].dist - points[i].dist) / float64(dt)
		points[i].moving = !points[i].paused && speed >= movingSpeedThreshold
	}

	normalizeRunningCadence(points, sport)

	return points, nil
}

func resolveDistances(entries []ActivityTimeseriesEntry) ([]float64, error) {
	validCount := 0
	for _, entry := range entries {
		if entry.Distance.Valid {
			validCount++
		}
	}

	if validCount > 0 {
		base := 0.0
		if entries[0].Distance.Valid {
			base = float64(entries[0].Distance.Value)
		}

		dist := make([]float64, len(entries))
		prev := 0.0
		for i, entry := range entries {
			var d float64
			if entry.Distance.Valid {
				d = float64(entry.Distance.Value) - base
				if d < prev {
					d = prev
				}
			} else if i > 0 && entries[i-1].HasGPS() && entry.HasGPS() {
				d = prev + haversine(entries[i-1].Latitude.Value, entries[i-1].Longitude.Value, entry.Latitude.Value, entry.Longitude.Value)
			} else {
				d = prev
			}
			dist[i] = d
			prev = d
		}

		if dist[len(dist)-1] > 0 {
			return dist, nil
		}
	}

	dist := make([]float64, len(entries))
	hasGPS := false
	for i := 1; i < len(entries); i++ {
		delta := 0.0
		if entries[i-1].HasGPS() && entries[i].HasGPS() {
			hasGPS = true
			delta = haversine(entries[i-1].Latitude.Value, entries[i-1].Longitude.Value, entries[i].Latitude.Value, entries[i].Longitude.Value)
		}
		dist[i] = dist[i-1] + delta
	}
	if !hasGPS || dist[len(dist)-1] <= 0 {
		return nil, ErrNoDistanceData
	}

	return dist, nil
}

func resolveAltitudes(entries []ActivityTimeseriesEntry, distances []float64) ([]float64, error) {
	valid := make([]bool, len(entries))
	altitudes := make([]float64, len(entries))

	for i, entry := range entries {
		if entry.Altitude.Valid && !math.IsNaN(entry.Altitude.Value) && !math.IsInf(entry.Altitude.Value, 0) {
			valid[i] = true
			altitudes[i] = entry.Altitude.Value
		}
	}

	validIndices := make([]int, 0, len(entries))
	for i, ok := range valid {
		if ok {
			validIndices = append(validIndices, i)
		}
	}
	if len(validIndices) == 0 {
		return nil, ErrNoAltitudeData
	}

	prevValid := make([]int, len(entries))
	last := -1
	for i := range entries {
		if valid[i] {
			last = i
		}
		prevValid[i] = last
	}

	nextValid := make([]int, len(entries))
	next := -1
	for i := len(entries) - 1; i >= 0; i-- {
		if valid[i] {
			next = i
		}
		nextValid[i] = next
	}

	for i := range entries {
		if valid[i] {
			continue
		}
		p := prevValid[i]
		q := nextValid[i]
		if p == -1 {
			altitudes[i] = altitudes[q]
			continue
		}
		if q == -1 {
			altitudes[i] = altitudes[p]
			continue
		}
		if distances[q] > distances[p] {
			frac := (distances[i] - distances[p]) / (distances[q] - distances[p])
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			altitudes[i] = altitudes[p] + frac*(altitudes[q]-altitudes[p])
			continue
		}
		altitudes[i] = altitudes[p]
	}

	return altitudes, nil
}

func smoothAltitudes(points []trailPoint, windowM float64) []float64 {
	smoothed := make([]float64, len(points))
	half := windowM / 2

	for i := range points {
		values := make([]float64, 0, 8)
		for j := range points {
			if math.Abs(points[j].dist-points[i].dist) <= half {
				values = append(values, points[j].altitude)
			}
		}
		if len(values) == 0 {
			smoothed[i] = points[i].altitude
			continue
		}
		sort.Float64s(values)
		mid := len(values) / 2
		if len(values)%2 == 0 {
			smoothed[i] = (values[mid-1] + values[mid]) / 2
		} else {
			smoothed[i] = values[mid]
		}
	}

	return smoothed
}

func normalizeRunningCadence(points []trailPoint, sport Sport) {
	if sport != SportRunning && sport != SportTrailRunning {
		return
	}

	sum := 0.0
	count := 0
	for i := 0; i < len(points)-1; i++ {
		if !points[i].moving || !points[i].hasCadence {
			continue
		}
		dt := points[i+1].offset - points[i].offset
		if dt <= 0 {
			continue
		}
		speed := (points[i+1].dist - points[i].dist) / float64(dt)
		if speed <= 2.2 {
			continue
		}
		sum += points[i].cadence
		count++
	}
	if count == 0 {
		return
	}
	if sum/float64(count) >= 110 {
		return
	}

	for i := range points {
		if points[i].hasCadence {
			points[i].cadence *= 2
		}
	}
}

func rdpIndices(points []trailPoint, epsilon float64) []int {
	n := len(points)
	if n <= 2 {
		return []int{0, n - 1}
	}

	keep := make([]bool, n)
	keep[0] = true
	keep[n-1] = true

	type span struct {
		start int
		end   int
	}
	stack := []span{{start: 0, end: n - 1}}

	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if current.end-current.start <= 1 {
			continue
		}

		maxDist := -1.0
		maxIndex := -1
		for i := current.start + 1; i < current.end; i++ {
			d := perpendicularDistance(points[i], points[current.start], points[current.end])
			if d > maxDist {
				maxDist = d
				maxIndex = i
			}
		}

		if maxIndex != -1 && maxDist > epsilon {
			keep[maxIndex] = true
			stack = append(stack, span{start: current.start, end: maxIndex})
			stack = append(stack, span{start: maxIndex, end: current.end})
		}
	}

	indices := make([]int, 0)
	for i, k := range keep {
		if k {
			indices = append(indices, i)
		}
	}

	return indices
}

func perpendicularDistance(p, a, b trailPoint) float64 {
	dx := b.dist - a.dist
	dy := b.smoothed - a.smoothed
	denominator := math.Hypot(dx, dy)
	if denominator == 0 {
		return math.Hypot(p.dist-a.dist, p.smoothed-a.smoothed)
	}
	numerator := math.Abs(dy*(p.dist-a.dist) - dx*(p.smoothed-a.smoothed))
	return numerator / denominator
}

func spansFromIndices(indices []int) []trailSpan {
	if len(indices) < 2 {
		return nil
	}
	spans := make([]trailSpan, 0, len(indices)-1)
	for i := 0; i < len(indices)-1; i++ {
		if indices[i] < indices[i+1] {
			spans = append(spans, trailSpan{start: indices[i], end: indices[i+1]})
		}
	}
	return spans
}

func subdivideSpan(start, end int, points []trailPoint, maxDist float64) []trailSpan {
	if end <= start {
		return nil
	}
	segmentDist := points[end].dist - points[start].dist
	if maxDist <= 0 || segmentDist <= maxDist {
		return []trailSpan{{start: start, end: end}}
	}

	k := int(math.Ceil(segmentDist / maxDist))
	if k < 2 {
		k = 2
	}

	spans := make([]trailSpan, 0, k)
	prev := start
	for j := 1; j < k; j++ {
		target := points[start].dist + segmentDist*float64(j)/float64(k)
		idx := nearestTrackpointIndex(points, prev+1, end-1, target)
		if idx == -1 {
			break
		}
		spans = append(spans, trailSpan{start: prev, end: idx})
		prev = idx
	}
	spans = append(spans, trailSpan{start: prev, end: end})

	return spans
}

func nearestTrackpointIndex(points []trailPoint, low, high int, target float64) int {
	if low > high {
		return -1
	}
	offset := sort.Search(high-low+1, func(i int) bool {
		return points[low+i].dist >= target
	})
	idx := low + offset
	if idx > high {
		idx = high
	}
	if idx > low {
		prev := idx - 1
		if math.Abs(points[prev].dist-target) <= math.Abs(points[idx].dist-target) {
			return prev
		}
	}
	return idx
}

func mergeTinySegments(spans []trailSpan, points []trailPoint, minDist, maxDist float64) []trailSpan {
	if len(spans) <= 1 {
		return spans
	}

	maxIterations := len(points)*10 + 100
	for iteration := 0; iteration < maxIterations; iteration++ {
		tinyIndex := -1
		for i, s := range spans {
			if points[s.end].dist-points[s.start].dist < minDist {
				tinyIndex = i
				break
			}
		}
		if tinyIndex == -1 || len(spans) <= 1 {
			return spans
		}

		next := make([]trailSpan, 0, len(spans)-1)
		mergedIndex := 0

		switch {
		case tinyIndex == 0:
			next = append(next, trailSpan{start: spans[0].start, end: spans[1].end})
			next = append(next, spans[2:]...)
			mergedIndex = 0
		case tinyIndex == len(spans)-1:
			next = append(next, spans[:tinyIndex-1]...)
			next = append(next, trailSpan{start: spans[tinyIndex-1].start, end: spans[tinyIndex].end})
			mergedIndex = len(next) - 1
		default:
			leftDist := points[spans[tinyIndex].start].dist - points[spans[tinyIndex-1].start].dist
			rightDist := points[spans[tinyIndex+1].end].dist - points[spans[tinyIndex].end].dist

			if leftDist <= rightDist {
				next = append(next, spans[:tinyIndex-1]...)
				next = append(next, trailSpan{start: spans[tinyIndex-1].start, end: spans[tinyIndex].end})
				next = append(next, spans[tinyIndex+1:]...)
				mergedIndex = tinyIndex - 1
			} else {
				next = append(next, spans[:tinyIndex]...)
				next = append(next, trailSpan{start: spans[tinyIndex].start, end: spans[tinyIndex+1].end})
				next = append(next, spans[tinyIndex+2:]...)
				mergedIndex = tinyIndex
			}
		}

		merged := next[mergedIndex]
		if maxDist > 0 && points[merged.end].dist-points[merged.start].dist > maxDist {
			replacements := subdivideSpan(merged.start, merged.end, points, maxDist)
			expanded := make([]trailSpan, 0, len(next)+len(replacements)-1)
			expanded = append(expanded, next[:mergedIndex]...)
			expanded = append(expanded, replacements...)
			expanded = append(expanded, next[mergedIndex+1:]...)
			next = expanded
		}

		spans = next
	}

	return spans
}

func buildTrailWorkoutSegments(spans []trailSpan, points []trailPoint, hysteresis float64, totalGainTarget, totalLossTarget *int) []TrailWorkoutSegment {
	segments := make([]TrailWorkoutSegment, len(spans))
	rawDistances := make([]float64, len(spans))
	rawGains := make([]float64, len(spans))
	rawLosses := make([]float64, len(spans))
	rawNetDeltas := make([]float64, len(spans))

	for i, s := range spans {
		seg := TrailWorkoutSegment{
			SegmentID: i + 1,
			EndElevM:  int(math.Round(points[s.end].smoothed)),
		}

		rawDistance := points[s.end].dist - points[s.start].dist
		if rawDistance < 0 {
			rawDistance = 0
		}
		rawDistances[i] = rawDistance
		rawNetDeltas[i] = points[s.end].smoothed - points[s.start].smoothed

		gain, loss := elevationGainLoss(points, s.start, s.end, hysteresis)
		var hrSum, hrWeight, cadenceSum, cadenceWeight float64
		var movingTime, elapsedTime int

		for j := s.start; j < s.end; j++ {
			dt := points[j+1].offset - points[j].offset
			if dt <= 0 {
				continue
			}
			elapsedTime += dt
			if points[j].moving {
				movingTime += dt
				if points[j].hasHeartRate {
					hrSum += float64(points[j].heartRate) * float64(dt)
					hrWeight += float64(dt)
				}
				if points[j].hasCadence {
					cadenceSum += points[j].cadence * float64(dt)
					cadenceWeight += float64(dt)
				}
			}
		}

		rawGains[i] = gain
		rawLosses[i] = loss
		seg.MovingTimeS = movingTime
		seg.ElapsedTimeS = elapsedTime

		if hrWeight > 0 {
			value := int(math.Round(hrSum / hrWeight))
			seg.AvgHR = &value
		}
		if cadenceWeight > 0 {
			value := int(math.Round(cadenceSum / cadenceWeight))
			seg.AvgCadence = &value
		}

		segments[i] = seg
	}

	if totalGainTarget != nil {
		rawGains = applyElevationTarget(rawGains, rawNetDeltas, rawDistances, *totalGainTarget, true)
	}
	if totalLossTarget != nil {
		rawLosses = applyElevationTarget(rawLosses, rawNetDeltas, rawDistances, *totalLossTarget, false)
	}

	dists := allocateRounded(rawDistances)
	gains := allocateRounded(rawGains)
	losses := allocateRounded(rawLosses)

	for i := range segments {
		segments[i].DistM = dists[i]
		segments[i].ElevGainM = gains[i]
		segments[i].ElevLossM = losses[i]

		if segments[i].DistM > 0 {
			grade := (float64(segments[i].ElevGainM-segments[i].ElevLossM) / float64(segments[i].DistM)) * 100
			segments[i].AvgGradePct = math.Round(grade*10) / 10
		}
	}

	return segments
}

func elevationGainLoss(points []trailPoint, start, end int, hysteresis float64) (float64, float64) {
	if end <= start {
		return 0, 0
	}

	if hysteresis <= 0 {
		var gain, loss float64
		for j := start; j < end; j++ {
			delta := points[j+1].smoothed - points[j].smoothed
			if delta > 0 {
				gain += delta
			} else if delta < 0 {
				loss -= delta
			}
		}
		return gain, loss
	}

	anchor := points[start].smoothed
	peak := anchor
	valley := anchor
	direction := 0
	var gain, loss float64

	for j := start + 1; j <= end; j++ {
		value := points[j].smoothed
		switch direction {
		case 0:
			if value > peak {
				peak = value
			}
			if value < valley {
				valley = value
			}
			if value-anchor >= hysteresis {
				direction = 1
				peak = value
			} else if anchor-value >= hysteresis {
				direction = -1
				valley = value
			}
		case 1:
			if value > peak {
				peak = value
			} else if peak-value >= hysteresis {
				gain += peak - anchor
				anchor = peak
				direction = -1
				valley = value
			}
		case -1:
			if value < valley {
				valley = value
			} else if value-valley >= hysteresis {
				loss += anchor - valley
				anchor = valley
				direction = 1
				peak = value
			}
		}
	}

	finalValue := points[end].smoothed
	switch direction {
	case 1:
		if finalValue > anchor {
			gain += finalValue - anchor
		}
	case -1:
		if anchor > finalValue {
			loss += anchor - finalValue
		}
	}

	return gain, loss
}

func applyElevationTarget(values, netDeltas, distances []float64, target int, isGain bool) []float64 {
	if target < 0 {
		target = 0
	}
	targetValue := float64(target)
	total := sumFloats(values)
	if total <= 0 {
		if targetValue <= 0 {
			return values
		}
		return allocateByWeights(distances, targetValue)
	}
	if targetValue >= total {
		if math.Abs(targetValue-total) < 1e-9 {
			return values
		}
		factor := targetValue / total
		scaled := make([]float64, len(values))
		for i, value := range values {
			scaled[i] = value * factor
		}
		return scaled
	}

	reduction := total - targetValue
	excess := make([]float64, len(values))
	for i, value := range values {
		var monotonic float64
		if isGain {
			monotonic = math.Max(0, netDeltas[i])
		} else {
			monotonic = math.Max(0, -netDeltas[i])
		}
		excess[i] = math.Max(0, value-monotonic)
	}
	totalExcess := sumFloats(excess)
	if totalExcess >= reduction && totalExcess > 0 {
		factor := reduction / totalExcess
		scaled := make([]float64, len(values))
		for i, value := range values {
			scaled[i] = math.Max(0, value-excess[i]*factor)
		}
		return scaled
	}

	remainingTotal := total - totalExcess
	if remainingTotal <= 0 {
		return allocateByWeights(distances, targetValue)
	}
	factor := targetValue / remainingTotal
	scaled := make([]float64, len(values))
	for i, value := range values {
		base := math.Max(0, value-excess[i])
		scaled[i] = base * factor
	}
	return scaled
}

func sumFloats(values []float64) float64 {
	total := 0.0
	for _, value := range values {
		total += value
	}
	return total
}

func allocateByWeights(weights []float64, target float64) []float64 {
	scaled := make([]float64, len(weights))
	total := sumFloats(weights)
	if total > 0 {
		for i, weight := range weights {
			scaled[i] = target * weight / total
		}
		return scaled
	}
	if len(weights) > 0 {
		for i := range scaled {
			scaled[i] = target / float64(len(weights))
		}
	}
	return scaled
}

func allocateRounded(values []float64) []int {
	result := make([]int, len(values))
	fracs := make([]float64, len(values))
	sumFloors := 0
	sumRaw := 0.0

	for i, value := range values {
		if value < 0 {
			value = 0
		}
		floor := math.Floor(value)
		result[i] = int(floor)
		fracs[i] = value - floor
		sumFloors += result[i]
		sumRaw += value
	}

	target := int(math.Round(sumRaw))
	remaining := target - sumFloors
	if remaining <= 0 {
		return result
	}

	indices := make([]int, len(values))
	for i := range indices {
		indices[i] = i
	}
	sort.SliceStable(indices, func(i, j int) bool {
		return fracs[indices[i]] > fracs[indices[j]]
	})

	for i := 0; i < remaining && i < len(indices); i++ {
		result[indices[i]]++
	}

	return result
}

func buildTrailWorkoutMetadata(act *Activity, options TrailWorkoutMetadataOptions, segments []TrailWorkoutSegment) TrailWorkoutMetadata {
	metadata := TrailWorkoutMetadata{
		ActivityID:         options.ActivityID,
		Date:               options.Date,
		Sport:              options.Sport,
		SurfaceConditions:  options.SurfaceConditions,
		PolesUsed:          options.PolesUsed,
		RPE1To10:           options.RPE1To10,
		RightPeroneal0To10: options.RightPeroneal0To10,
	}

	if metadata.Date == "" && !act.StartTime.IsZero() {
		metadata.Date = act.StartTime.UTC().Format("2006-01-02")
	}
	if metadata.Sport == "" {
		metadata.Sport = strings.ReplaceAll(string(act.Sport), "-", "_")
	}
	if metadata.ActivityID == "" {
		if metadata.Date != "" && metadata.Sport != "" {
			metadata.ActivityID = metadata.Date + "_" + metadata.Sport
		} else if metadata.Date != "" {
			metadata.ActivityID = metadata.Date
		} else {
			metadata.ActivityID = metadata.Sport
		}
	}

	for _, segment := range segments {
		metadata.TotalDistM += segment.DistM
		metadata.TotalElevGainM += segment.ElevGainM
		metadata.TotalElevLossM += segment.ElevLossM
		metadata.TotalMovingTimeS += segment.MovingTimeS
		metadata.TotalElapsedTimeS += segment.ElapsedTimeS
	}

	return metadata
}

func ValidateTrailWorkout(result *TrailWorkoutExport) error {
	if result == nil {
		return ErrInvalidSegmentData
	}
	if len(result.Segments) == 0 {
		return fmt.Errorf("%w: no segments", ErrInvalidSegmentData)
	}

	totalDist := 0
	totalElapsed := 0
	totalGain := 0
	totalLoss := 0

	for i, seg := range result.Segments {
		if seg.SegmentID != i+1 {
			return fmt.Errorf("%w: segment_id %d is out of order", ErrInvalidSegmentData, seg.SegmentID)
		}
		if seg.DistM < 0 || seg.MovingTimeS < 0 || seg.ElapsedTimeS < 0 || seg.ElevGainM < 0 || seg.ElevLossM < 0 {
			return fmt.Errorf("%w: negative value in segment %d", ErrInvalidSegmentData, seg.SegmentID)
		}
		totalDist += seg.DistM
		totalElapsed += seg.ElapsedTimeS
		totalGain += seg.ElevGainM
		totalLoss += seg.ElevLossM
	}

	if !withinRelativeTolerance(float64(totalDist), float64(result.Metadata.TotalDistM), 0.01) {
		return fmt.Errorf("%w: distance conservation failed: segments=%d total=%d", ErrInvalidSegmentData, totalDist, result.Metadata.TotalDistM)
	}
	if totalElapsed != result.Metadata.TotalElapsedTimeS {
		return fmt.Errorf("%w: elapsed time conservation failed: segments=%d total=%d", ErrInvalidSegmentData, totalElapsed, result.Metadata.TotalElapsedTimeS)
	}
	if !withinRelativeTolerance(float64(totalGain), float64(result.Metadata.TotalElevGainM), 0.03) {
		return fmt.Errorf("%w: elevation gain conservation failed: segments=%d total=%d", ErrInvalidSegmentData, totalGain, result.Metadata.TotalElevGainM)
	}
	if !withinRelativeTolerance(float64(totalLoss), float64(result.Metadata.TotalElevLossM), 0.03) {
		return fmt.Errorf("%w: elevation loss conservation failed: segments=%d total=%d", ErrInvalidSegmentData, totalLoss, result.Metadata.TotalElevLossM)
	}

	return nil
}

func withinRelativeTolerance(sum, total, tolerance float64) bool {
	if total == 0 {
		return sum == 0
	}
	return math.Abs(sum-total) <= tolerance*math.Abs(total)
}

func (w *TrailWorkoutExport) MetadataJSON() ([]byte, error) {
	return json.Marshal(w.Metadata)
}

func (w *TrailWorkoutExport) CSV() (string, error) {
	var builder strings.Builder
	writer := csv.NewWriter(&builder)

	header := []string{
		"segment_id",
		"dist_m",
		"end_elev_m",
		"elev_gain_m",
		"elev_loss_m",
		"avg_grade_pct",
		"moving_time_s",
		"elapsed_time_s",
		"avg_hr",
		"avg_cadence",
	}
	if err := writer.Write(header); err != nil {
		return "", err
	}

	for _, seg := range w.Segments {
		hr := ""
		if seg.AvgHR != nil {
			hr = strconv.Itoa(*seg.AvgHR)
		}
		cadence := ""
		if seg.AvgCadence != nil {
			cadence = strconv.Itoa(*seg.AvgCadence)
		}

		row := []string{
			strconv.Itoa(seg.SegmentID),
			strconv.Itoa(seg.DistM),
			strconv.Itoa(seg.EndElevM),
			strconv.Itoa(seg.ElevGainM),
			strconv.Itoa(seg.ElevLossM),
			fmt.Sprintf("%.1f", seg.AvgGradePct),
			strconv.Itoa(seg.MovingTimeS),
			strconv.Itoa(seg.ElapsedTimeS),
			hr,
			cadence,
		}
		if err := writer.Write(row); err != nil {
			return "", err
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return "", err
	}

	return builder.String(), nil
}

func (w *TrailWorkoutExport) Render() (string, error) {
	metadata, err := w.MetadataJSON()
	if err != nil {
		return "", err
	}
	csvData, err := w.CSV()
	if err != nil {
		return "", err
	}

	var builder strings.Builder
	builder.WriteString("# ACTIVITY: ")
	builder.Write(metadata)
	builder.WriteString("\n")
	builder.WriteString(csvData)

	return builder.String(), nil
}
