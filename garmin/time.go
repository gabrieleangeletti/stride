package garmin

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	dateLayout     = "2006-01-02"
	dateTimeLayout = "2006-01-02 15:04:05"
)

func formatDate(t time.Time) string {
	return t.Format(dateLayout)
}

// GarminGMTDateTime is a timestamp expressed in GMT without an offset suffix.
type GarminGMTDateTime time.Time

func (t GarminGMTDateTime) Time() time.Time {
	return time.Time(t)
}

func (t *GarminGMTDateTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)

	if s == "" || s == "null" {
		*t = GarminGMTDateTime(time.Time{})
		return nil
	}

	parsed, err := time.ParseInLocation(dateTimeLayout, s, time.UTC)
	if err != nil {
		return err
	}

	*t = GarminGMTDateTime(parsed)
	return nil
}

func (t GarminGMTDateTime) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Time(t).Format(dateTimeLayout))
}

// GarminLocalDateTime is a wall-clock timestamp without a timezone.
// Time reports the value as if it were in UTC, since the actual offset is unknown.
type GarminLocalDateTime time.Time

func (t GarminLocalDateTime) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Time(t).Format(dateTimeLayout))
}

func (t GarminLocalDateTime) Time() time.Time {
	return time.Time(t)
}

func (t *GarminLocalDateTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)

	if s == "" || s == "null" {
		*t = GarminLocalDateTime(time.Time{})
		return nil
	}

	parsed, err := time.ParseInLocation(dateTimeLayout, s, time.UTC)
	if err != nil {
		return err
	}

	*t = GarminLocalDateTime(parsed)
	return nil
}
