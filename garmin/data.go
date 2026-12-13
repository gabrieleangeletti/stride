package garmin

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gabrieleangeletti/stride"
)

type ActivityUUID string

func (u *ActivityUUID) UnmarshalJSON(b []byte) error {
	value := strings.TrimSpace(string(b))

	switch {
	case value == "", value == "null", value == `""`:
		*u = ""
		return nil
	case strings.HasPrefix(value, `"`):
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}

		*u = ActivityUUID(s)
		return nil
	}

	var payload struct {
		UUID string `json:"uuid"`
	}
	if err := json.Unmarshal(b, &payload); err != nil {
		return err
	}

	*u = ActivityUUID(payload.UUID)
	return nil
}

type SimpleActivityType struct {
	Key    string  `json:"key"`
	Parent *string `json:"parent"`
}

type ActivityType struct {
	TypeID       int64  `json:"typeId"`
	TypeKey      string `json:"typeKey"`
	ParentTypeID *int64 `json:"parentTypeId"`
}

type EventType struct {
	TypeID  int64  `json:"typeId"`
	TypeKey string `json:"typeKey"`
}

type ActivitySummary struct {
	ActivityID              int64               `json:"activityId"`
	ActivityUUID            ActivityUUID        `json:"activityUUID"`
	ActivityName            string              `json:"activityName"`
	Description             string              `json:"description"`
	StartTimeLocal          GarminLocalDateTime `json:"startTimeLocal"`
	StartTimeGMT            GarminGMTDateTime   `json:"startTimeGMT"`
	EndTimeGMT              GarminGMTDateTime   `json:"endTimeGMT"`
	ActivityType            ActivityType        `json:"activityType"`
	EventType               EventType           `json:"eventType"`
	ParentID                int64               `json:"parentId"`
	IsParent                bool                `json:"isParent"`
	IsFavorite              bool                `json:"isFavorite"`
	IsManualActivity        bool                `json:"isManualActivity"`
	HasPolyline             bool                `json:"hasPolyline"`
	LocationName            string              `json:"locationName"`
	Manufacturer            string              `json:"manufacturer"`
	Distance                float64             `json:"distance"`
	Duration                float64             `json:"duration"`
	MovingDuration          float64             `json:"movingDuration"`
	ElapsedDuration         float64             `json:"elapsedDuration"`
	ElevationGain           float64             `json:"elevationGain"`
	ElevationLoss           float64             `json:"elevationLoss"`
	AverageSpeed            float64             `json:"averageSpeed"`
	MaxSpeed                float64             `json:"maxSpeed"`
	AverageHR               float64             `json:"averageHR"`
	MaxHR                   float64             `json:"maxHR"`
	Calories                float64             `json:"calories"`
	StartLatitude           float64             `json:"startLatitude"`
	StartLongitude          float64             `json:"startLongitude"`
	EndLatitude             float64             `json:"endLatitude"`
	EndLongitude            float64             `json:"endLongitude"`
	AvgPower                float64             `json:"avgPower"`
	MaxPower                float64             `json:"maxPower"`
	NormPower               float64             `json:"normPower"`
	TrainingStressScore     float64             `json:"trainingStressScore"`
	IntensityFactor         float64             `json:"intensityFactor"`
	AerobicTrainingEffect   float64             `json:"aerobicTrainingEffect"`
	AnaerobicTrainingEffect float64             `json:"anaerobicTrainingEffect"`
	LapCount                int                 `json:"lapCount"`
	Comments                json.RawMessage     `json:"comments"`
	SplitSummaries          json.RawMessage     `json:"splitSummaries"`
	SummarizedExerciseSets  json.RawMessage     `json:"summarizedExerciseSets"`
}

func (a ActivitySummary) Sport() (stride.Sport, error) {
	return sportFromTypeKey(a.ActivityType.TypeKey)
}

func (a ActivitySummary) IsEnduranceActivity() (bool, error) {
	sport, err := a.Sport()
	if err != nil {
		return false, err
	}

	return stride.IsEnduranceActivity(sport), nil
}

func (a ActivitySummary) ToActivity() (*stride.Activity, error) {
	sport, err := a.Sport()
	if err != nil {
		return nil, err
	}

	return &stride.Activity{
		Provider:      stride.ProviderGarmin,
		Sport:         sport,
		StartTime:     a.StartTimeGMT.Time(),
		ElapsedTime:   uint32(a.Duration),
		MovingTime:    uint32(a.MovingDuration),
		Distance:      uint32(a.Distance),
		AvgSpeed:      uint16(a.AverageSpeed),
		AvgHR:         optionalUint8(a.AverageHR),
		MaxHR:         optionalUint8(a.MaxHR),
		ElevationGain: optionalUint16(a.ElevationGain),
		ElevationLoss: optionalUint16(a.ElevationLoss),
	}, nil
}

type ActivityDetail struct {
	ActivityID         int64                `json:"activityId"`
	ActivityUUID       ActivityUUID         `json:"activityUUID"`
	ActivityName       string               `json:"activityName"`
	Description        string               `json:"description"`
	ParentID           int64                `json:"parentId"`
	ParentName         string               `json:"parentName"`
	IsMultiSportParent bool                 `json:"isMultiSportParent"`
	LocationName       string               `json:"locationName"`
	ActivityType       ActivityType         `json:"activityTypeDTO"`
	EventType          EventType            `json:"eventTypeDTO"`
	Summary            ActivitySummaryStats `json:"summaryDTO"`
	SplitSummaries     json.RawMessage      `json:"splitSummaries"`
	Metadata           json.RawMessage      `json:"metadataDTO"`
	TimeZone           json.RawMessage      `json:"timeZoneUnitDTO"`
	AccessControl      json.RawMessage      `json:"accessControlRuleDTO"`
	DeviceDisplayUnits json.RawMessage      `json:"deviceDisplayUnitsDTO"`
	DiveInfo           json.RawMessage      `json:"diveInfo"`
	VideoGameInfo      json.RawMessage      `json:"videoGameInfo"`
}

func (a ActivityDetail) LastUpdateDate() (time.Time, bool, error) {
	if len(a.Metadata) == 0 || string(a.Metadata) == "null" {
		return time.Time{}, false, nil
	}

	var metadata struct {
		LastUpdateDate GarminGMTDateTime `json:"lastUpdateDate"`
	}

	if err := json.Unmarshal(a.Metadata, &metadata); err != nil {
		return time.Time{}, false, err
	}

	lastUpdateDate := metadata.LastUpdateDate.Time()
	if lastUpdateDate.IsZero() {
		return time.Time{}, false, nil
	}

	return lastUpdateDate, true, nil
}

func (a ActivityDetail) Sport() (stride.Sport, error) {
	return sportFromTypeKey(a.ActivityType.TypeKey)
}

func (a ActivityDetail) IsEnduranceActivity() (bool, error) {
	sport, err := a.Sport()
	if err != nil {
		return false, err
	}

	return stride.IsEnduranceActivity(sport), nil
}

func (a ActivityDetail) ToActivity() (*stride.Activity, error) {
	sport, err := a.Sport()
	if err != nil {
		return nil, err
	}

	return &stride.Activity{
		Provider:      stride.ProviderGarmin,
		Sport:         sport,
		StartTime:     a.Summary.StartTimeGMT.Time(),
		ElapsedTime:   uint32(a.Summary.ElapsedDuration),
		MovingTime:    uint32(a.Summary.MovingDuration),
		Distance:      uint32(a.Summary.Distance),
		AvgSpeed:      uint16(a.Summary.AverageSpeed),
		AvgHR:         optionalUint8(a.Summary.AverageHR),
		MaxHR:         optionalUint8(a.Summary.MaxHR),
		ElevationGain: optionalUint16(a.Summary.ElevationGain),
		ElevationLoss: optionalUint16(a.Summary.ElevationLoss),
	}, nil
}

type ActivitySummaryStats struct {
	StartTimeLocal           GarminLocalDateTime `json:"startTimeLocal"`
	StartTimeGMT             GarminGMTDateTime   `json:"startTimeGMT"`
	StartLatitude            float64             `json:"startLatitude"`
	StartLongitude           float64             `json:"startLongitude"`
	EndLatitude              float64             `json:"endLatitude"`
	EndLongitude             float64             `json:"endLongitude"`
	Distance                 float64             `json:"distance"`
	Duration                 float64             `json:"duration"`
	MovingDuration           float64             `json:"movingDuration"`
	ElapsedDuration          float64             `json:"elapsedDuration"`
	ElevationGain            float64             `json:"elevationGain"`
	ElevationLoss            float64             `json:"elevationLoss"`
	MaxElevation             float64             `json:"maxElevation"`
	MinElevation             float64             `json:"minElevation"`
	AvgElevation             float64             `json:"avgElevation"`
	AverageSpeed             float64             `json:"averageSpeed"`
	AverageMovingSpeed       float64             `json:"averageMovingSpeed"`
	MaxSpeed                 float64             `json:"maxSpeed"`
	Calories                 float64             `json:"calories"`
	AverageHR                float64             `json:"averageHR"`
	MaxHR                    float64             `json:"maxHR"`
	MinHR                    float64             `json:"minHR"`
	AverageRunCadence        float64             `json:"averageRunCadence"`
	MaxRunCadence            float64             `json:"maxRunCadence"`
	AverageBikeCadence       float64             `json:"averageBikeCadence"`
	MaxBikeCadence           float64             `json:"maxBikeCadence"`
	AverageSwimCadence       float64             `json:"averageSwimCadence"`
	MaxSwimCadence           float64             `json:"maxSwimCadence"`
	AveragePower             float64             `json:"averagePower"`
	MaxPower                 float64             `json:"maxPower"`
	MinPower                 float64             `json:"minPower"`
	NormalizedPower          float64             `json:"normalizedPower"`
	FunctionalThresholdPower float64             `json:"functionalThresholdPower"`
	TotalWork                float64             `json:"totalWork"`
	LeftBalance              float64             `json:"leftBalance"`
	RightBalance             float64             `json:"rightBalance"`
	TrainingEffect           float64             `json:"trainingEffect"`
	AnaerobicTrainingEffect  float64             `json:"anaerobicTrainingEffect"`
	TrainingStressScore      float64             `json:"trainingStressScore"`
	IntensityFactor          float64             `json:"intensityFactor"`
	ActivityTrainingLoad     float64             `json:"activityTrainingLoad"`
	AverageTemperature       float64             `json:"averageTemperature"`
	MaxTemperature           float64             `json:"maxTemperature"`
	MinTemperature           float64             `json:"minTemperature"`
	GroundContactTime        float64             `json:"groundContactTime"`
	StrideLength             float64             `json:"strideLength"`
	VerticalOscillation      float64             `json:"verticalOscillation"`
	VerticalRatio            float64             `json:"verticalRatio"`
	PoolLength               float64             `json:"poolLength"`
	TotalNumberOfStrokes     int                 `json:"totalNumberOfStrokes"`
	AverageSWOLF             float64             `json:"averageSWOLF"`
	Steps                    int                 `json:"steps"`
	NumberOfActiveLengths    int                 `json:"numberOfActiveLengths"`
	ModerateIntensityMinutes int                 `json:"moderateIntensityMinutes"`
	VigorousIntensityMinutes int                 `json:"vigorousIntensityMinutes"`
	AvgStress                float64             `json:"avgStress"`
	MaxStress                float64             `json:"maxStress"`
	MinRespirationRate       float64             `json:"minRespirationRate"`
	MaxRespirationRate       float64             `json:"maxRespirationRate"`
	AvgRespirationRate       float64             `json:"avgRespirationRate"`
}

type ActivityWorkout struct {
	Index         int             `json:"index"`
	WorkoutName   string          `json:"workoutName"`
	TimeCreated   string          `json:"timeCreated"`
	Sport         string          `json:"sport"`
	Manufacturer  string          `json:"manufacturer"`
	MultisportSet int             `json:"multisportSet"`
	WorkoutPhrase string          `json:"workoutPhrase"`
	Steps         json.RawMessage `json:"steps"`
}

func sportFromTypeKey(key string) (stride.Sport, error) {
	switch key {
	case "running", "street_running", "track_running", "treadmill_running", "indoor_running":
		return stride.SportRunning, nil

	case "trail_running", "ultra_run":
		return stride.SportTrailRunning, nil

	case "cycling", "road_biking", "mountain_biking", "indoor_cycling", "virtual_ride", "bmx":
		return stride.SportCycling, nil

	case "gravel_cycling":
		return stride.SportGravelCycling, nil

	case "hiking", "walking":
		return stride.SportHiking, nil

	case "lap_swimming", "open_water_swimming", "swimming":
		return stride.SportSwimming, nil

	case "kayaking", "rowing", "stand_up_paddleboarding", "whitewater_rafting":
		return stride.SportKayaking, nil

	case "surfing", "windsurfing":
		return stride.SportSurfing, nil

	case "rock_climbing", "bouldering", "indoor_rock_climbing":
		return stride.SportRockClimbing, nil

	case "elliptical":
		return stride.SportElliptical, nil

	case "stair_climbing":
		return stride.SportStairStepper, nil

	case "inline_skating":
		return stride.SportInlineSkating, nil

	default:
		return "", fmt.Errorf("%w: %s", stride.ErrUnsupportedSportType, key)
	}
}

func optionalUint8(v float64) stride.Optional[uint8] {
	if v <= 0 {
		return stride.Optional[uint8]{}
	}

	return stride.Optional[uint8]{Value: uint8(v), Valid: true}
}

func optionalUint16(v float64) stride.Optional[uint16] {
	if v <= 0 {
		return stride.Optional[uint16]{}
	}

	return stride.Optional[uint16]{Value: uint16(v), Valid: true}
}
