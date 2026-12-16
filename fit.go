package stride

import (
	"bytes"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/muktihari/fit/decoder"
	"github.com/muktihari/fit/encoder"
	"github.com/muktihari/fit/profile/filedef"
	"github.com/muktihari/fit/profile/mesgdef"
	"github.com/muktihari/fit/profile/typedef"
	"github.com/muktihari/fit/proto"
)

type FITSport struct {
	Sport    typedef.Sport
	SubSport typedef.SubSport
}

func CreateFITFileInMemory(data *Activity, ts *ActivityTimeseries, sport Sport) ([]byte, error) {
	now := time.Now()

	activity := filedef.NewActivity()

	activity.FileId = *mesgdef.NewFileId(nil).
		SetType(typedef.FileActivity).
		SetTimeCreated(now).
		SetManufacturer(typedef.ManufacturerGarmin).
		SetProductName("Enduro 3")

	activity.Activity = mesgdef.NewActivity(nil).
		SetType(typedef.ActivityManual).
		SetTimestamp(data.StartTime).
		SetNumSessions(1)

	fitSport, err := sportToFitSport(sport)
	if err != nil {
		return nil, err
	}

	session := mesgdef.NewSession(nil).
		SetStartTime(data.StartTime).
		SetTotalElapsedTime(data.ElapsedTime).
		SetTotalMovingTime(data.MovingTime).
		SetTotalTimerTime(data.ElapsedTime).
		SetTotalDistance(data.Distance).
		SetSport(fitSport.Sport).
		SetSubSport(fitSport.SubSport).
		SetAvgSpeed(data.AvgSpeed)

	if data.AvgHR.Valid {
		session = session.SetAvgHeartRate(data.AvgHR.Value)
	}

	if data.MaxHR.Valid {
		session = session.SetMaxHeartRate(data.MaxHR.Value)
	}

	if data.ElevationGain.Valid {
		session = session.SetTotalAscent(data.ElevationGain.Value)
	}

	if data.ElevationLoss.Valid {
		session = session.SetTotalDescent(data.ElevationLoss.Value)
	}

	activity.Sessions = append(activity.Sessions, session)

	for _, d := range ts.Data {
		if d.IsEmpty() {
			continue
		}

		t := ts.StartTime.Add(time.Duration(d.Offset) * time.Second)

		record := mesgdef.NewRecord(nil).SetTimestamp(t)

		if d.Distance.Valid {
			record = record.SetDistance(d.Distance.Value)
		}

		if d.Velocity.Valid {
			record = record.SetSpeed(d.Velocity.Value)
		}

		if d.Altitude.Valid {
			record = record.SetAltitudeScaled(d.Altitude.Value)
		}

		if d.Cadence.Valid {
			record = record.SetCadence(d.Cadence.Value)
		}

		if d.HeartRate.Valid {
			record = record.SetHeartRate(d.HeartRate.Value)
		}

		if d.Latitude.Valid && d.Longitude.Valid {
			record = record.SetPositionLatDegrees(d.Latitude.Value)
			record = record.SetPositionLongDegrees(d.Longitude.Value)
		}

		activity.Records = append(activity.Records, record)
	}

	fit := activity.ToFIT(nil)

	buf := new(bytes.Buffer)

	enc := encoder.New(buf, encoder.WithProtocolVersion(proto.V2))
	if err := enc.Encode(&fit); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func FITFileToActivityTimeseries(data []byte) (*ActivityTimeseries, error) {
	_, timeseries, err := ParseFITFileFromMemory(data)
	if err != nil {
		return nil, err
	}

	return timeseries, nil
}

func ParseFITFileFromMemory(data []byte) (*Activity, *ActivityTimeseries, error) {
	dec := decoder.New(bytes.NewReader(data))

	fit, err := dec.Decode()
	if err != nil {
		return nil, nil, err
	}

	activityFile := filedef.NewActivity(fit.Messages...)
	if len(activityFile.Records) == 0 {
		return nil, nil, ErrNoTrackPoints
	}

	startTime := activityFile.Records[0].Timestamp
	if len(activityFile.Sessions) > 0 && !activityFile.Sessions[0].StartTime.IsZero() {
		startTime = activityFile.Sessions[0].StartTime
	}

	pausedIntervals := buildFITPausedIntervals(activityFile.Events)

	timeseries := &ActivityTimeseries{
		StartTime: startTime,
		Data:      make([]ActivityTimeseriesEntry, 0, len(activityFile.Records)),
	}

	for _, record := range activityFile.Records {
		speed, hasSpeed := firstValidFloat(record.EnhancedSpeedScaled(), record.SpeedScaled())
		altitude, hasAltitude := firstValidFloat(record.EnhancedAltitudeScaled(), record.AltitudeScaled())
		distance := record.DistanceScaled()
		cadence, hasCadence := fitRecordCadence(record)

		entry := ActivityTimeseriesEntry{
			Offset:    int(record.Timestamp.Unix() - startTime.Unix()),
			HeartRate: Optional[uint8]{Value: record.HeartRate, Valid: record.HeartRate > 0 && record.HeartRate != 255},
			Cadence:   Optional[uint8]{Value: cadence, Valid: hasCadence},
			Velocity:  Optional[uint16]{Value: uint16(sanitizeFloat(speed)), Valid: hasSpeed},
			Altitude:  Optional[float64]{Value: sanitizeFloat(altitude), Valid: hasAltitude},
			Distance:  Optional[uint32]{Value: uint32(sanitizeFloat(distance)), Valid: !math.IsNaN(distance)},
			Paused:    isTimePaused(record.Timestamp, pausedIntervals),
		}

		if !math.IsNaN(record.PositionLatDegrees()) && !math.IsNaN(record.PositionLongDegrees()) {
			lat := record.PositionLatDegrees()
			lon := record.PositionLongDegrees()
			entry.Latitude = Optional[float64]{Value: lat, Valid: lat != 0}
			entry.Longitude = Optional[float64]{Value: lon, Valid: lon != 0}
		}

		timeseries.Data = append(timeseries.Data, entry)
	}

	activity := &Activity{
		StartTime: startTime,
		Sport:     SportUnknown,
	}

	if len(activityFile.Sessions) > 0 {
		session := activityFile.Sessions[0]
		activity.Sport = fitSportToSport(session.Sport, session.SubSport)
		activity.ElapsedTime = scaledToUint32(session.TotalElapsedTimeScaled())
		activity.MovingTime = scaledToUint32(session.TotalMovingTimeScaled())
		activity.Distance = scaledToUint32(session.TotalDistanceScaled())
	}

	return activity, timeseries, nil
}

func fitRecordCadence(record *mesgdef.Record) (uint8, bool) {
	if value := record.Cadence256Scaled(); !math.IsNaN(value) && !math.IsInf(value, 0) && value > 0 {
		rounded := int(math.Round(value))
		if rounded > 255 {
			rounded = 255
		}
		return uint8(rounded), true
	}

	if record.Cadence == 0 || record.Cadence == 255 {
		return 0, false
	}

	value := float64(record.Cadence)
	if fractional := record.FractionalCadenceScaled(); !math.IsNaN(fractional) && !math.IsInf(fractional, 0) {
		value += fractional
	}
	rounded := int(math.Round(value))
	if rounded > 255 {
		rounded = 255
	}
	return uint8(rounded), true
}

func firstValidFloat(values ...float64) (float64, bool) {
	for _, value := range values {
		if !math.IsNaN(value) && !math.IsInf(value, 0) {
			return value, true
		}
	}
	return 0, false
}

func scaledToUint32(value float64) uint32 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0
	}
	return uint32(value)
}

type fitPausedInterval struct {
	start time.Time
	end   time.Time
}

func buildFITPausedIntervals(events []*mesgdef.Event) []fitPausedInterval {
	sorted := append([]*mesgdef.Event(nil), events...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Timestamp.Before(sorted[j].Timestamp)
	})

	intervals := make([]fitPausedInterval, 0)
	paused := false
	var pauseStart time.Time

	for _, event := range sorted {
		if event == nil || event.Event != typedef.EventTimer || event.Timestamp.IsZero() {
			continue
		}

		switch event.EventType {
		case typedef.EventTypeStop, typedef.EventTypeStopAll, typedef.EventTypeStopDisable, typedef.EventTypeStopDisableAll:
			if !paused {
				paused = true
				pauseStart = event.Timestamp
			}
		case typedef.EventTypeStart:
			if paused {
				if event.Timestamp.After(pauseStart) {
					intervals = append(intervals, fitPausedInterval{start: pauseStart, end: event.Timestamp})
				}
				paused = false
			}
		}
	}

	if paused {
		intervals = append(intervals, fitPausedInterval{start: pauseStart})
	}

	return intervals
}

func isTimePaused(timestamp time.Time, intervals []fitPausedInterval) bool {
	if timestamp.IsZero() {
		return false
	}
	for _, interval := range intervals {
		if timestamp.Before(interval.start) {
			return false
		}
		if interval.end.IsZero() || timestamp.Before(interval.end) {
			return true
		}
	}
	return false
}

func fitSportToSport(sport typedef.Sport, subSport typedef.SubSport) Sport {
	switch sport {
	case typedef.SportCycling:
		if subSport == typedef.SubSportGravelCycling {
			return SportGravelCycling
		}
		return SportCycling
	case typedef.SportRunning:
		if subSport == typedef.SubSportTrail {
			return SportTrailRunning
		}
		return SportRunning
	case typedef.SportHiking:
		return SportHiking
	case typedef.SportFitnessEquipment:
		if subSport == typedef.SubSportElliptical {
			return SportElliptical
		}
		if subSport == typedef.SubSportStairClimbing {
			return SportStairStepper
		}
		return SportUnknown
	case typedef.SportInlineSkating:
		return SportInlineSkating
	case typedef.SportKayaking:
		return SportKayaking
	case typedef.SportRockClimbing:
		return SportRockClimbing
	case typedef.SportSurfing:
		return SportSurfing
	case typedef.SportSwimming:
		return SportSwimming
	default:
		return SportUnknown
	}
}

func sanitizeFloat(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}

	return value
}

func sportToFitSport(sport Sport) (FITSport, error) {
	switch sport {
	case SportCycling:
		return FITSport{Sport: typedef.SportCycling}, nil

	case SportElliptical:
		return FITSport{Sport: typedef.SportFitnessEquipment, SubSport: typedef.SubSportElliptical}, nil

	case SportHiking:
		return FITSport{Sport: typedef.SportHiking}, nil

	case SportInlineSkating:
		return FITSport{Sport: typedef.SportInlineSkating}, nil

	case SportKayaking:
		return FITSport{Sport: typedef.SportKayaking}, nil

	case SportRockClimbing:
		return FITSport{Sport: typedef.SportRockClimbing}, nil

	case SportRunning:
		return FITSport{Sport: typedef.SportRunning}, nil

	case SportStairStepper:
		return FITSport{Sport: typedef.SportFitnessEquipment, SubSport: typedef.SubSportStairClimbing}, nil

	case SportSurfing:
		return FITSport{Sport: typedef.SportSurfing}, nil

	case SportSwimming:
		return FITSport{Sport: typedef.SportSwimming}, nil

	case SportTrailRunning:
		return FITSport{Sport: typedef.SportRunning, SubSport: typedef.SubSportTrail}, nil

	default:
		return FITSport{}, fmt.Errorf("unknown sport: %s", sport)
	}
}
