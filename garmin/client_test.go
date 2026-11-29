package garmin

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gabrieleangeletti/stride"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testAccessToken = "test-access-token"

const summarizedActivitiesJSON = `[
  {
    "activityId": 12345678901,
    "activityUUID": "5b4a1f7e-0f5a-4f59-9a4a-1e4d6c1e2a3b",
    "activityName": "Morning Run",
    "description": "Easy run",
    "startTimeLocal": "2026-08-31 17:01:18",
    "startTimeGMT": "2026-08-31 22:01:18",
    "endTimeGMT": "2026-08-31 22:41:22",
    "activityType": {"typeId": 1, "typeKey": "running", "parentTypeId": 17},
    "eventType": {"typeId": 9, "typeKey": "uncategorized"},
    "isFavorite": true,
    "isParent": false,
    "isManualActivity": false,
    "hasPolyline": true,
    "locationName": "Lisbon",
    "manufacturer": "GARMIN",
    "distance": 10000.5,
    "duration": 2400.931884765625,
    "elapsedDuration": 2404.966064453125,
    "movingDuration": 2396.947021484375,
    "elevationGain": 120.5,
    "elevationLoss": 118.2,
    "averageSpeed": 4.168,
    "maxSpeed": 5.2,
    "averageHR": 150.4,
    "maxHR": 178,
    "calories": 700,
    "startLatitude": 38.7223,
    "startLongitude": -9.1393,
    "endLatitude": 38.7301,
    "endLongitude": -9.1402,
    "avgPower": 250.5,
    "maxPower": 480,
    "normPower": 268.4,
    "trainingStressScore": 78.3,
    "intensityFactor": 0.85,
    "aerobicTrainingEffect": 3.2,
    "anaerobicTrainingEffect": 1.1,
    "lapCount": 4,
    "comments": null,
    "splitSummaries": [{"distance": 1000}],
    "summarizedExerciseSets": null
  }
]`

const activityDetailJSON = `{
  "activityId": 12345678901,
  "activityUUID": "5b4a1f7e-0f5a-4f59-9a4a-1e4d6c1e2a3b",
  "activityName": "Morning Run",
  "description": "Easy run",
  "parentId": 0,
  "isMultiSportParent": false,
  "activityTypeDTO": {"typeId": 1, "typeKey": "trail_running", "parentTypeId": 17},
  "eventTypeDTO": {"typeId": 9, "typeKey": "uncategorized"},
  "summaryDTO": {
    "startTimeLocal": "2026-08-31 17:01:18",
    "startTimeGMT": "2026-08-31 22:01:18",
    "distance": 21097.5,
    "duration": 5400.5,
    "movingDuration": 5300.25,
    "elapsedDuration": 5450.75,
    "elevationGain": 640.5,
    "elevationLoss": 630.25,
    "averageSpeed": 3.906,
    "averageMovingSpeed": 3.98,
    "maxSpeed": 5.1,
    "calories": 1600,
    "averageHR": 155,
    "maxHR": 182,
    "minHR": 88,
    "averageRunCadence": 172.5,
    "averagePower": 260,
    "normalizedPower": 271,
    "averageTemperature": 21.5,
    "steps": 18500,
    "moderateIntensityMinutes": 42,
    "vigorousIntensityMinutes": 18
  },
  "splitSummaries": [{"distance": 1000}],
  "metadataDTO": {"isOriginal": true},
  "diveInfo": null,
  "videoGameInfo": null
}`

const activityWorkoutsJSON = `[
  {
    "index": 1,
    "workoutName": "Threshold 5x1k",
    "timeCreated": "2022-08-10T09:47:59.031",
    "sport": "RUNNING",
    "manufacturer": "GARMIN",
    "multisportSet": 255,
    "workoutPhrase": "ANAEROBIC_SPEED",
    "steps": [{"type": "ExecutableStepDTO"}]
  }
]`

const activityTypesJSON = `[
  {"key": "running", "parent": null},
  {"key": "trail_running", "parent": "running"}
]`

func newTestClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	return NewClient(
		"api-key",
		WithBaseURL(server.URL),
		WithTokenSource(StaticTokenSource(testAccessToken)),
	)
}

func TestSearchActivities(t *testing.T) {
	var receivedPath string
	var receivedQuery url.Values
	var receivedAuth string

	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedPath = r.URL.Path
		receivedQuery = r.URL.Query()
		receivedAuth = r.Header.Get("Authorization")

		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, summarizedActivitiesJSON)
	}))

	startDate := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	endDate := time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC)
	excludeChildren := false
	favorite := 0
	minDistance := int64(1000)
	maxDuration := int64(3600)
	upperLatitude := 38.8
	leftLongitude := -9.2

	activities, err := client.SearchActivities(t.Context(), ActivityFilter{
		StartDate:               &startDate,
		EndDate:                 &endDate,
		ActivityType:            "running",
		ActivitySubType:         "trail_running",
		EventType:               "race",
		Search:                  "morning",
		SortBy:                  "distance",
		SortOrder:               "asc",
		ExcludeChildren:         &excludeChildren,
		Favorite:                &favorite,
		MinDistance:             &minDistance,
		MaxDuration:             &maxDuration,
		UpperLatitude:           &upperLatitude,
		LeftLongitude:           &leftLongitude,
		RequiredField:           []string{"distance", "averageHR"},
		ExcludedActivitySubType: []string{"treadmill_running"},
	})
	require.NoError(t, err)

	assert.Equal(t, "/activitylist-service/activities/search/activities", receivedPath)
	assert.Equal(t, "Bearer "+testAccessToken, receivedAuth)

	assert.Equal(t, "0", receivedQuery.Get("start"))
	assert.Equal(t, "99", receivedQuery.Get("limit"))
	assert.Equal(t, "2026-08-01", receivedQuery.Get("startDate"))
	assert.Equal(t, "2026-08-31", receivedQuery.Get("endDate"))
	assert.Equal(t, "running", receivedQuery.Get("activityType"))
	assert.Equal(t, "trail_running", receivedQuery.Get("activitySubType"))
	assert.Equal(t, "race", receivedQuery.Get("eventType"))
	assert.Equal(t, "morning", receivedQuery.Get("search"))
	assert.Equal(t, "distance", receivedQuery.Get("sortBy"))
	assert.Equal(t, "asc", receivedQuery.Get("sortOrder"))
	assert.Equal(t, "false", receivedQuery.Get("excludeChildren"))
	assert.Equal(t, "0", receivedQuery.Get("favorite"))
	assert.Equal(t, "1000", receivedQuery.Get("minDistance"))
	assert.Equal(t, "3600", receivedQuery.Get("maxDuration"))
	assert.Equal(t, "38.8", receivedQuery.Get("upperLatitude"))
	assert.Equal(t, "-9.2", receivedQuery.Get("leftLongitude"))
	assert.Empty(t, receivedQuery.Get("maxDistance"))
	assert.Equal(t, []string{"distance", "averageHR"}, receivedQuery["requiredField"])
	assert.Equal(t, []string{"treadmill_running"}, receivedQuery["excludedActivitySubType"])

	require.Len(t, activities, 1)

	activity := activities[0]
	assert.Equal(t, int64(12345678901), activity.ActivityID)
	assert.Equal(t, "Morning Run", activity.ActivityName)
	assert.Equal(t, "running", activity.ActivityType.TypeKey)
	assert.Equal(t, "uncategorized", activity.EventType.TypeKey)
	assert.Equal(t, 10000.5, activity.Distance)
	assert.Equal(t, 4, activity.LapCount)
	assert.True(t, activity.IsFavorite)
	assert.JSONEq(t, `[{"distance": 1000}]`, string(activity.SplitSummaries))

	assert.True(t, activity.StartTimeGMT.Time().Equal(time.Date(2026, 8, 31, 22, 1, 18, 0, time.UTC)))
	assert.True(t, activity.StartTimeLocal.Time().Equal(time.Date(2026, 8, 31, 17, 1, 18, 0, time.UTC)))

	sport, err := activity.Sport()
	require.NoError(t, err)
	assert.Equal(t, stride.SportRunning, sport)
}

func TestAllActivitiesPaginates(t *testing.T) {
	var requests atomic.Int32

	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)

		start, err := strconv.Atoi(r.URL.Query().Get("start"))
		assert.NoError(t, err)

		limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
		assert.NoError(t, err)

		activities := []ActivitySummary{}
		for i := start; i < start+limit && i < 5; i++ {
			activities = append(activities, ActivitySummary{ActivityID: int64(i)})
		}

		assert.NoError(t, json.NewEncoder(w).Encode(activities))
	}))

	activities, err := client.AllActivities(t.Context(), ActivityFilter{Limit: 2})
	require.NoError(t, err)

	require.Len(t, activities, 5)
	assert.Equal(t, int32(3), requests.Load())

	for i, activity := range activities {
		assert.Equal(t, int64(i), activity.ActivityID)
	}
}

func TestAllActivitiesClampsLimit(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, strconv.Itoa(maxActivityLimit), r.URL.Query().Get("limit"))
		fmt.Fprint(w, "[]")
	}))

	activities, err := client.AllActivities(t.Context(), ActivityFilter{Limit: 500})
	require.NoError(t, err)
	assert.Empty(t, activities)
}

func TestGetActivity(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/activity-service/activity/12345678901", r.URL.Path)
		fmt.Fprint(w, activityDetailJSON)
	}))

	activity, err := client.GetActivity(t.Context(), 12345678901)
	require.NoError(t, err)

	assert.Equal(t, int64(12345678901), activity.ActivityID)
	assert.Equal(t, "trail_running", activity.ActivityType.TypeKey)
	assert.Equal(t, 21097.5, activity.Summary.Distance)
	assert.Equal(t, 5400.5, activity.Summary.Duration)
	assert.Equal(t, 5300.25, activity.Summary.MovingDuration)
	assert.Equal(t, 5450.75, activity.Summary.ElapsedDuration)
	assert.Equal(t, 18500, activity.Summary.Steps)
	assert.JSONEq(t, `{"isOriginal": true}`, string(activity.Metadata))

	sport, err := activity.Sport()
	require.NoError(t, err)
	assert.Equal(t, stride.SportTrailRunning, sport)

	converted, err := activity.ToActivity()
	require.NoError(t, err)

	assert.Equal(t, stride.ProviderGarmin, converted.Provider)
	assert.Equal(t, stride.SportTrailRunning, converted.Sport)
	assert.Equal(t, uint32(5450), converted.ElapsedTime)
	assert.Equal(t, uint32(5300), converted.MovingTime)
	assert.Equal(t, uint32(21097), converted.Distance)
	assert.Equal(t, uint16(3), converted.AvgSpeed)
	assert.Equal(t, stride.Optional[uint8]{Value: 155, Valid: true}, converted.AvgHR)
	assert.Equal(t, stride.Optional[uint8]{Value: 182, Valid: true}, converted.MaxHR)
	assert.Equal(t, stride.Optional[uint16]{Value: 640, Valid: true}, converted.ElevationGain)
	assert.Equal(t, stride.Optional[uint16]{Value: 630, Valid: true}, converted.ElevationLoss)
	assert.True(t, converted.StartTime.Equal(time.Date(2026, 8, 31, 22, 1, 18, 0, time.UTC)))
}

func TestGetActivityWorkouts(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/activity-service/activity/42/workouts", r.URL.Path)
		fmt.Fprint(w, activityWorkoutsJSON)
	}))

	workouts, err := client.GetActivityWorkouts(t.Context(), 42)
	require.NoError(t, err)

	require.Len(t, workouts, 1)
	assert.Equal(t, "Threshold 5x1k", workouts[0].WorkoutName)
	assert.Equal(t, "RUNNING", workouts[0].Sport)
	assert.Equal(t, "2022-08-10T09:47:59.031", workouts[0].TimeCreated)
	assert.JSONEq(t, `[{"type": "ExecutableStepDTO"}]`, string(workouts[0].Steps))
}

func TestActivityTypesAreCached(t *testing.T) {
	var requests atomic.Int32

	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, "/activity-service/activity/activityTypes/simple", r.URL.Path)
		fmt.Fprint(w, activityTypesJSON)
	}))

	first, err := client.ActivityTypes(t.Context())
	require.NoError(t, err)
	require.Len(t, first, 2)
	require.NotNil(t, first[1].Parent)
	assert.Equal(t, "running", *first[1].Parent)

	first[0].Key = "mutated"

	second, err := client.ActivityTypes(t.Context())
	require.NoError(t, err)
	assert.Equal(t, int32(1), requests.Load())
	assert.Equal(t, "running", second[0].Key)
}

func TestActivityTypesCacheDisabled(t *testing.T) {
	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, activityTypesJSON)
	}))
	t.Cleanup(server.Close)

	client := NewClient(
		"api-key",
		WithBaseURL(server.URL),
		WithTokenSource(StaticTokenSource(testAccessToken)),
		WithActivityTypesTTL(0),
	)

	_, err := client.ActivityTypes(t.Context())
	require.NoError(t, err)

	_, err = client.ActivityTypes(t.Context())
	require.NoError(t, err)

	assert.Equal(t, int32(2), requests.Load())
}

func TestHTTPErrorOnUnauthorized(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"message": "Authentication is missing or invalid."}`)
	}))

	_, err := client.GetActivity(t.Context(), 1)
	require.Error(t, err)

	var httpErr *HTTPError
	require.ErrorAs(t, err, &httpErr)

	assert.Equal(t, http.StatusUnauthorized, httpErr.StatusCode)
	assert.Equal(t, http.MethodGet, httpErr.Method)
	assert.Contains(t, httpErr.URL, "/activity-service/activity/1")
	assert.Contains(t, httpErr.Body, "Authentication is missing or invalid.")
	assert.Contains(t, httpErr.Error(), "401 Unauthorized")
}

func TestRateLimitError(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"message": "slow down"}`)
	}))

	_, err := client.GetActivity(t.Context(), 1)
	require.Error(t, err)

	assert.True(t, errors.Is(err, stride.ErrRateLimitExceeded))

	var httpErr *HTTPError
	require.ErrorAs(t, err, &httpErr)
	assert.Equal(t, http.StatusTooManyRequests, httpErr.StatusCode)
}

func TestNoContent(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	workouts, err := client.GetActivityWorkouts(t.Context(), 42)
	require.NoError(t, err)
	assert.Nil(t, workouts)
}

func TestGetActivityTimeseries(t *testing.T) {
	activity := &stride.Activity{
		Provider:    stride.ProviderGarmin,
		Sport:       stride.SportRunning,
		StartTime:   time.Date(2026, 8, 31, 22, 1, 18, 0, time.UTC),
		ElapsedTime: 120,
		MovingTime:  118,
		Distance:    1000,
		AvgSpeed:    4,
	}
	timeseries := &stride.ActivityTimeseries{
		StartTime: activity.StartTime,
		Data: []stride.ActivityTimeseriesEntry{
			{
				Offset:    0,
				HeartRate: stride.Optional[uint8]{Value: 120, Valid: true},
				Latitude:  stride.Optional[float64]{Value: 38.7223, Valid: true},
				Longitude: stride.Optional[float64]{Value: -9.1393, Valid: true},
			},
			{
				Offset:    60,
				HeartRate: stride.Optional[uint8]{Value: 150, Valid: true},
				Distance:  stride.Optional[uint32]{Value: 500, Valid: true},
				Latitude:  stride.Optional[float64]{Value: 38.7301, Valid: true},
				Longitude: stride.Optional[float64]{Value: -9.1402, Valid: true},
			},
		},
	}

	fitData, err := stride.CreateFITFileInMemory(activity, timeseries, stride.SportRunning)
	require.NoError(t, err)

	archive := zipFile(t, "1234_ACTIVITY.fit", fitData)

	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/download-service/files/activity/1234", r.URL.Path)
		assert.Equal(t, "application/x-zip-compressed", r.Header.Get("Accept"))

		w.Header().Set("Content-Type", "application/x-zip-compressed")
		w.Write(archive)
	}))

	name, data, err := client.GetActivityFile(t.Context(), 1234)
	require.NoError(t, err)
	assert.Equal(t, "1234_ACTIVITY.fit", name)
	assert.NotEmpty(t, data)

	result, err := client.GetActivityTimeseries(t.Context(), 1234)
	require.NoError(t, err)
	require.Len(t, result.Data, 2)
	assert.Equal(t, 120, int(result.Data[0].HeartRate.Value))
	assert.Equal(t, 60, result.Data[1].Offset)
	assert.Equal(t, 150, int(result.Data[1].HeartRate.Value))
	assert.InDelta(t, 38.7301, result.Data[1].Latitude.Value, 0.0001)
}

func TestGetActivityTimeseriesGPX(t *testing.T) {
	activity := &stride.Activity{
		Provider:    stride.ProviderGarmin,
		Sport:       stride.SportRunning,
		StartTime:   time.Date(2026, 8, 31, 22, 1, 18, 0, time.UTC),
		ElapsedTime: 60,
		Distance:    500,
		AvgSpeed:    4,
	}
	timeseries := &stride.ActivityTimeseries{
		StartTime: activity.StartTime,
		Data: []stride.ActivityTimeseriesEntry{
			{
				Offset:    0,
				HeartRate: stride.Optional[uint8]{Value: 130, Valid: true},
				Latitude:  stride.Optional[float64]{Value: 38.7223, Valid: true},
				Longitude: stride.Optional[float64]{Value: -9.1393, Valid: true},
			},
		},
	}

	gpxData, err := stride.CreateGPXFileInMemory(activity, timeseries)
	require.NoError(t, err)

	archive := zipFile(t, "1234_ACTIVITY.gpx", gpxData)

	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	}))

	result, err := client.GetActivityTimeseries(t.Context(), 1234)
	require.NoError(t, err)
	require.Len(t, result.Data, 1)
	assert.InDelta(t, 38.7223, result.Data[0].Latitude.Value, 0.0001)
}

func TestGetActivityTimeseriesUnsupportedFormat(t *testing.T) {
	archive := zipFile(t, "1234_ACTIVITY.tcx", []byte("tcx"))

	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	}))

	_, err := client.GetActivityTimeseries(t.Context(), 1234)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported activity file format")
}

func TestDownloadActivityEmptyResponse(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	_, err := client.DownloadActivity(t.Context(), 1234)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "was empty")
}

func TestIsEnduranceActivity(t *testing.T) {
	running := ActivitySummary{ActivityType: ActivityType{TypeKey: "running"}}

	endurance, err := running.IsEnduranceActivity()
	require.NoError(t, err)
	assert.True(t, endurance)

	golf := ActivitySummary{ActivityType: ActivityType{TypeKey: "golf"}}

	_, err = golf.IsEnduranceActivity()
	require.Error(t, err)

	detail := ActivityDetail{ActivityType: ActivityType{TypeKey: "lap_swimming"}}

	endurance, err = detail.IsEnduranceActivity()
	require.NoError(t, err)
	assert.True(t, endurance)
}

func TestGetActivityFilePrefersFIT(t *testing.T) {
	name, data, err := unzipActivityFile(zipFile(t,
		"activity.gpx", []byte("<gpx/>"),
		"activity.fit", []byte("fit"),
	))
	require.NoError(t, err)
	assert.Equal(t, "activity.fit", name)
	assert.Equal(t, []byte("fit"), data)
}

func TestGetActivityFileFallsBackToFirstEntry(t *testing.T) {
	name, data, err := unzipActivityFile(zipFile(t, "activity.tcx", []byte("tcx")))
	require.NoError(t, err)
	assert.Equal(t, "activity.tcx", name)
	assert.Equal(t, []byte("tcx"), data)
}

func TestGetActivityFileEmptyArchive(t *testing.T) {
	_, _, err := unzipActivityFile(zipFile(t))
	require.Error(t, err)
}

func TestUnsupportedSportType(t *testing.T) {
	summary := ActivitySummary{ActivityType: ActivityType{TypeKey: "golf"}}

	_, err := summary.Sport()
	require.Error(t, err)
	assert.True(t, errors.Is(err, stride.ErrUnsupportedSportType))

	converted, err := summary.ToActivity()
	assert.Nil(t, converted)
	require.Error(t, err)
}

func TestSportMapping(t *testing.T) {
	testCases := map[string]stride.Sport{
		"running":                 stride.SportRunning,
		"treadmill_running":       stride.SportRunning,
		"trail_running":           stride.SportTrailRunning,
		"ultra_run":               stride.SportTrailRunning,
		"road_biking":             stride.SportCycling,
		"mountain_biking":         stride.SportCycling,
		"gravel_cycling":          stride.SportGravelCycling,
		"hiking":                  stride.SportHiking,
		"walking":                 stride.SportHiking,
		"lap_swimming":            stride.SportSwimming,
		"open_water_swimming":     stride.SportSwimming,
		"kayaking":                stride.SportKayaking,
		"stand_up_paddleboarding": stride.SportKayaking,
		"surfing":                 stride.SportSurfing,
		"rock_climbing":           stride.SportRockClimbing,
		"bouldering":              stride.SportRockClimbing,
		"elliptical":              stride.SportElliptical,
		"stair_climbing":          stride.SportStairStepper,
		"inline_skating":          stride.SportInlineSkating,
	}

	for key, expected := range testCases {
		t.Run(key, func(t *testing.T) {
			sport, err := sportFromTypeKey(key)
			require.NoError(t, err)
			assert.Equal(t, expected, sport)
		})
	}
}

func TestActivitySummaryToActivitySkipsZeroOptionals(t *testing.T) {
	summary := ActivitySummary{
		StartTimeGMT: GarminGMTDateTime(time.Date(2026, 8, 31, 22, 1, 18, 0, time.UTC)),
		ActivityType: ActivityType{TypeKey: "running"},
		Distance:     5000,
	}

	converted, err := summary.ToActivity()
	require.NoError(t, err)

	assert.False(t, converted.AvgHR.Valid)
	assert.False(t, converted.MaxHR.Valid)
	assert.False(t, converted.ElevationGain.Valid)
	assert.False(t, converted.ElevationLoss.Valid)
}

func zipFile(t *testing.T, entries ...any) []byte {
	t.Helper()

	buf := new(bytes.Buffer)
	writer := zip.NewWriter(buf)

	for i := 0; i < len(entries); i += 2 {
		name, ok := entries[i].(string)
		require.True(t, ok)

		content, ok := entries[i+1].([]byte)
		require.True(t, ok)

		file, err := writer.Create(name)
		require.NoError(t, err)

		_, err = file.Write(content)
		require.NoError(t, err)
	}

	require.NoError(t, writer.Close())

	return buf.Bytes()
}
