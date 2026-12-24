package awsconfig

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/config"
)

func TestProfiles(t *testing.T) {
	t.Parallel()

	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config")

	content := `[default]
region = ap-northeast-1

[profile dev]
region = ap-northeast-1

[sso-session example]
sso_start_url = https://example.awsapps.com/start

[profile prod]
region = us-east-1
`

	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatalf("config 作成に失敗: %v", err)
	}

	store := NewProfileStore(configPath)
	cfg, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("Load が失敗: %v", err)
	}
	got := make([]string, 0, len(cfg.Profiles))
	for _, profile := range cfg.Profiles {
		got = append(got, profile.Name)
	}

	want := []string{"dev", "prod"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Profiles が想定外\nwant=%v\ngot=%v", want, got)
	}
}

func TestProfileDetails(t *testing.T) {
	t.Parallel()

	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config")

	content := `[profile dev]
region = ap-northeast-1
output = json
sso_session = corp
sso_account_id = 123456789012
sso_role_name = AdministratorAccess

[profile prod]
role_arn = arn:aws:iam::123456789012:role/prod-role
source_profile = base
`

	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatalf("config 作成に失敗: %v", err)
	}

	store := NewProfileStore(configPath)
	cfg, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("Load が失敗: %v", err)
	}
	got := cfg.Profiles

	want := []Profile{
		{
			Name:         "dev",
			Region:       "ap-northeast-1",
			Output:       "json",
			SSOSession:   "corp",
			SSOAccountID: "123456789012",
			SSORoleName:  "AdministratorAccess",
		},
		{
			Name:          "prod",
			RoleARN:       "arn:aws:iam::123456789012:role/prod-role",
			SourceProfile: "base",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ProfileDetails が想定外\nwant=%+v\ngot=%+v", want, got)
	}
}

// 書き方の癖がある config でも SDK が実際に使う設定と同じ値を読む
// ずれると 一覧やコンソールの行き先が SDK の使うアカウントと食い違う
func TestLoad_ReadsSameValuesAsSDK(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"# 全体のコメント",
		"[default] # いつもの",
		"region = us-east-1",
		"sso_session = corp",
		"sso_account_id = 666666666666",
		"",
		"[sso-session corp] ; 会社の SSO",
		"sso_start_url = https://corp.awsapps.com/start/#/",
		"sso_region = us-west-2 # Identity Center のリージョン",
		"",
		"[profile dev]",
		"sso_role_name = DevRole",
		"region = us-west-2",
		"s3 =",
		"  region = ap-south-1",
		"  max_concurrent_requests = 20",
		"sso_account_id = 111111111111",
		"  sso_session = corp ; 会社の SSO",
		"",
		"[profile prod] # 本番",
		"sso_session: corp",
		"SSO_ACCOUNT_ID=222222222222",
		`sso_role_name = "ProdRole"`,
		"\t; 字下げしたコメント",
		"  region = ap-northeast-1",
		"",
		"  [ profile\tquoted ]  ",
		`sso_session = corp`,
		`sso_account_id = '333333333333'`,
		`sso_role_name = "Half`,
		"region = eu-west-1\t# タブの後ろのコメント",
		"",
		"[profile legacy]",
		"sso_start_url = https://legacy.awsapps.com/start",
		"sso_region = us-east-1",
		"sso_account_id = 444444444444",
		"sso_role_name = Legacy#Role",
		"",
		"[profile process]",
		"credential_process = /usr/local/bin/credentials --format json # 社内の道具",
		"",
		"[profile signin]",
		"login_session = arn:aws:iam::555555555555:user/me",
		"",
		"[profile \u00a0nbsp]",
		"\u00a0# SDK はコメントと見なさない:",
		"  region = ap-south-1",
		"",
		"[profile indented]",
		"  =",
		"  s3 = # 後で決める",
		"  sso_session = corp",
		"  sso_account_id = 777777777777",
		`  sso_role_name = "Role # 1"`,
		"  region = ap-east-1 # 香港",
		"",
		"[services local]",
		"region = should-be-ignored",
		"",
		"[profile dev]",
		"sso_role_name = Overridden",
	}, "\n")
	configPath := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatalf("config 作成に失敗: %v", err)
	}

	cfg, err := NewProfileStore(configPath).Load(context.Background())
	if err != nil {
		t.Fatalf("Load が失敗: %v", err)
	}
	names := make([]string, 0, len(cfg.Profiles))
	for _, profile := range cfg.Profiles {
		names = append(names, profile.Name)
		assertSameAsSDK(t, cfg, profile.Name)
	}
	if want := []string{"dev", "indented", "legacy", "process", "prod", "quoted", "signin", "\u00a0nbsp"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("profile の一覧が想定外: want=%v got=%v", want, names)
	}
	assertSameAsSDK(t, cfg, "default")
}

// SDK は [profile default] があれば 書いた順番によらず [default] を混ぜずに捨てる
func TestLoad_ProfileDefaultReplacesDefault(t *testing.T) {
	t.Parallel()

	const session = "[sso-session corp]\nsso_region = us-west-2\n"
	const plain = "[default]\nregion = us-east-1\nsso_session = corp\ncredential_daemon = sso.corp\n"
	const prefixed = "[profile default]\nregion = us-west-2\n"
	for _, content := range []string{session + plain + prefixed, session + prefixed + plain} {
		configPath := filepath.Join(t.TempDir(), "config")
		if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
			t.Fatalf("config 作成に失敗: %v", err)
		}
		cfg, err := NewProfileStore(configPath).Load(context.Background())
		if err != nil {
			t.Fatalf("Load が失敗: %v", err)
		}
		assertSameAsSDK(t, cfg, "default")
		if cfg.Sessions[0].Daemon {
			t.Error("捨てたはずの [default] の credential_daemon で daemon 管理と判定した")
		}
	}
}

// assertSameAsSDK は cfg から名前で引いた profile が SDK の読む値と同じかを確かめる
func assertSameAsSDK(t *testing.T, cfg Config, name string) {
	t.Helper()

	got, ok := cfg.Profile(name)
	if !ok {
		t.Fatalf("profile %s が見つからない", name)
	}
	sdk, err := config.LoadSharedConfigProfile(context.Background(), name, func(o *config.LoadSharedConfigOptions) {
		o.ConfigFiles = []string{cfg.Path}
		o.CredentialsFiles = []string{}
	})
	if err != nil {
		t.Fatalf("SDK が profile %s を読めない: %v", name, err)
	}
	want := Profile{
		Name: name, Region: sdk.Region,
		SSOSession: sdk.SSOSessionName, SSOStartURL: sdk.SSOStartURL, SSORegion: sdk.SSORegion,
		SSOAccountID: sdk.SSOAccountID, SSORoleName: sdk.SSORoleName,
		LoginSession: sdk.LoginSession != "", CredentialProcess: sdk.CredentialProcess != "",
	}
	if got != want {
		t.Errorf("profile %s が SDK と食い違う\nSDK=%+v\ngot=%+v", name, want, got)
	}
	if sdk.SSOSession != nil {
		session, _ := ResolveSession(got, cfg.Sessions)
		if session.StartURL != sdk.SSOSession.SSOStartURL || session.Region != sdk.SSOSession.SSORegion {
			t.Errorf("sso-session が SDK と食い違う\nSDK=%+v\ngot=%+v", *sdk.SSOSession, session)
		}
	}
}

func TestSSOSessions(t *testing.T) {
	t.Parallel()

	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config")

	content := `[sso-session corp]
sso_start_url = https://example.awsapps.com/start
sso_region = us-west-2
sso_registration_scopes = sso:account:access, sso:read

[sso-session no-scope]
sso_start_url = https://no-scope.awsapps.com/start
sso_region = ap-northeast-1

[profile dev]
sso_session = corp
sso_account_id = 123456789012
sso_role_name = AdministratorAccess
`

	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatalf("config 作成に失敗: %v", err)
	}

	store := NewProfileStore(configPath)
	cfg, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("Load が失敗: %v", err)
	}
	got := cfg.Sessions

	want := []SSOSession{
		{
			Name:               "corp",
			StartURL:           "https://example.awsapps.com/start",
			Region:             "us-west-2",
			RegistrationScopes: []string{"sso:account:access", "sso:read"},
			Profile:            "dev",
		},
		{
			Name:               "no-scope",
			StartURL:           "https://no-scope.awsapps.com/start",
			Region:             "ap-northeast-1",
			RegistrationScopes: []string{defaultSSORegistrationScope},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SSOSessions が想定外\nwant=%+v\ngot=%+v", want, got)
	}
}

func TestResolveSession(t *testing.T) {
	t.Parallel()

	sessions := []SSOSession{
		{
			Name:               "corp",
			StartURL:           "https://example.awsapps.com/start",
			Region:             "us-west-2",
			RegistrationScopes: []string{"sso:account:access"},
		},
	}

	t.Run("named session が見つかる", func(t *testing.T) {
		t.Parallel()
		profile := Profile{Name: "dev", SSOSession: "corp"}

		got, ok := ResolveSession(profile, sessions)
		if !ok {
			t.Fatal("ok が false")
		}
		if got.CacheKey() != "corp" || got.IsLegacy() {
			t.Fatalf("ResolveSession が想定外: %+v", got)
		}
	})

	t.Run("named session が config に無くても合成される", func(t *testing.T) {
		t.Parallel()
		profile := Profile{Name: "dev", SSOSession: "missing"}

		got, ok := ResolveSession(profile, sessions)
		if !ok {
			t.Fatal("ok が false")
		}
		if got.CacheKey() != "missing" {
			t.Fatalf("CacheKey が想定外: %s", got.CacheKey())
		}
	})

	t.Run("legacy profile は start URL をキーにする", func(t *testing.T) {
		t.Parallel()
		profile := Profile{
			Name:        "legacy-dev",
			SSOStartURL: "https://legacy.awsapps.com/start",
			SSORegion:   "ap-northeast-1",
		}

		got, ok := ResolveSession(profile, sessions)
		if !ok {
			t.Fatal("ok が false")
		}
		if !got.IsLegacy() {
			t.Fatal("IsLegacy が false")
		}
		if got.CacheKey() != "https://legacy.awsapps.com/start" {
			t.Fatalf("CacheKey が想定外: %s", got.CacheKey())
		}
	})

	t.Run("SSO を使わない profile は ok=false", func(t *testing.T) {
		t.Parallel()
		profile := Profile{Name: "static", RoleARN: "arn:aws:iam::123456789012:role/x", SourceProfile: "base"}

		_, ok := ResolveSession(profile, sessions)
		if ok {
			t.Fatal("SSO を使わない profile なのに ok=true")
		}
	})
}

// TestLoad_CredentialDaemon は SSO のトークンを AWS Credential Daemon が持つ sso-session の判定を固定する
// [sso-session] の credential_storage と profile の credential_daemon のどちらでも daemon になる
func TestLoad_CredentialDaemon(t *testing.T) {
	t.Parallel()

	configPath := filepath.Join(t.TempDir(), "config")
	content := `[sso-session stored]
sso_start_url = https://stored.awsapps.com/start
sso_region = us-east-1
credential_storage = daemon

[sso-session pointed]
sso_start_url = https://pointed.awsapps.com/start
sso_region = us-east-1
credential_storage = file

[sso-session files]
sso_start_url = https://files.awsapps.com/start
sso_region = us-east-1

[sso-session unlisted]
sso_start_url = https://unlisted.awsapps.com/start
sso_region = us-east-1

[default]
sso_session = unlisted
sso_account_id = 111122223333
sso_role_name = Dev
credential_daemon = sso.unlisted

[profile a]
sso_session = stored
sso_account_id = 111122223333
sso_role_name = Dev

[profile b]
sso_session = pointed
sso_account_id = 111122223333
sso_role_name = Dev
credential_daemon = sso.pointed

[profile c]
sso_session = pointed
sso_account_id = 444455556666
sso_role_name = ReadOnly

[profile d]
sso_session = files
sso_account_id = 111122223333
sso_role_name = Dev

[profile legacy]
sso_start_url = https://legacy.awsapps.com/start
sso_region = us-east-1
sso_account_id = 111122223333
sso_role_name = Dev
credential_daemon = sso.legacy
`
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatalf("config 作成に失敗: %v", err)
	}

	cfg, err := NewProfileStore(configPath).Load(context.Background())
	if err != nil {
		t.Fatalf("Load が失敗: %v", err)
	}

	gotSessions := map[string]bool{}
	for _, session := range cfg.Sessions {
		gotSessions[session.Name] = session.Daemon
	}
	wantSessions := map[string]bool{"stored": true, "pointed": true, "files": false, "unlisted": true}
	if !reflect.DeepEqual(gotSessions, wantSessions) {
		t.Fatalf("sso-session の Daemon が想定外\nwant=%v\ngot=%v", wantSessions, gotSessions)
	}

	// 同じセッションの profile は credential_daemon が無くても共有のセッションを daemon として扱う
	for _, profile := range cfg.Profiles {
		session, ok := ResolveSession(profile, cfg.Sessions)
		if !ok {
			t.Fatalf("profile %s の sso-session を解決できない", profile.Name)
		}
		want := profile.Name != "d"
		if session.Daemon != want {
			t.Errorf("profile %s の Daemon=%v want %v", profile.Name, session.Daemon, want)
		}
		if session.Profile != profile.Name {
			t.Errorf("profile %s から解決したセッションの Profile=%s", profile.Name, session.Profile)
		}
	}
}

func TestSSOSession_DualStack(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		startURL string
		want     bool
	}{
		{startURL: "https://ssoins-0123456789abcdef.portal.us-west-2.app.aws", want: true},
		{startURL: "https://ssoins-0123456789abcdef.portal.us-west-2.app.aws/", want: true},
		{startURL: "https://d-0123456789.awsapps.com/start", want: false},
		{startURL: "https://identitycenter.amazonaws.com/ssoins-0123456789abcdef", want: false},
		{startURL: "", want: false},
	} {
		if got := (SSOSession{StartURL: tc.startURL}).DualStack(); got != tc.want {
			t.Errorf("DualStack(%q)=%v want %v", tc.startURL, got, tc.want)
		}
	}
}
