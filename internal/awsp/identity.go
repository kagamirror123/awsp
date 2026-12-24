package awsp

import (
	"context"
	"fmt"
	"time"

	"github.com/kagamirror123/awsp/internal/awscli"
)

// AWSIdentityClient は STS の呼び出し主体確認を提供する
// SSO セッションの確立は行わない(確立済みセッションの利用だけ)
type AWSIdentityClient interface {
	CallerIdentity(ctx context.Context, profile string) (awscli.Identity, error)
}

// IdentityReport は CLI/MCP 共通の whoami 出力。identity はフラットに保つ。
type IdentityReport struct {
	SchemaVersion int `json:"schemaVersion"`
	awscli.Identity
}

// CurrentReport は `awsp current --json` の出力
type CurrentReport struct {
	// SchemaVersion は出力形式のバージョン
	SchemaVersion int `json:"schemaVersion"`
	// GeneratedAt はこのレポートを生成した時刻
	GeneratedAt time.Time `json:"generatedAt"`
	// ConfigFile は判定に使った AWS config のパス(D5)
	ConfigFile string `json:"configFile"`
	// Source は profile の取得元(現状は常に "env")
	Source string `json:"source"`
	// Identity は caller identity
	Identity awscli.Identity `json:"identity"`
}

// Whoami は指定 profile の caller identity を返す
// 自動ログインは行わない 認証エラーの場合は次に打つコマンドを含めて返す
func Whoami(ctx context.Context, client AWSIdentityClient, profile string) (awscli.Identity, error) {
	identity, err := client.CallerIdentity(ctx, profile)
	if err != nil && awscli.IsAuthRelatedError(err) {
		return awscli.Identity{}, fmt.Errorf("認証が必要です: 'awsp login %s' を実行してください: %w", profile, err)
	}
	return identity, err
}
