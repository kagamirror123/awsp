package awscli

import (
	"errors"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/credentials/ssocreds"
	"github.com/aws/smithy-go"
)

// authErrorCodes は ログインし直せば直る API エラーのコード(小文字)
// 認証と認可を区別する AccessDenied はログインし直しても直らないので入れない
var authErrorCodes = []string{
	"unauthorizedexception",
	"expiredtoken", "expiredtokenexception",
	"invalidtoken", "invalidtokenexception", "invalidclienttokenid",
	"invalid_grant", "invalidgrantexception",
}

// IsAuthRelatedError は ログインし直せば直る失敗かを判定する
// 通信の失敗や AWS 側の障害は false にして 無駄なログインを始めない
func IsAuthRelatedError(err error) bool {
	// トークンのキャッシュが無いか壊れている sso-session を使わない旧形式では期限切れもここに入る
	var invalid *ssocreds.InvalidTokenError
	if errors.As(err, &invalid) {
		return true
	}

	var apiErr smithy.APIError

	// 期限切れで更新もできない Err は更新に失敗した理由で refreshToken が無ければ nil
	var expired *ssocreds.TokenExpiredError
	if errors.As(err, &expired) {
		return expired.Err == nil || errors.As(expired.Err, &apiErr) && apiErr.ErrorFault() == smithy.FaultClient
	}

	return errors.As(err, &apiErr) && slices.Contains(authErrorCodes, strings.ToLower(apiErr.ErrorCode()))
}
