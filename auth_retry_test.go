package bdpan

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestAuthRetryTransportRefreshesAndRetries(t *testing.T) {
	var calls int32
	var tokens []string
	base := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		atomic.AddInt32(&calls, 1)
		token := req.URL.Query().Get("access_token")
		tokens = append(tokens, token)
		if token == "old" {
			return jsonResponse(http.StatusOK, `{"errno":-6,"request_id":"r"}`), nil
		}
		return jsonResponse(http.StatusOK, `{"errno":0,"list":[]}`), nil
	})
	SetAuthRefreshHook(func(old string) (string, error) {
		require.Equal(t, "old", old)
		return "new", nil
	})
	t.Cleanup(func() { SetAuthRefreshHook(nil) })

	req, err := http.NewRequest(http.MethodGet, "http://example.com/rest/2.0/xpan/file?access_token=old", nil)
	require.NoError(t, err)
	resp, err := newAuthRetryTransport(base).RoundTrip(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	require.Equal(t, `{"errno":0,"list":[]}`, string(body))
	require.Equal(t, int32(2), atomic.LoadInt32(&calls))
	require.Equal(t, []string{"old", "new"}, tokens)
}

func TestAuthRetryTransportHookErrorKeepsResponse(t *testing.T) {
	var calls int32
	base := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		atomic.AddInt32(&calls, 1)
		return jsonResponse(http.StatusBadRequest, `{"errno":-6,"errmsg":"Invalid Bduss"}`), nil
	})
	SetAuthRefreshHook(func(string) (string, error) { return "", io.ErrUnexpectedEOF })
	t.Cleanup(func() { SetAuthRefreshHook(nil) })

	req, _ := http.NewRequest(http.MethodGet, "http://example.com/rest/2.0/xpan/file?access_token=old", nil)
	resp, err := newAuthRetryTransport(base).RoundTrip(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	require.Contains(t, string(body), "-6")
	require.Equal(t, int32(1), atomic.LoadInt32(&calls))
}

func TestAuthRetryTransportReplaysPostBody(t *testing.T) {
	var bodies []string
	base := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		bodies = append(bodies, string(body))
		if req.URL.Query().Get("access_token") == "old" {
			return jsonResponse(http.StatusOK, `{"errno":-6}`), nil
		}
		return jsonResponse(http.StatusOK, `{"errno":0}`), nil
	})
	SetAuthRefreshHook(func(string) (string, error) { return "new", nil })
	t.Cleanup(func() { SetAuthRefreshHook(nil) })

	req, err := http.NewRequest(http.MethodPost,
		"http://example.com/rest/2.0/xpan/file?method=precreate&access_token=old",
		bytes.NewBufferString("payload"))
	require.NoError(t, err)
	resp, err := newAuthRetryTransport(base).RoundTrip(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, []string{"payload", "payload"}, bodies)
}

func TestAuthRetryTransportSkipsStreamingBody(t *testing.T) {
	var calls int32
	base := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		atomic.AddInt32(&calls, 1)
		return jsonResponse(http.StatusBadRequest, `{"errno":-6}`), nil
	})
	SetAuthRefreshHook(func(string) (string, error) { return "new", nil })
	t.Cleanup(func() { SetAuthRefreshHook(nil) })

	pr, pw := io.Pipe()
	go func() { _, _ = pw.Write([]byte("stream")); _ = pw.Close() }()
	req, err := http.NewRequest(http.MethodPost,
		"http://example.com/rest/2.0/pcs/superfile2?access_token=old", pr)
	require.NoError(t, err)
	resp, err := newAuthRetryTransport(base).RoundTrip(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, int32(1), atomic.LoadInt32(&calls))
}

func TestAuthRetryTransportSkipsOAuth(t *testing.T) {
	var calls int32
	base := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		atomic.AddInt32(&calls, 1)
		return jsonResponse(http.StatusBadRequest, `{"error":"invalid_request"}`), nil
	})
	SetAuthRefreshHook(func(string) (string, error) { return "new", nil })
	t.Cleanup(func() { SetAuthRefreshHook(nil) })

	u, _ := url.Parse("http://example.com/oauth/2.0/token?access_token=old")
	req, _ := http.NewRequest(http.MethodGet, u.String(), nil)
	resp, err := newAuthRetryTransport(base).RoundTrip(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, int32(1), atomic.LoadInt32(&calls))
}
