package awscli

import (
	"errors"

	"github.com/aws/aws-sdk-go-v2/credentials/ssocreds"
	"github.com/aws/smithy-go"
)

// IsAuthRelatedError は SSO にログインし直せば直る失敗かを判定する
// 通信の失敗・AWS 側の障害・権限の不足は false にして 無駄なログインを始めない
func IsAuthRelatedError(err error) bool {
	// トークンのキャッシュが無いか壊れている sso-session を使わない旧形式では期限切れもここに入る
	if _, ok := errors.AsType[*ssocreds.InvalidTokenError](err); ok {
		return true
	}

	var apiErr smithy.APIError

	// 期限切れで更新もできない Err は更新に失敗した理由で refreshToken が無ければ nil
	// 呼びすぎ(SlowDownException)も SDK は呼ぶ側の誤りに数えるが 待てば直る
	if expired, ok := errors.AsType[*ssocreds.TokenExpiredError](err); ok {
		return expired.Err == nil || errors.As(expired.Err, &apiErr) &&
			apiErr.ErrorFault() == smithy.FaultClient && apiErr.ErrorCode() != "SlowDownException"
	}

	// 期限内のトークンを AWS が無効にしている(SSO の API の 401)
	// STS の InvalidClientTokenId などは ~/.aws/credentials のキーが古いときのもので ログインでは直らない
	return errors.As(err, &apiErr) && apiErr.ErrorCode() == "UnauthorizedException"
}
