package awsp

import (
	"errors"
	"strings"
	"testing"

	"github.com/kagamirror123/awsp/internal/awsconfig"
)

// credentialSourceConfig は認証情報の得かたを網羅した config
var credentialSourceConfig = awsconfig.Config{
	Profiles: []awsconfig.Profile{
		{Name: "sso", SSOSession: "corp"},
		{Name: "role", RoleARN: "arn:aws:iam::111122223333:role/x", SourceProfile: "sso"},
		{Name: "role-of-role", RoleARN: "arn:aws:iam::111122223333:role/y", SourceProfile: "role"},
		// SDK は source_profile を自分の SSO より先に使う
		{Name: "role-with-sso", SSOSession: "other", RoleARN: "arn:aws:iam::111122223333:role/z", SourceProfile: "sso"},
		{Name: "self", SSOSession: "corp", RoleARN: "arn:aws:iam::111122223333:role/x", SourceProfile: "self"},
		{Name: "loop-a", SSOSession: "corp", RoleARN: "arn:aws:iam::111122223333:role/x", SourceProfile: "loop-b"},
		{Name: "loop-b", RoleARN: "arn:aws:iam::111122223333:role/x", SourceProfile: "loop-a"},
		{Name: "role-of-keys", RoleARN: "arn:aws:iam::111122223333:role/x", SourceProfile: "only-in-credentials"},
		{Name: "static"},
		{Name: "signin", LoginSession: true},
		{Name: "daemon-sso", SSOSession: "sealed"},
		{Name: "daemon-role", RoleARN: "arn:aws:iam::111122223333:role/x", SourceProfile: "daemon-sso"},
		// SDK は credential_process より SSO を先に使うので 足しても daemon の認証情報を読めない
		{Name: "daemon-sso-process", SSOSession: "sealed", CredentialProcess: true},
		{Name: "daemon-legacy", SSOStartURL: "https://legacy.awsapps.com/start", CredentialDaemon: "sso.legacy"},
		{Name: "daemon-signin", CredentialDaemon: "login.111122223333-role-Dev"},
		{Name: "daemon-signin-role", RoleARN: "arn:aws:iam::111122223333:role/x", SourceProfile: "daemon-signin"},
		// daemon を知らない AWS CLI でログインし直すと login_session が戻る SDK はそちらを先に使う
		{Name: "daemon-signin-process", CredentialDaemon: "login.111122223333-role-Dev", LoginSession: true, CredentialProcess: true},
		{Name: "daemon-keys", CredentialDaemon: "keys.daemon-keys"},
		{Name: "daemon-keys-process", CredentialDaemon: "keys.daemon-keys-process", CredentialProcess: true},
	},
	Sessions: []awsconfig.SSOSession{{Name: "corp"}, {Name: "other"}, {Name: "sealed", Daemon: true}},
}

func TestResolveCredentialSource(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		profile string
		source  string
		session string
		daemon  bool
		command string
	}{
		{profile: "sso", source: "sso", session: "corp", command: "aws sso login --profile sso"},
		{profile: "role", source: "sso", session: "corp", command: "aws sso login --profile sso"},
		{profile: "role-of-role", source: "sso", session: "corp", command: "aws sso login --profile sso"},
		{profile: "role-with-sso", source: "sso", session: "corp", command: "aws sso login --profile sso"},
		{profile: "self", source: "self", session: "corp", command: "aws sso login --profile self"},
		{profile: "loop-a", source: "loop-a", session: "corp", command: "aws sso login --profile loop-a"},
		{profile: "loop-b", source: "loop-b"},
		{profile: "role-of-keys", source: "only-in-credentials"},
		{profile: "static", source: "static"},
		{profile: "missing", source: "missing"},
		{profile: "signin", source: "signin", command: "aws login --profile signin"},
		{profile: "daemon-sso", source: "daemon-sso", session: "sealed", daemon: true, command: "aws sso login --profile daemon-sso"},
		{profile: "daemon-role", source: "daemon-sso", session: "sealed", daemon: true, command: "aws sso login --profile daemon-sso"},
		{profile: "daemon-sso-process", source: "daemon-sso-process", session: "sealed", daemon: true, command: "aws sso login --profile daemon-sso-process"},
		{profile: "daemon-legacy", source: "daemon-legacy", session: "https://legacy.awsapps.com/start", daemon: true, command: "aws sso login --profile daemon-legacy"},
		{profile: "daemon-signin", source: "daemon-signin", daemon: true, command: "aws login --profile daemon-signin"},
		{profile: "daemon-signin-role", source: "daemon-signin", daemon: true, command: "aws login --profile daemon-signin"},
		{profile: "daemon-signin-process", source: "daemon-signin-process", daemon: true, command: "aws login --profile daemon-signin-process"},
		{profile: "daemon-keys", source: "daemon-keys", daemon: true},
		{profile: "daemon-keys-process", source: "daemon-keys-process"},
	} {
		t.Run(tc.profile, func(t *testing.T) {
			t.Parallel()

			got := resolveCredentialSource(credentialSourceConfig, tc.profile)
			session := ""
			if got.session != nil {
				session = got.session.CacheKey()
			}
			if got.Name != tc.source || session != tc.session {
				t.Errorf("認証元=%s セッション=%s want %s %s", got.Name, session, tc.source, tc.session)
			}
			if got.inDaemon() != tc.daemon {
				t.Errorf("inDaemon=%v want %v", got.inDaemon(), tc.daemon)
			}
			if command := got.awsCLILoginCommand(); command != tc.command {
				t.Errorf("ログインのコマンド=%q want %q", command, tc.command)
			}
			if err := DaemonIdentityError(credentialSourceConfig, tc.profile); errors.Is(err, ErrCredentialDaemon) != tc.daemon {
				t.Errorf("DaemonIdentityError=%v want daemon=%v", err, tc.daemon)
			}
		})
	}
}

// role を引き受ける profile を指定したら 認証元の SSO セッションへログインし 確認は指定した profile で行う
func TestResolveLoginSession_FollowsSourceProfile(t *testing.T) {
	t.Parallel()

	session, profile, err := ResolveLoginSession(LoginTarget{Profile: "role-of-role"}, credentialSourceConfig)
	if err != nil {
		t.Fatalf("ResolveLoginSession が失敗: %v", err)
	}
	if session.CacheKey() != "corp" || session.Profile != "sso" || profile != "role-of-role" {
		t.Fatalf("session=%+v profile=%s", session, profile)
	}
}

func TestResolveLoginSession_ProfileWithoutSSO(t *testing.T) {
	t.Parallel()

	for profile, want := range map[string]string{
		"static":             "awsp whoami static",
		"role-of-keys":       "awsp whoami role-of-keys",
		"signin":             "aws login --profile signin",
		"daemon-signin-role": "aws login --profile daemon-signin",
	} {
		_, _, err := ResolveLoginSession(LoginTarget{Profile: profile}, credentialSourceConfig)
		if err == nil || !strings.Contains(err.Error(), "SSO を使って") || !strings.Contains(err.Error(), want) {
			t.Errorf("profile %s: 次に打つコマンド %q の案内が無い: %v", profile, want, err)
		}
	}
}
