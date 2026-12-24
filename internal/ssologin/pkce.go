package ssologin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"uuid"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	"github.com/kagamirror123/awsp/internal/awsconfig"
)

// startAuthCodeFlow はローカルコールバックサーバーを起動し PKCE 用の Flow を組み立てる(D12)
// listen をブラウザ起動より先に始める(コールバックの取りこぼしを防ぐ)
func startAuthCodeFlow(
	opts Options,
	session awsconfig.SSOSession,
	tokenPath, clientID, clientSecret string,
	registrationExpiresAt time.Time,
) (*Flow, error) {
	// RFC 7636 の code_verifier は 43〜128 文字 rand.Text は 26 文字以上(128 ビット以上)を返す
	codeVerifier := rand.Text() + rand.Text()
	state := uuid.NewV4().String()
	callback, err := startCallbackServer(state)
	if err != nil {
		return nil, err
	}

	redirectURI := callback.redirectURIWithPort()
	authorizationURL := buildAuthorizationURL(opts, session, authorizeURLParams{
		clientID:      clientID,
		redirectURI:   redirectURI,
		state:         state,
		codeChallenge: computeCodeChallenge(codeVerifier),
		scopes:        session.RegistrationScopes,
	})

	flow := &Flow{
		Method:                MethodAuthorizationCode,
		AuthorizationURL:      authorizationURL,
		ExpiresAt:             time.Now().Add(authCodeOverallTimeout),
		client:                opts.Client,
		session:               session,
		tokenPath:             tokenPath,
		clientID:              clientID,
		clientSecret:          clientSecret,
		registrationExpiresAt: registrationExpiresAt,
		codeVerifier:          codeVerifier,
		redirectURI:           redirectURI,
		callback:              callback,
	}

	openBrowserAt(opts, flow, authorizationURL)
	return flow, nil
}

// waitAuthCode はローカルコールバックの受信を待ち CreateToken(authorization_code)まで行う(D12)
func (f *Flow) waitAuthCode(ctx context.Context) (Result, error) {
	defer f.callback.close()

	var deadline <-chan time.Time
	if !f.ExpiresAt.IsZero() {
		d := time.Until(f.ExpiresAt)
		if d < 0 {
			d = 0
		}
		timer := time.NewTimer(d)
		defer timer.Stop()
		deadline = timer.C
	}

	select {
	case result := <-f.callback.resultCh:
		if result.err != nil {
			return Result{}, result.err
		}
		return f.exchangeAuthCode(ctx, result.code)

	case <-ctx.Done():
		return Result{}, fmt.Errorf("ログイン待ちがタイムアウトしました: %w", ctx.Err())

	case <-deadline:
		return Result{}, errors.New("認可の待ち上限(10分)を超えました: 'awsp login' をやり直してください")
	}
}

// exchangeAuthCode は認可コードを CreateToken(authorization_code)でトークンに交換する
func (f *Flow) exchangeAuthCode(ctx context.Context, code string) (Result, error) {
	output, err := f.client.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     &f.clientID,
		ClientSecret: &f.clientSecret,
		GrantType:    aws.String(authCodeGrantType),
		Code:         aws.String(code),
		RedirectUri:  aws.String(f.redirectURI),
		CodeVerifier: aws.String(f.codeVerifier),
	})
	if err != nil {
		if msg, ok := describeTokenError(err); ok {
			return Result{}, errors.New(msg)
		}
		return Result{}, fmt.Errorf("トークン取得に失敗: %w", err)
	}
	return f.persistToken(output)
}

// authorizeURLParams は buildAuthorizationURL の入力
type authorizeURLParams struct {
	clientID      string
	redirectURI   string
	state         string
	codeChallenge string
	scopes        []string
}

// buildAuthorizationURL は PKCE の認可 URL を組み立てる
// クエリキーは AWS 独自の "scopes"(複数形)を含め aws CLI(SSOTokenFetcherAuth)と同じ形にする
func buildAuthorizationURL(opts Options, session awsconfig.SSOSession, p authorizeURLParams) string {
	base := strings.TrimSuffix(opts.AuthorizeBaseURL, "/")
	if base == "" {
		base = defaultAuthorizeBaseURL(session.Region, opts.DualStack)
	}

	query := url.Values{}
	query.Set("response_type", "code")
	query.Set("client_id", p.clientID)
	query.Set("redirect_uri", p.redirectURI)
	query.Set("state", p.state)
	query.Set("code_challenge_method", "S256")
	query.Set("scopes", strings.Join(p.scopes, " "))
	query.Set("code_challenge", p.codeChallenge)

	return base + "/authorize?" + query.Encode()
}

// defaultAuthorizeBaseURL は sso_region から認可エンドポイントのベース URL を導出する
// API と同じ SDK のエンドポイント規則を使うので 中国リージョンや dual-stack(D37)でも API と食い違わない
func defaultAuthorizeBaseURL(region string, dualStack bool) string {
	endpoint, err := ssooidc.NewDefaultEndpointResolverV2().ResolveEndpoint(context.Background(), ssooidc.EndpointParameters{
		Region:       aws.String(region),
		UseDualStack: aws.Bool(dualStack),
	})
	if err != nil {
		return fmt.Sprintf("https://oidc.%s.amazonaws.com", region)
	}
	return strings.TrimSuffix(endpoint.URI.String(), "/")
}

// computeCodeChallenge は PKCE の code_challenge(S256)を計算する
// base64url でパディング("=")を含めない(Go は RawURLEncoding)
func computeCodeChallenge(codeVerifier string) string {
	sum := sha256.Sum256([]byte(codeVerifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
