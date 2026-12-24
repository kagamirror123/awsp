// Package awscli は AWS SDK for Go v2 を使った caller identity の確認を提供する
package awscli

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	stssdk "github.com/aws/aws-sdk-go-v2/service/sts"
)

// Identity は STS の呼び出し主体情報 CLI の --json と MCP の出力にもこの形で載せる
// トークン値やクレデンシャル本体は含まない
type Identity struct {
	// Profile は問い合わせに使った profile 名
	Profile string `json:"profile"`
	// Account は AWS アカウント ID
	Account string `json:"account"`
	// UserID は sts:GetCallerIdentity の UserId
	UserID string `json:"userId"`
	// ARN は呼び出し主体の ARN
	ARN string `json:"arn"`
}

// Client は AWS SDK を使った caller identity 確認を提供する
// SSO セッションの確立(device authorization flow)は internal/ssologin が担い
// このパッケージは確立済みのセッションを使った identity 確認だけに責務を絞る
// 以前は SSO ログイン開始を aws CLI の exec(sso login / configure get)へ委譲していたが
// D12(docs/design.md)で SDK 内製の認可フロー(PKCE / device code) へ切り替えたため
// このパッケージから aws CLI への依存を完全に無くした
type Client struct{}

// NewClient は Client を作る
func NewClient() *Client {
	return &Client{}
}

// CallerIdentity は指定プロファイルで呼び出し主体を取得する
func (c *Client) CallerIdentity(ctx context.Context, profile string) (Identity, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithSharedConfigProfile(profile))
	if err != nil {
		return Identity{}, fmt.Errorf("AWS SDK 設定の読み込みに失敗: %w", err)
	}
	stsClient := stssdk.NewFromConfig(cfg)
	output, err := stsClient.GetCallerIdentity(ctx, &stssdk.GetCallerIdentityInput{})
	if err != nil {
		return Identity{}, fmt.Errorf("caller identity の取得に失敗: %w", err)
	}
	return Identity{
		Profile: profile,
		Account: aws.ToString(output.Account),
		UserID:  aws.ToString(output.UserId),
		ARN:     aws.ToString(output.Arn),
	}, nil
}
