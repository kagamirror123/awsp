package awsp

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kagamirror123/awsp/internal/awscli"
	"github.com/kagamirror123/awsp/internal/awsconfig"
	"github.com/kagamirror123/awsp/internal/ssocache"
	"github.com/kagamirror123/awsp/internal/ssologin"
)

// daemon が持つセッションに ~/.aws/sso/cache の古いトークンが残っていても 有効と見なさないことを各テストで確かめる(D42)
const staleValidToken = `{"expiresAt": "2026-09-16T13:00:00Z", "refreshToken": "dummy"}` //nolint:gosec // テスト用のダミーのキャッシュ

var daemonNow = time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)

func TestLogin_CredentialDaemonRefusesWithoutTouchingCache(t *testing.T) {
	t.Parallel()

	cacheDir := t.TempDir()
	writeTokenFixture(t, cacheDir, "corp", staleValidToken)
	before, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatalf("cache dir を読めない: %v", err)
	}

	aws := &stubAWSClient{identity: awscli.Identity{Account: "1", UserID: "u", ARN: "a"}}
	session := awsconfig.SSOSession{Name: "corp", Region: "us-east-1", Daemon: true}
	_, err = Login(context.Background(), session, "dev", LoginDeps{AWS: aws}, LoginOptions{
		CacheDir: cacheDir,
		Now:      func() time.Time { return daemonNow },
		NewOIDCClient: func(string) ssologin.OIDCClient {
			t.Fatal("daemon のセッションで OIDC クライアントを作った")
			return nil
		},
	})
	if !errors.Is(err, ErrCredentialDaemon) {
		t.Fatalf("ErrCredentialDaemon で断っていない: %v", err)
	}
	if !strings.Contains(err.Error(), "aws sso login --profile dev") {
		t.Fatalf("AWS CLI の案内が無い: %v", err)
	}
	if len(aws.calledProfiles) != 0 {
		t.Fatalf("古いキャッシュで identity を確かめた: %v", aws.calledProfiles)
	}
	after, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatalf("cache dir を読めない: %v", err)
	}
	if len(after) != len(before) {
		t.Fatalf("キャッシュに書いた: before=%d after=%d", len(before), len(after))
	}
}

func TestDaemonLoginErrorNamesSessionWithoutProfile(t *testing.T) {
	t.Parallel()

	err := daemonLoginError(awsconfig.SSOSession{Name: "corp", Daemon: true}, "")
	if !strings.Contains(err.Error(), "aws sso login --sso-session corp") {
		t.Fatalf("sso-session 名での案内になっていない: %v", err)
	}
}

func TestBuildProfileList_CredentialDaemonIgnoresStaleCache(t *testing.T) {
	t.Parallel()

	cacheDir := t.TempDir()
	writeTokenFixture(t, cacheDir, "corp", staleValidToken)

	profiles := []awsconfig.Profile{
		{Name: "dev", SSOSession: "corp", SSOAccountID: "111122223333", SSORoleName: "Dev"},
	}
	sessions := []awsconfig.SSOSession{{Name: "corp", Daemon: true}}

	list, err := BuildProfileList(awsconfig.Config{Profiles: profiles, Sessions: sessions}, ProfileListOptions{
		SSOCacheDir: cacheDir,
		CLICacheDir: t.TempDir(),
		Now:         daemonNow,
	})
	if err != nil {
		t.Fatalf("BuildProfileList が失敗: %v", err)
	}
	got := list.Profiles[0]
	if got.SessionState != "" || got.SessionExpiresAt != nil || !got.InDaemon {
		t.Fatalf("daemon の profile に古いキャッシュの状態が載った: %+v", got)
	}
}

func TestBuildStatusReport_CredentialDaemonExcluded(t *testing.T) {
	t.Parallel()

	cacheDir := t.TempDir()
	writeTokenFixture(t, cacheDir, "daemon-sso", staleValidToken)
	writeTokenFixture(t, cacheDir, "file-sso", staleValidToken)

	profiles := []awsconfig.Profile{
		{Name: "a", SSOSession: "daemon-sso"},
		{Name: "b", SSOSession: "file-sso"},
	}
	sessions := []awsconfig.SSOSession{
		{Name: "daemon-sso", Daemon: true},
		{Name: "file-sso"},
	}

	report, err := BuildStatusReport(awsconfig.Config{Profiles: profiles, Sessions: sessions}, StatusOptions{CacheDir: cacheDir, Now: daemonNow})
	if err != nil {
		t.Fatalf("BuildStatusReport が失敗: %v", err)
	}
	names := make([]string, 0, len(report.Sessions))
	for _, s := range report.Sessions {
		names = append(names, s.Name)
	}
	if !reflect.DeepEqual(names, []string{"file-sso"}) || report.Overall != ssocache.StateOK {
		t.Fatalf("daemon のセッションが判定に入った: overall=%s sessions=%v", report.Overall, names)
	}
}

func TestDaemonIdentityError(t *testing.T) {
	t.Parallel()

	profiles := []awsconfig.Profile{
		{Name: "daemon", SSOSession: "corp"},
		{Name: "role", SourceProfile: "daemon"},
		{Name: "cycle", SourceProfile: "cycle"},
		{Name: "files", SSOSession: "other"},
		{Name: "legacy", SSOStartURL: "https://legacy.awsapps.com/start", CredentialDaemon: true},
		{Name: "process"},
	}
	sessions := []awsconfig.SSOSession{{Name: "corp", Daemon: true}, {Name: "other"}}

	for _, tc := range []struct {
		profile string
		daemon  bool
	}{
		{profile: "daemon", daemon: true},
		{profile: "role", daemon: true},
		{profile: "cycle", daemon: false},
		{profile: "legacy", daemon: true},
		{profile: "files", daemon: false},
		// credential_process だけの profile は SDK がそのまま読める
		{profile: "process", daemon: false},
		{profile: "missing", daemon: false},
	} {
		err := DaemonIdentityError(awsconfig.Config{Profiles: profiles, Sessions: sessions}, tc.profile)
		if errors.Is(err, ErrCredentialDaemon) != tc.daemon {
			t.Errorf("profile %s: err=%v want daemon=%v", tc.profile, err, tc.daemon)
		}
		if tc.daemon && !strings.Contains(err.Error(), "aws sts get-caller-identity --profile "+tc.profile) {
			t.Errorf("profile %s: AWS CLI の案内が無い: %v", tc.profile, err)
		}
	}
}
