package bdpan

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type ErrorRes struct {
	// 错误码
	Errno     int32  `json:"errno,omitempty"`
	Errmsg    string `json:"errmsg,omitempty"`
	ErrorMsg  string `json:"error,omitempty"`
	ErrorDesc string `json:"error_description,omitempty"`
	// PCSErrno / PCSMsg 是 PCS 分片接口的错误字段（error_code/error_msg），
	// 与上面 xpan 接口的 errno/errmsg 并存，例如 403 -11015 dest idc equal src idc。
	PCSErrno int32  `json:"error_code,omitempty"`
	PCSMsg   string `json:"error_msg,omitempty"`
	// ShowMsg 是服务端返回给用户看的提示信息
	ShowMsg string `json:"show_msg,omitempty"`
	// StatusCode 是 HTTP 状态码，仅本地填充，不参与 JSON 编解码
	StatusCode int `json:"-"`
}

func (e ErrorRes) IsError() bool {
	return e.Errno != 0 || e.ErrorMsg != "" || e.PCSErrno != 0 || e.PCSMsg != ""
}

// Error 返回给用户看的错误文案。
//
// 服务端的说明字段优先级高于 errno 映射：errno=0 的异常响应（例如网关错误、
// 只有 error 字段的分片失败）不能再显示成「请求成功」，否则会误导排查。
func (e ErrorRes) Error() string {
	switch {
	// 鉴权失败统一给可执行提示，不展示服务端原文 "Invalid Bduss"。
	case e.Errno == -6:
		return "身份验证失败：access_token 无效或已过期，请重新登录"
	case e.ErrorDesc != "":
		return e.ErrorDesc
	case e.ShowMsg != "":
		return e.ShowMsg
	case e.PCSMsg != "":
		return e.PCSMsg
	case e.ErrorMsg != "":
		return e.ErrorMsg
	case e.Errmsg != "":
		return e.Errmsg
	case e.Errno != 0:
		return GetApiErrByErrno(e.Errno).Error()
	case e.StatusCode > 0:
		return fmt.Sprintf("HTTP %d %s", e.StatusCode, http.StatusText(e.StatusCode))
	default:
		return "未知错误"
	}
}

// ToAPIError 把 SDK 返回的非 2xx 响应转换为带 HTTP 状态码与 show_msg 的结构化错误。
//
// SDK 的 Execute 在非 2xx 时返回 GenericOpenAPIError，会丢掉状态码；这里从响应体和
// 状态行补齐，调用方可用 errors.As 取出 *ErrorRes 判断 errno 与是否可重试。
func ToAPIError(resp *http.Response, err error) error {
	if err == nil {
		return nil
	}
	if resp == nil {
		return err
	}
	if resp.StatusCode < 300 {
		return err
	}

	apiErr := &ErrorRes{StatusCode: resp.StatusCode}
	var body []byte
	if errWithBody, ok := err.(interface{ Body() []byte }); ok {
		body = errWithBody.Body()
		if len(body) > 0 {
			_ = json.Unmarshal(body, apiErr)
		}
	}
	if apiErr.Errmsg == "" {
		apiErr.Errmsg = resp.Status
	}

	// 错误分支此前不落日志，errno=0 的异常响应很难定位；把状态、响应体
	// （含 request_id）记录下来，日志文件固定 DEBUG 级别，便于事后排查。
	path := ""
	if resp.Request != nil && resp.Request.URL != nil {
		path = resp.Request.URL.Path
	}
	GetLogger().Debugf("%s error status=%d body=%s\n", path, resp.StatusCode, truncateLogBody(body))
	return apiErr
}

// truncateLogBody 限制错误响应体的日志长度，避免网关返回整页 HTML 时刷屏。
func truncateLogBody(body []byte) string {
	const maxLen = 4096
	if len(body) <= maxLen {
		return string(body)
	}
	return string(body[:maxLen]) + "...(truncated)"
}

// ToInterface 解码响应并统一识别业务错误。
//
// 百度网盘大量接口在 HTTP 200 时用 errno 表示失败（如 errno=-6 身份验证失败），
// 只按 HTTP 状态判断会把错误吞成空数据。这里在解码后统一检查 errno 与 PCS 分片
// 接口的 error_code，非 0 时返回 *ErrorRes；成功响应没有 errno 字段时保持原行为。
//
// 非 2xx 响应即使响应体不是 JSON，也会返回带 HTTP 状态码的 *ErrorRes，
// 避免调用方只拿到 json 解析错误而看不到状态码。
func ToInterface[T any](r *http.Response, args ...any) (*T, error) {
	var i T
	if r == nil {
		if len(args) > 0 {
			if err, ok := args[0].(error); ok && err != nil {
				return nil, err
			}
		}
		return nil, fmt.Errorf("empty HTTP response")
	}

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	path := ""
	if r.Request != nil && r.Request.URL != nil {
		path = r.Request.URL.Path
	}
	GetLogger().Debugf("%s code %d\n", path, r.StatusCode)
	GetLogger().Debugf("%s response %s\n", path, string(bodyBytes))

	// 先解析业务错误字段。响应体不是 JSON 时保持零值，交给下面的分支处理。
	var apiErr ErrorRes
	if len(bodyBytes) > 0 {
		_ = json.Unmarshal(bodyBytes, &apiErr)
	}
	apiErr.StatusCode = r.StatusCode

	if r.StatusCode >= 200 && r.StatusCode < 300 {
		if err := json.Unmarshal(bodyBytes, &i); err != nil {
			return nil, err
		}
		if apiErr.Errno != 0 || apiErr.PCSErrno != 0 {
			return nil, &apiErr
		}
		return &i, nil
	}

	// 非 2xx：响应体不是 JSON 或没有错误描述时，至少保留 HTTP 状态。
	if apiErr.IsError() == false && apiErr.ErrorDesc == "" && apiErr.ShowMsg == "" {
		apiErr.Errmsg = r.Status
	}
	return nil, &apiErr
}
