package awsp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/credentials/ssocreds"

	"github.com/kagamirror123/awsp/internal/awscli"
	"github.com/kagamirror123/awsp/internal/awsconfig"
)

// どの得かたの profile でも 失敗したら次に打つコマンドを案内する ログインで直らない失敗では案内しない
func TestWhoami(t *testing.T) {
	t.Parallel()

	expired := &ssocreds.TokenExpiredError{}
	network := errors.New("dial tcp: i/o timeout")
	for _, tc := range []struct {
		name    string
		profile string
		err     error
		// wantGuide は空なら成功か 元のエラーのまま
		wantGuide string
		wantCalls int
	}{
		{name: "成功", profile: "sso", wantCalls: 1},
		{name: "SSO の失効", profile: "sso", err: expired, wantGuide: "'awsp login sso'", wantCalls: 1},
		{name: "認証元の SSO の失効", profile: "role", err: expired, wantGuide: "'awsp login role'", wantCalls: 1},
		{name: "通信の失敗", profile: "sso", err: network, wantCalls: 1},
		{name: "SSO を使わない profile の失効", profile: "static", err: expired, wantCalls: 1},
		{name: "aws login の失敗", profile: "signin", err: network, wantGuide: "'aws login --profile signin'", wantCalls: 1},
		{name: "daemon", profile: "daemon-role", wantGuide: "'aws sts get-caller-identity --profile daemon-role'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			client := &stubAWSClient{identity: awscli.Identity{Account: "123"}, callerErrOnce: tc.err}
			identity, err := Whoami(context.Background(), credentialSourceConfig, client, tc.profile)
			if len(client.calledProfiles) != tc.wantCalls {
				t.Fatalf("STS の呼び出し=%v want %d 回", client.calledProfiles, tc.wantCalls)
			}
			if tc.err == nil && tc.wantGuide == "" {
				if err != nil || identity.Profile != tc.profile || identity.Account != "123" {
					t.Fatalf("identity=%+v err=%v", identity, err)
				}
				return
			}
			if err == nil || tc.err != nil && !errors.Is(err, tc.err) {
				t.Fatalf("元のエラーが失われた: %v", err)
			}
			if tc.wantGuide == "" && strings.Contains(err.Error(), "login") || !strings.Contains(err.Error(), tc.wantGuide) {
				t.Fatalf("案内が想定外: %v want %q", err, tc.wantGuide)
			}
		})
	}
}

func TestEnsureIdentity(t *testing.T) {
	t.Parallel()

	expired := &ssocreds.TokenExpiredError{}
	network := errors.New("dial tcp: i/o timeout")
	loginErr := errors.New("ログインの開始に失敗")
	for _, tc := range []struct {
		name    string
		profile string
		// stsErr は最初の確認で返るエラー
		stsErr   error
		loginErr error
		// wantLogin はログインするセッション 空ならログインしない
		wantLogin string
		wantErr   error
	}{
		{name: "使える", profile: "sso"},
		{name: "SSO の失効", profile: "sso", stsErr: expired, wantLogin: "corp"},
		{name: "認証元の SSO の失効", profile: "role", stsErr: expired, wantLogin: "corp"},
		{name: "ログインの失敗", profile: "sso", stsErr: expired, loginErr: loginErr, wantLogin: "corp", wantErr: loginErr},
		{name: "通信の失敗", profile: "sso", stsErr: network, wantErr: network},
		{name: "SSO を使わない profile の失効", profile: "static", stsErr: expired, wantErr: expired},
		{name: "daemon", profile: "daemon-sso", wantErr: ErrCredentialDaemon},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			client := &stubAWSClient{identity: awscli.Identity{Account: "123"}, callerErrOnce: tc.stsErr}
			loggedIn := ""
			login := func(_ context.Context, session awsconfig.SSOSession, profile string) (LoginResult, error) {
				loggedIn = session.CacheKey()
				return LoginResult{Identity: &awscli.Identity{Profile: profile, Account: "123"}}, tc.loginErr
			}
			identity, err := EnsureIdentity(context.Background(), credentialSourceConfig, client, login, tc.profile)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err=%v want %v", err, tc.wantErr)
			}
			if err == nil && (identity.Profile != tc.profile || identity.Account != "123") {
				t.Fatalf("identity=%+v", identity)
			}
			if loggedIn != tc.wantLogin {
				t.Fatalf("ログイン=%q want %q", loggedIn, tc.wantLogin)
			}
		})
	}
}
