package bdpan

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
)

var (
	authHookMu   sync.RWMutex
	authHookFunc func(oldToken string) (newToken string, err error)
)

// SetAuthRefreshHook 注册 access_token 失效时的刷新回调。
//
// 请求层识别到 errno=-6 时会调用 hook(oldToken)；hook 返回新 token 后，
// 请求会带新 token 自动重试一次。hook 为空或返回错误时保持原响应，
// 由上层按鉴权失败处理。传 nil 取消注册。
func SetAuthRefreshHook(fn func(oldToken string) (string, error)) {
	authHookMu.Lock()
	authHookFunc = fn
	authHookMu.Unlock()
}

func getAuthRefreshHook() func(string) (string, error) {
	authHookMu.RLock()
	defer authHookMu.RUnlock()
	return authHookFunc
}

// authRetryTransport 在 HTTP 层处理 errno=-6：刷新 token 后重放一次原请求。
//
// 只能重放可重建 body 的请求（GET 或 http.NewRequest 基于 bytes.Buffer 的 POST）；
// 流式上传分片没有 GetBody，保持原响应，由上传器自己的 token provider 处理。
type authRetryTransport struct {
	base http.RoundTripper
}

func newAuthRetryTransport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &authRetryTransport{base: base}
}

func (t *authRetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil || resp == nil {
		return resp, err
	}
	if isOAuthTokenPath(req.URL.Path) || !isAuthErrnoResponse(resp) {
		return resp, nil
	}

	oldToken := req.URL.Query().Get("access_token")
	if oldToken == "" {
		return resp, nil
	}
	hook := getAuthRefreshHook()
	if hook == nil {
		return resp, nil
	}
	newToken, hookErr := hook(oldToken)
	if hookErr != nil || newToken == "" || newToken == oldToken {
		return resp, nil
	}
	if req.Body != nil && req.GetBody == nil {
		// 流式 body 无法重放，保留第一次响应。
		return resp, nil
	}

	retry := req.Clone(req.Context())
	q := retry.URL.Query()
	q.Set("access_token", newToken)
	retry.URL.RawQuery = q.Encode()
	if req.GetBody != nil {
		body, bodyErr := req.GetBody()
		if bodyErr != nil {
			return resp, nil
		}
		retry.Body = body
		retry.ContentLength = req.ContentLength
	}

	_ = resp.Body.Close()
	return t.base.RoundTrip(retry)
}

func isOAuthTokenPath(path string) bool {
	return strings.Contains(path, "/oauth/")
}

// isAuthErrnoResponse 读取响应体判断 errno 是否为 -6，并把 body 还原给调用方。
func isAuthErrnoResponse(resp *http.Response) bool {
	if resp.Body == nil {
		return false
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusBadRequest {
		return false
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil || len(body) == 0 {
		return false
	}
	var probe struct {
		Errno int32 `json:"errno"`
	}
	if json.Unmarshal(body, &probe) != nil {
		return false
	}
	return probe.Errno == -6
}
