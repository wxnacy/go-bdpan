package bdpan

import (
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestRefreshAccessTokenSuccess 验证刷新成功时解析 token 与轮换后的 refresh_token。
func TestRefreshAccessTokenSuccess(t *testing.T) {
	setTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/oauth/2.0/token", r.URL.Path)
		q := r.URL.Query()
		require.Equal(t, "refresh_token", q.Get("grant_type"))
		require.Equal(t, "old-refresh", q.Get("refresh_token"))
		require.Equal(t, "app-key", q.Get("client_id"))
		require.Equal(t, "secret-key", q.Get("client_secret"))
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		_, _ = io.WriteString(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":2592000}`)
	})

	res, err := RefreshAccessToken("app-key", "secret-key", "old-refresh")
	require.NoError(t, err)
	require.Equal(t, "new-access", res.AccessToken)
	require.Equal(t, "new-refresh", res.RefreshToken)
	require.Equal(t, 2592000, res.ExpiresIn)
}

// TestRefreshAccessTokenInvalidGrant 验证 invalid_grant/invalid_request 统一分类。
func TestRefreshAccessTokenInvalidGrant(t *testing.T) {
	setTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_request","error_description":"invalid refresh token, app not match"}`)
	})

	_, err := RefreshAccessToken("app-key", "secret-key", "bad-refresh")
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrRefreshTokenInvalid), "应分类为 ErrRefreshTokenInvalid，实际: %v", err)
	require.Contains(t, err.Error(), "invalid refresh token")
}

// TestRefreshAccessTokenExpiredToken 验证服务端返回 expired_token 时同样要求重新登录。
func TestRefreshAccessTokenExpiredToken(t *testing.T) {
	setTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"expired_token","error_description":"refresh token has been used"}`)
	})

	_, err := RefreshAccessToken("app-key", "secret-key", "used-refresh")
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrRefreshTokenInvalid), "应分类为 ErrRefreshTokenInvalid，实际: %v", err)
}

// TestRefreshAccessTokenServerError 验证 5xx 不误判为 refresh_token 失效。
func TestRefreshAccessTokenServerError(t *testing.T) {
	setTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"server_error"}`)
	})

	_, err := RefreshAccessToken("app-key", "secret-key", "refresh")
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrRefreshTokenInvalid))
}

// TestRefreshAccessTokenTimeout 验证超时返回网络错误而非 invalid_grant。
func TestRefreshAccessTokenTimeout(t *testing.T) {
	setTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, `{"access_token":"late"}`)
	})
	SetHTTPTimeout(20 * time.Millisecond)
	t.Cleanup(func() { SetHTTPTimeout(0) })

	_, err := RefreshAccessToken("app-key", "secret-key", "refresh")
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrRefreshTokenInvalid))
}
