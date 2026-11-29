package garmin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gabrieleangeletti/stride"
)

const (
	maxActivityLimit        = 99
	defaultActivityLimit    = 99
	defaultActivityTypesTTL = 48 * time.Hour
	activityTypesPath       = "/activity-service/activity/activityTypes/simple"
	searchActivitiesPath    = "/activitylist-service/activities/search/activities"
)

type Client struct {
	baseURL          string
	httpClient       *http.Client
	tokenSource      TokenSource
	tokenCachePath   string
	activityTypesTTL time.Duration

	activityTypesMu        sync.Mutex
	activityTypes          []SimpleActivityType
	activityTypesExpiresAt time.Time
}

type Option func(*Client)

func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		c.baseURL = strings.TrimSuffix(baseURL, "/")
	}
}

func WithHTTPClient(client *http.Client) Option {
	return func(c *Client) {
		c.httpClient = client
	}
}

func WithTokenSource(source TokenSource) Option {
	return func(c *Client) {
		c.tokenSource = source
	}
}

func WithTokenCachePath(path string) Option {
	return func(c *Client) {
		c.tokenCachePath = path
	}
}

func WithActivityTypesTTL(ttl time.Duration) Option {
	return func(c *Client) {
		c.activityTypesTTL = ttl
	}
}

func NewClient(apiKey string, opts ...Option) *Client {
	c := &Client{
		baseURL:          defaultBaseURL,
		httpClient:       &http.Client{Timeout: defaultTimeout},
		activityTypesTTL: defaultActivityTypesTTL,
	}

	for _, opt := range opts {
		opt(c)
	}

	if c.tokenSource == nil {
		auth := NewAuth(apiKey, WithAuthHTTPClient(c.httpClient))
		auth.baseURL = c.baseURL

		if c.tokenCachePath != "" {
			auth.cachePath = c.tokenCachePath
		}

		c.tokenSource = auth
	}

	return c
}

func (c *Client) ActivityTypes(ctx context.Context) ([]SimpleActivityType, error) {
	if types, ok := c.cachedActivityTypes(); ok {
		return types, nil
	}

	var types []SimpleActivityType
	if err := c.get(ctx, activityTypesPath, nil, &types); err != nil {
		return nil, err
	}

	c.storeActivityTypes(types)

	return types, nil
}

func (c *Client) SearchActivities(ctx context.Context, filter ActivityFilter) ([]ActivitySummary, error) {
	var activities []ActivitySummary
	if err := c.get(ctx, searchActivitiesPath, filter.values(), &activities); err != nil {
		return nil, err
	}

	return activities, nil
}

func (c *Client) AllActivities(ctx context.Context, filter ActivityFilter) ([]ActivitySummary, error) {
	limit := filter.effectiveLimit()
	filter.Limit = limit

	all := []ActivitySummary{}

	for {
		page, err := c.SearchActivities(ctx, filter)
		if err != nil {
			return nil, err
		}

		all = append(all, page...)

		if len(page) < limit {
			return all, nil
		}

		filter.Start += limit
	}
}

func (c *Client) GetActivity(ctx context.Context, id int64) (*ActivityDetail, error) {
	var activity ActivityDetail
	if err := c.get(ctx, fmt.Sprintf("/activity-service/activity/%d", id), nil, &activity); err != nil {
		return nil, err
	}

	return &activity, nil
}

func (c *Client) GetActivityWorkouts(ctx context.Context, id int64) ([]ActivityWorkout, error) {
	var workouts []ActivityWorkout
	if err := c.get(ctx, fmt.Sprintf("/activity-service/activity/%d/workouts", id), nil, &workouts); err != nil {
		return nil, err
	}

	return workouts, nil
}

func (c *Client) DownloadActivity(ctx context.Context, id int64) ([]byte, error) {
	data, err := c.do(ctx, fmt.Sprintf("/download-service/files/activity/%d", id), nil, "application/x-zip-compressed")
	if err != nil {
		return nil, err
	}

	if len(data) == 0 {
		return nil, errors.New("garmin: activity file response was empty")
	}

	return data, nil
}

func (c *Client) GetActivityFile(ctx context.Context, id int64) (string, []byte, error) {
	data, err := c.DownloadActivity(ctx, id)
	if err != nil {
		return "", nil, err
	}

	return unzipActivityFile(data)
}

func (c *Client) GetActivityTimeseries(ctx context.Context, id int64) (*stride.ActivityTimeseries, error) {
	name, data, err := c.GetActivityFile(ctx, id)
	if err != nil {
		return nil, err
	}

	switch strings.ToLower(filepath.Ext(name)) {
	case ".fit":
		return stride.FITFileToActivityTimeseries(data)

	case ".gpx":
		_, timeseries, err := stride.ParseGPXFileFromMemory(data)
		return timeseries, err

	default:
		return nil, fmt.Errorf("garmin: unsupported activity file format: %s", name)
	}
}

func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	data, err := c.do(ctx, path, params, "application/json")
	if err != nil {
		return err
	}

	if data == nil || out == nil {
		return nil
	}

	return json.Unmarshal(data, out)
}

func (c *Client) do(ctx context.Context, path string, params url.Values, accept string) ([]byte, error) {
	u, err := url.Parse(c.baseURL + path)
	if err != nil {
		return nil, err
	}

	if len(params) > 0 {
		u.RawQuery = params.Encode()
	}

	token, err := c.tokenSource.Token(ctx)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", accept)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, fmt.Errorf("%w: %w", stride.ErrRateLimitExceeded, &HTTPError{
			StatusCode: resp.StatusCode,
			Method:     http.MethodGet,
			URL:        u.String(),
			Body:       string(body),
		})
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, &HTTPError{
			StatusCode: resp.StatusCode,
			Method:     http.MethodGet,
			URL:        u.String(),
			Body:       string(body),
		}
	}

	return io.ReadAll(resp.Body)
}

func (c *Client) cachedActivityTypes() ([]SimpleActivityType, bool) {
	c.activityTypesMu.Lock()
	defer c.activityTypesMu.Unlock()

	if c.activityTypes == nil || !time.Now().Before(c.activityTypesExpiresAt) {
		return nil, false
	}

	types := make([]SimpleActivityType, len(c.activityTypes))
	copy(types, c.activityTypes)

	return types, true
}

func (c *Client) storeActivityTypes(types []SimpleActivityType) {
	if c.activityTypesTTL <= 0 {
		return
	}

	c.activityTypesMu.Lock()
	defer c.activityTypesMu.Unlock()

	cached := make([]SimpleActivityType, len(types))
	copy(cached, types)

	c.activityTypes = cached
	c.activityTypesExpiresAt = time.Now().Add(c.activityTypesTTL)
}

func unzipActivityFile(data []byte) (string, []byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", nil, fmt.Errorf("garmin: read activity archive: %w", err)
	}

	var fit, gpx, first *zip.File

	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}

		if first == nil {
			first = file
		}

		switch strings.ToLower(filepath.Ext(file.Name)) {
		case ".fit":
			if fit == nil {
				fit = file
			}
		case ".gpx":
			if gpx == nil {
				gpx = file
			}
		}
	}

	file := fit
	if file == nil {
		file = gpx
	}

	if file == nil {
		file = first
	}

	if file == nil {
		return "", nil, errors.New("garmin: activity archive contains no files")
	}

	rc, err := file.Open()
	if err != nil {
		return "", nil, err
	}
	defer rc.Close()

	content, err := io.ReadAll(rc)
	if err != nil {
		return "", nil, err
	}

	return file.Name, content, nil
}

type ActivityFilter struct {
	Start                   int
	Limit                   int
	StartDate               *time.Time
	EndDate                 *time.Time
	ActivityType            string
	ActivitySubType         string
	EventType               string
	Search                  string
	SortBy                  string
	SortOrder               string
	ExcludeChildren         *bool
	Favorite                *int
	MinDistance             *int64
	MaxDistance             *int64
	MinDuration             *int64
	MaxDuration             *int64
	MinElapsedDuration      *int64
	MaxElapsedDuration      *int64
	MinElevation            *int64
	MaxElevation            *int64
	UpperLatitude           *float64
	RightLongitude          *float64
	LowerLatitude           *float64
	LeftLongitude           *float64
	RequiredField           []string
	ExcludedActivitySubType []string
}

func (f ActivityFilter) effectiveLimit() int {
	if f.Limit <= 0 {
		return defaultActivityLimit
	}

	if f.Limit > maxActivityLimit {
		return maxActivityLimit
	}

	return f.Limit
}

func (f ActivityFilter) values() url.Values {
	params := url.Values{}
	params.Set("start", strconv.Itoa(f.Start))
	params.Set("limit", strconv.Itoa(f.effectiveLimit()))

	if f.StartDate != nil {
		params.Set("startDate", formatDate(*f.StartDate))
	}

	if f.EndDate != nil {
		params.Set("endDate", formatDate(*f.EndDate))
	}

	if f.ActivityType != "" {
		params.Set("activityType", f.ActivityType)
	}

	if f.ActivitySubType != "" {
		params.Set("activitySubType", f.ActivitySubType)
	}

	if f.EventType != "" {
		params.Set("eventType", f.EventType)
	}

	if f.Search != "" {
		params.Set("search", f.Search)
	}

	if f.SortBy != "" {
		params.Set("sortBy", f.SortBy)
	}

	if f.SortOrder != "" {
		params.Set("sortOrder", f.SortOrder)
	}

	if f.ExcludeChildren != nil {
		params.Set("excludeChildren", strconv.FormatBool(*f.ExcludeChildren))
	}

	if f.Favorite != nil {
		params.Set("favorite", strconv.Itoa(*f.Favorite))
	}

	if f.MinDistance != nil {
		params.Set("minDistance", strconv.FormatInt(*f.MinDistance, 10))
	}

	if f.MaxDistance != nil {
		params.Set("maxDistance", strconv.FormatInt(*f.MaxDistance, 10))
	}

	if f.MinDuration != nil {
		params.Set("minDuration", strconv.FormatInt(*f.MinDuration, 10))
	}

	if f.MaxDuration != nil {
		params.Set("maxDuration", strconv.FormatInt(*f.MaxDuration, 10))
	}

	if f.MinElapsedDuration != nil {
		params.Set("minElapsedDuration", strconv.FormatInt(*f.MinElapsedDuration, 10))
	}

	if f.MaxElapsedDuration != nil {
		params.Set("maxElapsedDuration", strconv.FormatInt(*f.MaxElapsedDuration, 10))
	}

	if f.MinElevation != nil {
		params.Set("minElevation", strconv.FormatInt(*f.MinElevation, 10))
	}

	if f.MaxElevation != nil {
		params.Set("maxElevation", strconv.FormatInt(*f.MaxElevation, 10))
	}

	if f.UpperLatitude != nil {
		params.Set("upperLatitude", strconv.FormatFloat(*f.UpperLatitude, 'f', -1, 64))
	}

	if f.RightLongitude != nil {
		params.Set("rightLongitude", strconv.FormatFloat(*f.RightLongitude, 'f', -1, 64))
	}

	if f.LowerLatitude != nil {
		params.Set("lowerLatitude", strconv.FormatFloat(*f.LowerLatitude, 'f', -1, 64))
	}

	if f.LeftLongitude != nil {
		params.Set("leftLongitude", strconv.FormatFloat(*f.LeftLongitude, 'f', -1, 64))
	}

	for _, field := range f.RequiredField {
		params.Add("requiredField", field)
	}

	for _, subType := range f.ExcludedActivitySubType {
		params.Add("excludedActivitySubType", subType)
	}

	return params
}
