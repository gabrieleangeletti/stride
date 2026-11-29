package garmin

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGarminGMTDateTimeUnmarshal(t *testing.T) {
	testCases := map[string]string{
		`"2026-08-31 22:01:18"`: "2026-08-31T22:01:18Z",
		`""`:                    "0001-01-01T00:00:00Z",
		`null`:                  "0001-01-01T00:00:00Z",
	}

	for input, expected := range testCases {
		t.Run(input, func(t *testing.T) {
			var value GarminGMTDateTime
			require.NoError(t, json.Unmarshal([]byte(input), &value))
			assert.True(t, value.Time().Equal(mustParseTime(t, expected)))
		})
	}
}

func TestGarminGMTDateTimeUnmarshalISO(t *testing.T) {
	testCases := map[string]string{
		`"2026-06-28T20:10:44.0"`:      "2026-06-28T20:10:44Z",
		`"2026-06-28T20:10:44"`:        "2026-06-28T20:10:44Z",
		`"2026-06-28T20:10:44.123456"`: "2026-06-28T20:10:44.123456Z",
		`"2026-06-28T20:10:44Z"`:       "2026-06-28T20:10:44Z",
		`"2026-06-28T22:10:44+02:00"`:  "2026-06-28T20:10:44Z",
	}

	for input, expected := range testCases {
		t.Run(input, func(t *testing.T) {
			var value GarminGMTDateTime
			require.NoError(t, json.Unmarshal([]byte(input), &value))
			assert.True(t, value.Time().Equal(mustParseTime(t, expected)))
		})
	}
}

func TestGarminGMTDateTimeUnmarshalInvalid(t *testing.T) {
	var value GarminGMTDateTime
	require.Error(t, json.Unmarshal([]byte(`"nope"`), &value))
}

func TestGarminLocalDateTimeRoundTrip(t *testing.T) {
	var value GarminLocalDateTime
	require.NoError(t, json.Unmarshal([]byte(`"2026-08-31 17:01:18"`), &value))

	assert.True(t, value.Time().Equal(mustParseTime(t, "2026-08-31T17:01:18Z")))

	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	assert.Equal(t, `"2026-08-31 17:01:18"`, string(encoded))
}

func TestGarminLocalDateTimeUnmarshalISO(t *testing.T) {
	testCases := map[string]string{
		`"2026-06-28T20:10:44.0"`:     "2026-06-28T20:10:44Z",
		`"2026-06-28T20:10:44"`:       "2026-06-28T20:10:44Z",
		`"2026-06-28T20:10:44Z"`:      "2026-06-28T20:10:44Z",
		`"2026-06-28T22:10:44+02:00"`: "2026-06-28T22:10:44Z",
	}

	for input, expected := range testCases {
		t.Run(input, func(t *testing.T) {
			var value GarminLocalDateTime
			require.NoError(t, json.Unmarshal([]byte(input), &value))
			assert.True(t, value.Time().Equal(mustParseTime(t, expected)))
		})
	}
}

func TestGarminLocalDateTimeUnmarshalInvalid(t *testing.T) {
	var value GarminLocalDateTime
	require.Error(t, json.Unmarshal([]byte(`"nope"`), &value))
}

func mustParseTime(t *testing.T, value string) time.Time {
	t.Helper()

	parsed, err := time.Parse(time.RFC3339, value)
	require.NoError(t, err)

	return parsed
}
