package garmin

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActivityUUIDUnmarshal(t *testing.T) {
	testCases := map[string]ActivityUUID{
		`"5b4a1f7e-0f5a-4f59-9a4a-1e4d6c1e2a3b"`:           "5b4a1f7e-0f5a-4f59-9a4a-1e4d6c1e2a3b",
		`{"uuid": "5b4a1f7e-0f5a-4f59-9a4a-1e4d6c1e2a3b"}`: "5b4a1f7e-0f5a-4f59-9a4a-1e4d6c1e2a3b",
		`{"uuid": ""}`: "",
		`{}`:           "",
		`""`:           "",
		`null`:         "",
	}

	for input, expected := range testCases {
		t.Run(input, func(t *testing.T) {
			var value ActivityUUID
			require.NoError(t, json.Unmarshal([]byte(input), &value))
			assert.Equal(t, expected, value)
		})
	}
}

func TestActivityUUIDUnmarshalInvalid(t *testing.T) {
	var value ActivityUUID
	require.Error(t, json.Unmarshal([]byte(`42`), &value))
}

func TestActivityDetailLastUpdateDate(t *testing.T) {
	expected := time.Date(2022, 8, 10, 9, 47, 59, 31000000, time.UTC)

	testCases := map[string]struct {
		metadata json.RawMessage
		expected time.Time
		ok       bool
	}{
		"with last update date": {
			metadata: json.RawMessage(`{"lastUpdateDate":"2022-08-10T09:47:59.031"}`),
			expected: expected,
			ok:       true,
		},
		"missing last update date": {
			metadata: json.RawMessage(`{"isOriginal":true}`),
		},
		"null last update date": {
			metadata: json.RawMessage(`{"lastUpdateDate":null}`),
		},
		"null metadata": {
			metadata: json.RawMessage(`null`),
		},
		"empty metadata": {},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			detail := ActivityDetail{Metadata: testCase.metadata}

			actual, ok, err := detail.LastUpdateDate()
			require.NoError(t, err)
			assert.Equal(t, testCase.ok, ok)
			assert.True(t, testCase.expected.Equal(actual))
		})
	}
}

func TestActivityDetailLastUpdateDateInvalid(t *testing.T) {
	detail := ActivityDetail{Metadata: json.RawMessage(`{"lastUpdateDate":"invalid"}`)}

	_, _, err := detail.LastUpdateDate()
	require.Error(t, err)
}
