package awsp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/kagamirror123/awsp/internal/awscli"
	"github.com/kagamirror123/awsp/internal/awsconfig"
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
// 自動ログインは行わない ログインし直せば直る失敗なら 次に打つコマンドを含めて返す
func Whoami(ctx context.Context, cfg awsconfig.Config, client AWSIdentityClient, profile string) (awscli.Identity, error) {
	source := resolveCredentialSource(cfg, profile)
	if source.inDaemon() {
		return awscli.Identity{}, fmt.Errorf("%w: 'aws sts get-caller-identity --profile %s' で確認してください", ErrCredentialDaemon, profile)
	}

	identity, err := client.CallerIdentity(ctx, profile)
	switch {
	case err == nil:
		return identity, nil
	case source.session != nil && awscli.IsAuthRelatedError(err):
		return awscli.Identity{}, fmt.Errorf("認証が必要です: 'awsp login %s' を実行してください: %w", profile, err)
	case source.LoginSession:
		// SDK の aws login のエラーには型が無く 失効かどうかを見分けられない
		return awscli.Identity{}, fmt.Errorf("%w: 失効していたら '%s' を実行してください", err, source.awsCLILoginCommand())
	default:
		return awscli.Identity{}, err
	}
}

// EnsureIdentity は profile の caller identity を返す SSO のセッションが切れていれば login でログインする
func EnsureIdentity(
	ctx context.Context,
	cfg awsconfig.Config,
	client AWSIdentityClient,
	login LoginFunc,
	profile string,
) (awscli.Identity, error) {
	// トークンが無くても 先に SDK で確かめる
	// ~/.aws/credentials に同じ名前のキーがあれば SDK は SSO を使わないので ログインは要らない
	identity, err := Whoami(ctx, cfg, client, profile)
	source := resolveCredentialSource(cfg, profile)
	if source.session == nil || !awscli.IsAuthRelatedError(err) {
		return identity, err
	}

	result, err := login(ctx, *source.session, profile)
	if err != nil {
		return awscli.Identity{}, err
	}
	if result.Identity == nil {
		return awscli.Identity{}, errors.New("ログイン後も identity を取得できません")
	}
	return *result.Identity, nil
}
