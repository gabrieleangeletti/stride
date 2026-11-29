package garmin

import (
	"encoding/json"
	"testing"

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
