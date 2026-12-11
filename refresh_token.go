package bdpan

import (
	"context"
	"errors"
	"fmt"
)

// ErrRefreshTokenInvalid 表示 refresh_token 已失效（invalid_grant/invalid_request），
// 只能重新登录，重试不会恢复。
var ErrRefreshTokenInvalid = errors.New("refresh_token 无效或已过期")

// isRefreshTokenInvalidError 判断 OAuth 错误码是否表示 refresh_token 已不可用。
// 百度实际返回过 invalid_grant / invalid_request / expired_token 三种。
func isRefreshTokenInvalidError(code string) bool {
	switch code {
	case "invalid_grant", "invalid_request", "expired_token":
		return true
	}
	return false
}

// RefreshTokenRes 是刷新 access_token 的结果。
type RefreshTokenRes struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
}

// RefreshAccessToken 用 refresh_token 换取新的 access_token。
//
// 成功后返回新的 access_token、refresh_token（服务端可能轮换）与有效期秒数。
// refresh_token 失效统一返回 ErrRefreshTokenInvalid，调用方据此提示重新登录；
// 网络错误与其他服务端错误原样返回，便于上层区分可重试与不可重试。
func RefreshAccessToken(appKey, secretKey, refreshToken string) (*RefreshTokenRes, error) {
	res, r, err := GetClient().
		AuthApi.
		OauthTokenRefreshToken(context.Background()).
		RefreshToken(refreshToken).
		ClientId(appKey).
		ClientSecret(secretKey).
		Execute()
	if err != nil {
		apiErr := ToAPIError(r, err)
		var e *ErrorRes
		if errors.As(apiErr, &e) && isRefreshTokenInvalidError(e.ErrorMsg) {
			desc := e.ErrorDesc
			if desc == "" {
				desc = e.ErrorMsg
			}
			return nil, fmt.Errorf("%w: %s", ErrRefreshTokenInvalid, desc)
		}
		return nil, apiErr
	}

	accessToken := res.GetAccessToken()
	if accessToken == "" {
		return nil, fmt.Errorf("刷新响应缺少 access_token")
	}
	return &RefreshTokenRes{
		AccessToken:  accessToken,
		RefreshToken: res.GetRefreshToken(),
		ExpiresIn:    int(res.GetExpiresIn()),
	}, nil
}
