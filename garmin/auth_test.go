package garmin

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeJWT(t *testing.T, expiresAt time.Time) string {
	t.Helper()

	payload, err := json.Marshal(map[string]any{
		"exp": expiresAt.Unix(),
		"iat": time.Now().Unix(),
	})
	require.NoError(t, err)

	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body := base64.RawURLEncoding.EncodeToString(payload)

	return fmt.Sprintf("%s.%s.%s", header, body, "signature")
}

func newTestAuth(t *testing.T, handler http.Handler, cachePath string) *Auth {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	auth := NewAuth(
		"api-key",
		WithAuthHTTPClient(server.Client()),
		WithAuthCachePath(cachePath),
	)
	auth.baseURL = server.URL

	return auth
}

func TestObtainToken(t *testing.T) {
	expiresAt := time.Now().Add(24 * time.Hour).Truncate(time.Second)
	accessToken := makeJWT(t, expiresAt)
	cachePath := filepath.Join(t.TempDir(), "nested", "auth.json")

	auth := newTestAuth(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, tokenPath, r.URL.Path)
		assert.Equal(t, "ApiKey api-key", r.Header.Get("Authorization"))

		fmt.Fprint(w, accessToken+"\n")
	}), cachePath)

	token, err := auth.ObtainToken(t.Context())
	require.NoError(t, err)

	assert.Equal(t, accessToken, token.AccessToken)
	assert.True(t, token.ExpiresAt.Equal(expiresAt))

	info, err := os.Stat(cachePath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	var cached tokenCache
	data, err := os.ReadFile(cachePath)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &cached))

	assert.Equal(t, accessToken, cached.AccessToken)
	assert.Equal(t, auth.fingerprint(), cached.Fingerprint)
	assert.Equal(t, float64(expiresAt.Unix()), cached.ExpiresAt)
}

func TestTokenReusesCache(t *testing.T) {
	var requests atomic.Int32
	accessToken := makeJWT(t, time.Now().Add(12*time.Hour))

	auth := newTestAuth(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, accessToken)
	}), filepath.Join(t.TempDir(), "auth.json"))

	first, err := auth.Token(t.Context())
	require.NoError(t, err)
	assert.Equal(t, accessToken, first)

	second, err := auth.Token(t.Context())
	require.NoError(t, err)
	assert.Equal(t, accessToken, second)
	assert.Equal(t, int32(1), requests.Load())

	fresh := NewAuth("api-key", WithAuthCachePath(auth.cachePath))
	fresh.baseURL = auth.baseURL

	third, err := fresh.Token(t.Context())
	require.NoError(t, err)
	assert.Equal(t, accessToken, third)
	assert.Equal(t, int32(1), requests.Load())
}

func TestTokenRefreshesInsideRefreshWindow(t *testing.T) {
	var requests atomic.Int32
	accessToken := makeJWT(t, time.Now().Add(30*time.Minute))

	auth := newTestAuth(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, accessToken)
	}), filepath.Join(t.TempDir(), "auth.json"))

	_, err := auth.Token(t.Context())
	require.NoError(t, err)

	_, err = auth.Token(t.Context())
	require.NoError(t, err)

	assert.Equal(t, int32(2), requests.Load())
}

func TestTokenIgnoresCacheFromOtherKey(t *testing.T) {
	var requests atomic.Int32
	cachePath := filepath.Join(t.TempDir(), "auth.json")
	accessToken := makeJWT(t, time.Now().Add(12*time.Hour))

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, accessToken)
	})

	first := newTestAuth(t, handler, cachePath)
	_, err := first.Token(t.Context())
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(cachePath, []byte(`{"fingerprint":"other","access_token":"stale","expires_at":4102444800}`), 0o600))

	second := newTestAuth(t, handler, cachePath)
	token, err := second.Token(t.Context())
	require.NoError(t, err)

	assert.Equal(t, accessToken, token)
	assert.Equal(t, int32(2), requests.Load())
}

func TestTokenIgnoresInvalidCache(t *testing.T) {
	var requests atomic.Int32
	cachePath := filepath.Join(t.TempDir(), "auth.json")
	accessToken := makeJWT(t, time.Now().Add(12*time.Hour))

	require.NoError(t, os.WriteFile(cachePath, []byte("not json"), 0o600))

	auth := newTestAuth(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, accessToken)
	}), cachePath)

	token, err := auth.Token(t.Context())
	require.NoError(t, err)

	assert.Equal(t, accessToken, token)
	assert.Equal(t, int32(1), requests.Load())
}

func TestObtainTokenError(t *testing.T) {
	auth := newTestAuth(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"message": "invalid api key"}`)
	}), filepath.Join(t.TempDir(), "auth.json"))

	_, err := auth.ObtainToken(t.Context())
	require.Error(t, err)

	var httpErr *HTTPError
	require.ErrorAs(t, err, &httpErr)
	assert.Equal(t, http.StatusUnauthorized, httpErr.StatusCode)
	assert.Contains(t, httpErr.Body, "invalid api key")
}

func TestObtainTokenRejectsEmptyBody(t *testing.T) {
	auth := newTestAuth(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "  \n")
	}), filepath.Join(t.TempDir(), "auth.json"))

	_, err := auth.ObtainToken(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty access token")
}

func TestObtainTokenRejectsNonJWT(t *testing.T) {
	auth := newTestAuth(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "not-a-jwt")
	}), filepath.Join(t.TempDir(), "auth.json"))

	_, err := auth.ObtainToken(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not return a JWT")
}

func TestJWTExpirationWithoutExpClaim(t *testing.T) {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"iat":123}`))

	_, err := jwtExpiration("header." + payload + ".signature")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no exp claim")
}

func TestStaticTokenSource(t *testing.T) {
	token, err := StaticTokenSource("abc").Token(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "abc", token)
}

func TestClientUsesAuthTokenSource(t *testing.T) {
	var receivedAuth string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tokenPath {
			fmt.Fprint(w, makeJWT(t, time.Now().Add(12*time.Hour)))
			return
		}

		receivedAuth = r.Header.Get("Authorization")
		fmt.Fprint(w, "[]")
	}))
	t.Cleanup(server.Close)

	client := NewClient(
		"api-key",
		WithBaseURL(server.URL),
		WithHTTPClient(server.Client()),
		WithTokenCachePath(filepath.Join(t.TempDir(), "auth.json")),
	)

	_, err := client.SearchActivities(t.Context(), ActivityFilter{})
	require.NoError(t, err)
	assert.Contains(t, receivedAuth, "Bearer ")
}
