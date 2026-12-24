package awsp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials/ssocreds"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	"github.com/kagamirror123/awsp/internal/awscli"
	"github.com/kagamirror123/awsp/internal/awsconfig"
	"github.com/kagamirror123/awsp/internal/ssocache"
	"github.com/kagamirror123/awsp/internal/ssologin"
)

// LoginResult は `awsp login` の JSON 出力
type LoginResult struct {
	// Status は ok または pending。Phase は pending のとき starting または authorizing。
	Status string `json:"status"`
	Phase  string `json:"phase,omitempty"`
	// Method と URL は承認待ちのときだけ設定する。UserCode は device code 方式のみ。
	Method           string `json:"method,omitempty"`
	AuthorizationURL string `json:"authorizationUrl,omitempty"`
	UserCode         string `json:"userCode,omitempty"`
	// Message は次の操作の案内
	Message string `json:"message"`
	// SchemaVersion は出力形式のバージョン
	SchemaVersion int `json:"schemaVersion"`
	// Session はログイン対象の sso-session 名 legacy 形式では start URL
	Session string `json:"session"`
	// State はログイン後の状態(通常は ok)
	State ssocache.EvaluationState `json:"state"`
	// ExpiresAt はアクセストークンの有効期限
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Identity は対象 profile が分かった場合の caller identity
	Identity *awscli.Identity `json:"identity,omitempty"`
}

// LoginTarget は awsp login の対象指定 Profile と SSOSessionName は同時に指定しない
type LoginTarget struct {
	Profile        string
	SSOSessionName string
}

// LoginOptions は Login の挙動を制御する
type LoginOptions struct {
	// Now はキャッシュの判定時刻。未指定時は time.Now。
	Now func() time.Time
	// OnStarted は認可 URL が確定した後に呼ばれる。MCP の承認待ち通知に使う。
	OnStarted func(*ssologin.Flow, ssocache.EvaluationState)
	// CacheDir は sso/cache のディレクトリ 未指定時は ssocache.DefaultCacheDir()
	CacheDir string
	// Grace は失効後に自動更新を見込む猶予時間 未指定時は ssocache.DefaultGrace
	Grace time.Duration
	// Timeout は開始・承認待ち・identity 確認全体の上限時間 未指定時は DefaultLoginTimeout
	Timeout time.Duration
	// OpenBrowser は認可 URL を開く関数 未指定時は OS 標準のオープンコマンド
	OpenBrowser func(url string) error
	// Output はログインの URL(device flow ならコードも)を表示する出力先
	Output io.Writer
	// UseDeviceCode を true にすると device authorization flow を使う(opt-in)
	// 既定(false)は Authorization Code + PKCE(D12 2026-09-16 改訂)
	UseDeviceCode bool
	// Force を true にすると 有効なセッションが残っていてもログインし直す
	// 既定(false)は有効なら何もせず即返す(D4)
	Force bool
	// NewOIDCClient は sso-session の region から OIDC クライアントを作る
	// 未指定時は sso-session に合わせたエンドポイントの ssooidc クライアントを使う(テストでフェイクへ差し替えるための注入点)
	NewOIDCClient func(region string) ssologin.OIDCClient

	// cacheWatchInterval は承認待ちの間にトークンキャッシュを読み直す間隔 未指定時は defaultCacheWatchInterval
	cacheWatchInterval time.Duration
}

// DefaultLoginTimeout は開始・承認待ち・identity 確認全体の上限時間の既定値
const DefaultLoginTimeout = 5 * time.Minute

// defaultCacheWatchInterval は承認待ちの間にトークンキャッシュを読み直す既定の間隔(D35)
const defaultCacheWatchInterval = 2 * time.Second

// apiTimeout は承認待ちの前に呼ぶ API(トークンの更新・クライアント登録・開始)の上限
// 応答しない場合も 承認待ちとは別の短い上限で終わらせる
const apiTimeout = 30 * time.Second

// LoginDeps は Login が使う外部依存
type LoginDeps struct {
	// AWS はログイン後の identity 確認に使う STS クライアント
	AWS AWSIdentityClient
}

// ResolveLoginSession は target と config から対象の sso-session を 1 つに決める
// target が空の場合は config の sso-session が 1 つならそれを使い
// 複数あれば候補を列挙したエラーを返す
// 戻り値の 2 番目は target が profile 名だった場合のその profile 名(ログイン後の identity 確認に使う)
func ResolveLoginSession(target LoginTarget, cfg awsconfig.Config) (awsconfig.SSOSession, string, error) {
	if target.Profile != "" && target.SSOSessionName != "" {
		return awsconfig.SSOSession{}, "", errors.New("profile と --sso-session は同時に指定できません")
	}

	if target.Profile != "" {
		profile, ok := cfg.Profile(target.Profile)
		if !ok {
			return awsconfig.SSOSession{}, "", ProfileNotFoundError(target.Profile)
		}
		session, ok := awsconfig.ResolveSession(profile, cfg.Sessions)
		if !ok {
			return awsconfig.SSOSession{}, "", fmt.Errorf("profile %q は SSO を使っていません", target.Profile)
		}
		return session, target.Profile, nil
	}

	if target.SSOSessionName != "" {
		for _, session := range cfg.Sessions {
			if session.Name == target.SSOSessionName {
				return session, "", nil
			}
		}
		return awsconfig.SSOSession{}, "", fmt.Errorf(
			"sso-session %q が見つかりません: %s の [sso-session %s] を確認してください",
			target.SSOSessionName, cfg.Path, target.SSOSessionName,
		)
	}

	groups := groupSessions(cfg)
	switch len(groups) {
	case 0:
		return awsconfig.SSOSession{}, "", fmt.Errorf("config に sso-session がありません: %s を確認してください", cfg.Path)
	case 1:
		return groups[0].session, "", nil
	default:
		names := make([]string, 0, len(groups))
		for _, group := range groups {
			names = append(names, group.session.DisplayName())
		}
		return awsconfig.SSOSession{}, "", fmt.Errorf(
			"sso-session が複数あります。どれか指定してください(--sso-session): %s",
			strings.Join(names, ", "),
		)
	}
}

// ProfileNotFoundError は config に無い profile を指定されたときのエラー
func ProfileNotFoundError(name string) error {
	return fmt.Errorf("指定プロファイルが見つかりません: %s: `awsp list` で確認してください", name)
}

// Login は SSO セッションを確立する 既に有効なセッションであれば
// identity を確認して返す。認証エラーまたは opts.Force の場合はログインし直す
// 対象 profile が分かれば identity を添えて返す
func Login(ctx context.Context, session awsconfig.SSOSession, profile string, deps LoginDeps, opts LoginOptions) (LoginResult, error) {
	// daemon が持つセッションは キャッシュを読む前に断る 古いトークンを有効と見なさず ファイルにも書かない(D42)
	if session.Daemon {
		return LoginResult{}, daemonLoginError(session, profile)
	}

	cacheDir := opts.CacheDir
	if cacheDir == "" {
		dir, err := ssocache.DefaultCacheDir()
		if err != nil {
			return LoginResult{}, err
		}
		cacheDir = dir
	}

	grace := opts.Grace
	if grace <= 0 {
		grace = ssocache.DefaultGrace
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultLoginTimeout
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 認可 URL と API のエンドポイントは同じ系統にそろえる(D37)
	dualStack := dualStackState(session, os.LookupEnv)
	newClient := opts.NewOIDCClient
	if newClient == nil {
		newClient = func(region string) ssologin.OIDCClient {
			return ssooidc.New(ssooidc.Options{
				Region:          region,
				EndpointOptions: ssooidc.EndpointResolverOptions{UseDualStackEndpoint: dualStack},
			})
		}
	}

	now := time.Now()
	if opts.Now != nil {
		now = opts.Now()
	}
	tokenPath := ssocache.TokenPath(cacheDir, session.CacheKey())
	state := ssocache.StateUnknown
	var before ssocache.TokenMeta
	if !opts.Force {
		meta, err := ssocache.ReadTokenMeta(tokenPath)
		eval := evaluateSession(session, meta, now, grace)
		state = eval.State
		if err == nil && state != ssocache.StateOK && eval.AutoRefresh {
			// 期限切れでも refreshToken が効けば ブラウザを開かずに取り直す(D36)
			refreshed, refreshErr := refreshAccessToken(waitCtx, newClient(session.Region), tokenPath)
			switch {
			case refreshErr == nil:
				meta, state, eval.ExpiresAt = refreshed, ssocache.StateOK, refreshed.ExpiresAt
			case !awscli.IsAuthRelatedError(refreshErr):
				// 通信の失敗や AWS 側の障害はログインし直しても直らない
				return LoginResult{}, fmt.Errorf("SSO トークンの更新に失敗: %w", refreshErr)
			}
		}
		before = meta
		if err != nil {
			// 壊れたキャッシュも通常のログインで修復できる。保存時のエラーは別途返す。
			state = ssocache.StateError
		} else if state == ssocache.StateOK {
			result, err := finishLogin(waitCtx, session, profile, state, &eval.ExpiresAt, deps)
			if err == nil || !awscli.IsAuthRelatedError(err) {
				return result, err
			}
			// ローカルの期限内でも失効・無効化されていれば再認証する。
			state = ssocache.StateError
		}
	}

	startCtx, cancelStart := context.WithTimeout(waitCtx, apiTimeout)
	flow, err := ssologin.Start(startCtx, session, ssologin.Options{
		Client:        newClient(session.Region),
		CacheDir:      cacheDir,
		OpenBrowser:   opts.OpenBrowser,
		UseDeviceCode: opts.UseDeviceCode,
		DualStack:     dualStack == aws.DualStackEndpointStateEnabled,
	})
	cancelStart()
	if err != nil {
		return LoginResult{}, fmt.Errorf("ログインの開始に失敗: %w", err)
	}

	if opts.OnStarted != nil {
		opts.OnStarted(flow, state)
	}
	printLoginPrompt(opts.Output, flow)

	flowCtx, cancelFlow := context.WithDeadline(waitCtx, flow.ExpiresAt)
	defer cancelFlow()
	var result ssologin.Result
	if opts.Force {
		// --force は画面や挙動を確かめるためのやり直しなので 他のプロセスの更新で打ち切らない(D35)
		result, err = flow.Wait(flowCtx)
	} else {
		result, err = waitFlowOrOtherLogin(flowCtx, flow, tokenPath, before.ExpiresAt, opts.cacheWatchInterval)
	}
	if err != nil {
		return LoginResult{}, err
	}

	return finishLogin(waitCtx, session, profile, ssocache.StateOK, &result.ExpiresAt, deps)
}

// waitFlowOrOtherLogin は承認を待ちながらトークンキャッシュを読み直す
// 待ち始める前と違う有効なトークンが書かれたら 自分の承認を待たずにそれを使う(D35)
// 書き手は別のプロセス(エージェントのセッションごとの awsp mcp や aws sso login)で
// MCP の合流(D4)はプロセスをまたがないため ここで揃える
func waitFlowOrOtherLogin(
	ctx context.Context,
	flow *ssologin.Flow,
	tokenPath string,
	before time.Time,
	interval time.Duration,
) (ssologin.Result, error) {
	if interval <= 0 {
		interval = defaultCacheWatchInterval
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	type outcome struct {
		result ssologin.Result
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := flow.Wait(ctx)
		done <- outcome{result: result, err: err}
	}()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case o := <-done:
			return o.result, o.err
		case <-ticker.C:
			meta, err := ssocache.ReadTokenMeta(tokenPath)
			if err != nil || !meta.Exists || !meta.ExpiresAt.After(time.Now()) || meta.ExpiresAt.Equal(before) {
				continue
			}
			// 自分のフローを止め コールバックサーバーが閉じてから返す
			cancel()
			<-done
			return ssologin.Result{ExpiresAt: meta.ExpiresAt, HasRefreshToken: meta.HasRefreshToken}, nil
		}
	}
}

// dualStackState は OIDC エンドポイントを dual-stack にするかを決める(D37)
// AWS_USE_DUALSTACK_ENDPOINT があればそれに従い 無ければアクセスポータルの URL で決める
func dualStackState(session awsconfig.SSOSession, lookupEnv func(string) (string, bool)) aws.DualStackEndpointState {
	if value, ok := lookupEnv("AWS_USE_DUALSTACK_ENDPOINT"); ok {
		if enabled, err := strconv.ParseBool(value); err == nil {
			if enabled {
				return aws.DualStackEndpointStateEnabled
			}
			return aws.DualStackEndpointStateDisabled
		}
	}
	if session.DualStack() {
		return aws.DualStackEndpointStateEnabled
	}
	return aws.DualStackEndpointStateUnset
}

// refreshAccessToken は期限切れのアクセストークンを refreshToken で取り直す(D36)
// SDK / CLI が使うときと同じ更新(ssocreds.SSOTokenProvider)なので キャッシュも同じ形で書き戻る
func refreshAccessToken(ctx context.Context, client ssologin.OIDCClient, tokenPath string) (ssocache.TokenMeta, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	if _, err := ssocreds.NewSSOTokenProvider(client, tokenPath).RetrieveBearerToken(ctx); err != nil {
		return ssocache.TokenMeta{}, err
	}
	return ssocache.ReadTokenMeta(tokenPath)
}

func finishLogin(
	ctx context.Context,
	session awsconfig.SSOSession,
	profile string,
	state ssocache.EvaluationState,
	expiresAt *time.Time,
	deps LoginDeps,
) (LoginResult, error) {
	result := LoginResult{
		Status:        "ok",
		Message:       "SSO セッションは有効です",
		SchemaVersion: 1,
		Session:       session.DisplayName(),
		State:         state,
		ExpiresAt:     expiresAt,
	}

	return WithLoginIdentity(ctx, deps.AWS, profile, result)
}

// WithLoginIdentity は共有したセッション結果に呼び出し元の profile の identity を添える。
func WithLoginIdentity(ctx context.Context, client AWSIdentityClient, profile string, result LoginResult) (LoginResult, error) {
	if result.Identity != nil && result.Identity.Profile == profile {
		return result, nil
	}
	result.Identity = nil
	if profile == "" || client == nil {
		return result, nil
	}
	identity, err := Whoami(ctx, client, profile)
	if err != nil {
		return result, fmt.Errorf("ログイン後の identity 取得に失敗: %w", err)
	}
	result.Identity = &identity
	return result, nil
}

func printLoginPrompt(w io.Writer, flow *ssologin.Flow) {
	if w == nil {
		return
	}
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "ブラウザで承認してください:")
	_, _ = fmt.Fprintf(w, "  %s\n", flow.AuthorizationURL)
	if flow.UserCode != "" {
		_, _ = fmt.Fprintf(w, "  Code: %s\n", flow.UserCode)
	} else {
		_, _ = fmt.Fprintln(w, "  ブラウザで承認すると自動で戻ります")
	}
	if flow.BrowserErr != nil {
		_, _ = fmt.Fprintln(w, "ブラウザの自動起動を確認できませんでした。上記 URL を手動で開いてください")
	}
	_, _ = fmt.Fprintln(w)
}
