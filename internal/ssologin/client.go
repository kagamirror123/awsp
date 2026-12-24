package ssologin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	"github.com/kagamirror123/awsp/internal/awsconfig"
)

// OIDCClient は ssooidc.Client のうちログインフローに必要なメソッドだけを抜き出したインターフェース
// テストではフェイクに差し替える *ssooidc.Client はこれを自然に満たす
type OIDCClient interface {
	RegisterClient(
		ctx context.Context,
		params *ssooidc.RegisterClientInput,
		optFns ...func(*ssooidc.Options),
	) (*ssooidc.RegisterClientOutput, error)
	StartDeviceAuthorization(
		ctx context.Context,
		params *ssooidc.StartDeviceAuthorizationInput,
		optFns ...func(*ssooidc.Options),
	) (*ssooidc.StartDeviceAuthorizationOutput, error)
	CreateToken(
		ctx context.Context,
		params *ssooidc.CreateTokenInput,
		optFns ...func(*ssooidc.Options),
	) (*ssooidc.CreateTokenOutput, error)
	// Options は認可 URL を API と同じ接続先にするために使う
	Options() ssooidc.Options
}

// NewClient は session へログインする OIDC クライアントを作る
// CA(ca_bundle)・プロキシ・接続先・FIPS・再試行は ログイン後に SDK が使うのと同じ設定
// (環境変数と session を使う profile)に従う
func NewClient(ctx context.Context, session awsconfig.SSOSession) (*ssooidc.Client, error) {
	load := func(profile string) (aws.Config, error) {
		return config.LoadDefaultConfig(ctx,
			config.WithSharedConfigProfile(profile),
			config.WithRegion(session.Region),
			// ログインの API は認証情報を使わないので解決させない
			config.WithCredentialsProvider(aws.AnonymousCredentials{}),
		)
	}
	// AWS_PROFILE の profile は この config に無いことがあるので session を使う profile を読ませる
	cfg, err := load(session.Profile)
	// どの profile も使わない session では SDK が AWS_PROFILE の設定を読む
	// 消えた profile を指していてもログインには要らないので 環境変数だけに従う
	// SDK に AWS_PROFILE を無視させる指定は無く 接続の設定を持たない [sso-session X] を profile として読ませる
	if _, missing := errors.AsType[config.SharedConfigProfileNotExistError](err); missing && session.Profile == "" {
		cfg, err = load("sso-session " + session.Name)
	}
	if err != nil {
		// セッションだけを指定したログインでは どの profile の設定を読んだのかが利用者に分からない
		return nil, fmt.Errorf("AWS SDK 設定の読み込みに失敗(profile %q): %w", cmp.Or(session.Profile, os.Getenv("AWS_PROFILE")), err)
	}
	// AWS_ENDPOINT_URL(LocalStack など)は SDK が SSO のトークンを更新するときと同じく使わない
	// SSO の接続先を変えるのは AWS_ENDPOINT_URL_SSO_OIDC だけ
	cfg.BaseEndpoint = nil

	return ssooidc.NewFromConfig(cfg, func(o *ssooidc.Options) {
		// 設定で選んでいなければアクセスポータルの URL に合わせる(D37)
		// endpoint_url で接続先を選んであるときに dual-stack も求めると SDK が両立しない設定として断る
		if o.BaseEndpoint == nil && o.EndpointOptions.UseDualStackEndpoint == aws.DualStackEndpointStateUnset && session.DualStack() {
			o.EndpointOptions.UseDualStackEndpoint = aws.DualStackEndpointStateEnabled
		}
	}), nil
}

// authorizeBaseURL は認可 URL のスキームとホストを返す
// SDK には認可 URL の操作が無いので API の接続先と同じ規則で求める(AWS CLI も同じ)
func authorizeBaseURL(ctx context.Context, options ssooidc.Options) (string, error) {
	endpoint, err := options.EndpointResolverV2.ResolveEndpoint(ctx, ssooidc.EndpointParameters{
		Region:       aws.String(options.Region),
		UseDualStack: aws.Bool(options.EndpointOptions.UseDualStackEndpoint == aws.DualStackEndpointStateEnabled),
		UseFIPS:      aws.Bool(options.EndpointOptions.UseFIPSEndpoint == aws.FIPSEndpointStateEnabled),
		Endpoint:     options.BaseEndpoint,
	})
	if err != nil {
		return "", fmt.Errorf("認可 URL の接続先を決められません: sso_region を確認してください: %w", err)
	}
	return strings.TrimSuffix(endpoint.URI.String(), "/"), nil
}
