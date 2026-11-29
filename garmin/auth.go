package garmin

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultBaseURL        = "https://personal.connectapi.garmin.com"
	tokenPath             = "/personalapitoken-service/personal-api/personal-api-key/token"
	defaultTimeout        = 30 * time.Second
	tokenRefreshWindow    = time.Hour
	defaultTokenCachePath = ".stride/garmin/auth.json"
	maxErrorBody          = 64 << 10
)

type Token struct {
	AccessToken string
	ExpiresAt   time.Time
}

type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

type staticTokenSource string

func StaticTokenSource(token string) TokenSource {
	return staticTokenSource(token)
}

func (s staticTokenSource) Token(context.Context) (string, error) {
	return string(s), nil
}

type Auth struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
	cachePath  string
}

type AuthOption func(*Auth)

func WithAuthHTTPClient(client *http.Client) AuthOption {
	return func(a *Auth) {
		a.httpClient = client
	}
}

func WithAuthCachePath(path string) AuthOption {
	return func(a *Auth) {
		a.cachePath = path
	}
}

func NewAuth(apiKey string, opts ...AuthOption) *Auth {
	a := &Auth{
		apiKey:     apiKey,
		baseURL:    defaultBaseURL,
		httpClient: &http.Client{Timeout: defaultTimeout},
		cachePath:  defaultCachePath(),
	}

	for _, opt := range opts {
		opt(a)
	}

	return a
}

func (a *Auth) ObtainToken(ctx context.Context) (*Token, error) {
	u := a.baseURL + tokenPath

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "*/*")
	req.Header.Set("Authorization", "ApiKey "+a.apiKey)

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, &HTTPError{
			StatusCode: resp.StatusCode,
			Method:     http.MethodPost,
			URL:        u,
			Body:       string(body),
		}
	}

	accessToken := strings.TrimSpace(string(body))
	if accessToken == "" {
		return nil, errors.New("garmin: token endpoint returned an empty access token")
	}

	expiresAt, err := jwtExpiration(accessToken)
	if err != nil {
		return nil, err
	}

	token := &Token{AccessToken: accessToken, ExpiresAt: expiresAt}

	a.writeCachedToken(token)

	return token, nil
}

func (a *Auth) Token(ctx context.Context) (string, error) {
	if cached, ok := a.readCachedToken(); ok && time.Until(cached.ExpiresAt) > tokenRefreshWindow {
		return cached.AccessToken, nil
	}

	token, err := a.ObtainToken(ctx)
	if err != nil {
		return "", err
	}

	return token.AccessToken, nil
}

type tokenCache struct {
	Fingerprint string  `json:"fingerprint"`
	AccessToken string  `json:"access_token"`
	ExpiresAt   float64 `json:"expires_at"`
}

func (a *Auth) fingerprint() string {
	sum := sha256.Sum256([]byte(a.baseURL + "\x00" + a.apiKey))

	return hex.EncodeToString(sum[:])
}

func (a *Auth) readCachedToken() (*Token, bool) {
	if a.cachePath == "" {
		return nil, false
	}

	data, err := os.ReadFile(a.cachePath)
	if err != nil {
		return nil, false
	}

	var cached tokenCache
	if err := json.Unmarshal(data, &cached); err != nil {
		return nil, false
	}

	if cached.Fingerprint != a.fingerprint() {
		return nil, false
	}

	if cached.AccessToken == "" || cached.ExpiresAt == 0 {
		return nil, false
	}

	return &Token{
		AccessToken: cached.AccessToken,
		ExpiresAt:   time.Unix(int64(cached.ExpiresAt), 0).UTC(),
	}, true
}

func (a *Auth) writeCachedToken(token *Token) {
	if a.cachePath == "" {
		return
	}

	dir := filepath.Dir(a.cachePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}

	data, err := json.Marshal(tokenCache{
		Fingerprint: a.fingerprint(),
		AccessToken: token.AccessToken,
		ExpiresAt:   float64(token.ExpiresAt.Unix()),
	})
	if err != nil {
		return
	}

	tmp, err := os.CreateTemp(dir, ".auth-*.json")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return
	}

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return
	}

	if err := tmp.Close(); err != nil {
		return
	}

	os.Rename(tmp.Name(), a.cachePath)
}

func jwtExpiration(accessToken string) (time.Time, error) {
	parts := strings.Split(accessToken, ".")
	if len(parts) < 2 {
		return time.Time{}, errors.New("garmin: token endpoint did not return a JWT")
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, fmt.Errorf("garmin: decode token payload: %w", err)
	}

	var claims struct {
		Exp float64 `json:"exp"`
	}

	if err := json.Unmarshal(payload, &claims); err != nil {
		return time.Time{}, fmt.Errorf("garmin: decode token claims: %w", err)
	}

	if claims.Exp == 0 {
		return time.Time{}, errors.New("garmin: token has no exp claim")
	}

	return time.Unix(int64(claims.Exp), 0).UTC(), nil
}

func defaultCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return filepath.Join(home, defaultTokenCachePath)
}
