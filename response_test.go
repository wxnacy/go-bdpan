package bdpan

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func newTestResponse(t *testing.T, status int, body string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://example.com/rest/2.0/xpan/file", nil)
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

// TestToInterfaceErrno 覆盖 HTTP 200 业务错误、PCS error_code 与非 JSON 响应。
func TestToInterfaceErrno(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		body         string
		wantErr      bool
		wantErrno    int32
		wantPCSErrno int32
		wantContains string
	}{
		{name: "200 errno=0", status: 200, body: `{"errno":0,"list":[]}`},
		{name: "200 无 errno 的成功响应", status: 200, body: `{"md5":"abc"}`},
		{name: "200 errno=-6", status: 200, body: `{"errno":-6,"request_id":"r"}`, wantErr: true, wantErrno: -6, wantContains: "重新登录"},
		{name: "200 errno=-3", status: 200, body: `{"errno":-3}`, wantErr: true, wantErrno: -3},
		{name: "200 PCS error_code", status: 200, body: `{"error_code":-11015,"error_msg":"dest idc equal src idc"}`, wantErr: true, wantPCSErrno: -11015},
		{name: "400 JSON errno=-6 覆盖服务端原文", status: 400, body: `{"errno":-6,"errmsg":"Invalid Bduss"}`, wantErr: true, wantErrno: -6, wantContains: "重新登录"},
		{name: "400 非 JSON 保留状态码", status: 400, body: `<html>bad gateway</html>`, wantErr: true, wantContains: "400"},
		{name: "200 非 JSON 返回解析错误", status: 200, body: `not-json`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := ToInterface[GetFileListRes](newTestResponse(t, tt.status, tt.body))
			if !tt.wantErr {
				require.NoError(t, err)
				require.NotNil(t, res)
				return
			}
			require.Error(t, err)
			require.Nil(t, res)
			if tt.wantErrno != 0 || tt.wantPCSErrno != 0 {
				var apiErr *ErrorRes
				require.True(t, errors.As(err, &apiErr), "应返回 *ErrorRes，实际: %T %v", err, err)
				require.Equal(t, tt.wantErrno, apiErr.Errno)
				require.Equal(t, tt.wantPCSErrno, apiErr.PCSErrno)
				require.Equal(t, tt.status, apiErr.StatusCode)
			}
			if tt.wantContains != "" {
				require.Contains(t, err.Error(), tt.wantContains)
			}
		})
	}
}

// TestToInterfaceNilResponse 验证传输层没有返回 response 时不 panic。
func TestToInterfaceNilResponse(t *testing.T) {
	_, err := ToInterface[GetFileListRes](nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "empty HTTP response")

	transportErr := errors.New("connection reset")
	_, err = ToInterface[GetFileListRes](nil, transportErr)
	require.ErrorIs(t, err, transportErr)
}

// TestGetFileListSurfacesErrnoIn200 验证 list 接口不再把 200 + errno=-6 吞成空列表。
func TestGetFileListSurfacesErrnoIn200(t *testing.T) {
	setTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		_, _ = io.WriteString(w, `{"errno":-6,"request_id":"r"}`)
	})

	res, err := GetFileList("bad-token", NewGetFileListReq())
	require.Nil(t, res)
	require.Error(t, err)

	var apiErr *ErrorRes
	require.True(t, errors.As(err, &apiErr))
	require.Equal(t, int32(-6), apiErr.Errno)
	require.Equal(t, http.StatusOK, apiErr.StatusCode)
	require.Contains(t, err.Error(), "重新登录")
}
