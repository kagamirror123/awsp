package ssologin

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	"github.com/kagamirror123/awsp/internal/awsconfig"
)

// setAWSConfig は SDK が読む設定を一時ファイルだけにする settings は [profile dev] に足す行
func setAWSConfig(t *testing.T, settings string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("[sso-session corp]\nsso_region = us-west-2\n[profile dev]\n"+settings+"\n"), 0o600); err != nil {
		t.Fatalf("config 作成に失敗: %v", err)
	}
	t.Setenv("AWS_CONFIG_FILE", path)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", os.DevNull)
	for _, key := range []string{
		"AWS_PROFILE", "AWS_CA_BUNDLE", "AWS_USE_DUALSTACK_ENDPOINT", "AWS_USE_FIPS_ENDPOINT",
		"AWS_ENDPOINT_URL", "AWS_ENDPOINT_URL_SSO_OIDC", "AWS_IGNORE_CONFIGURED_ENDPOINT_URLS",
	} {
		// t.Setenv は終わったあとに元の値へ戻すために使う
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
}

// 認可 URL と API の接続先は 設定・環境変数・アクセスポータルの URL から SDK の規則で決まる
func TestNewClient_Endpoint(t *testing.T) {
	const (
		standard  = "https://oidc.us-west-2.amazonaws.com"
		dualStack = "https://oidc.us-west-2.api.aws"
		appAWS    = "https://ssoins-0123456789abcdef.portal.us-west-2.app.aws"
	)
	for _, tc := range []struct {
		name     string
		startURL string
		region   string
		settings string
		// unused は どの profile も使わないセッション
		unused bool
		env    map[string]string
		want   string
	}{
		{name: "既定", want: standard},
		{name: "中国リージョン", region: "cn-north-1", want: "https://oidc.cn-north-1.amazonaws.com.cn"},
		{name: "app.aws のポータルは dual-stack", startURL: appAWS, want: dualStack},
		{name: "profile で dual-stack にする", settings: "use_dualstack_endpoint = true", want: dualStack},
		{name: "環境変数で dual-stack にする", env: map[string]string{"AWS_USE_DUALSTACK_ENDPOINT": "true"}, want: dualStack},
		{name: "環境変数で dual-stack をやめる", startURL: appAWS, env: map[string]string{"AWS_USE_DUALSTACK_ENDPOINT": "false"}, want: standard},
		{name: "SSO の接続先を変える", env: map[string]string{"AWS_ENDPOINT_URL_SSO_OIDC": "http://127.0.0.1:1/"}, want: "http://127.0.0.1:1"},
		{
			name: "app.aws のポータルでも 設定で選んだ接続先をそのまま使う", startURL: appAWS,
			settings: "services = oidc\n[services oidc]\nsso_oidc =\n  endpoint_url = " + dualStack, want: dualStack,
		},
		{name: "app.aws のポータルでも 環境変数で選んだ接続先をそのまま使う", startURL: appAWS, env: map[string]string{"AWS_ENDPOINT_URL_SSO_OIDC": "http://127.0.0.1:1"}, want: "http://127.0.0.1:1"},
		{name: "全サービスの接続先は SSO には使わない", env: map[string]string{"AWS_ENDPOINT_URL": "http://127.0.0.1:1"}, want: standard},
		{name: "AWS_PROFILE の profile が config に無い", env: map[string]string{"AWS_PROFILE": "missing"}, want: standard},
		{
			name: "どの profile も使わず AWS_PROFILE の profile も無ければ環境変数に従う", unused: true,
			env: map[string]string{"AWS_PROFILE": "missing", "AWS_USE_DUALSTACK_ENDPOINT": "true"}, want: dualStack,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setAWSConfig(t, tc.settings)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			session := testSession()
			if !tc.unused {
				session.Profile = "dev"
			}
			if tc.startURL != "" {
				session.StartURL = tc.startURL
			}
			if tc.region != "" {
				session.Region = tc.region
			}

			client, err := NewClient(t.Context(), session)
			if err != nil {
				t.Fatalf("NewClient が失敗: %v", err)
			}
			got, err := authorizeBaseURL(t.Context(), client.Options())
			if err != nil || got != tc.want {
				t.Fatalf("認可 URL の接続先=%s err=%v want %s", got, err, tc.want)
			}
		})
	}
}

// 設定を読んだ profile は awsp が選ぶことがあるので 読めなければ名前を伝える
func TestNewClient_BrokenProfileIsNamed(t *testing.T) {
	setAWSConfig(t, "role_arn = arn:aws:iam::111122223333:role/x\nsource_profile = missing")
	session := testSession()
	session.Profile = "dev"
	if _, err := NewClient(t.Context(), session); err == nil || !strings.Contains(err.Error(), `profile "dev"`) {
		t.Fatalf("壊れた profile の名前が分からない: %v", err)
	}
}

// 通信を検査するプロキシが証明書を差し替える環境でも CA を設定してあればログインできる
func TestNewClient_UsesCABundle(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"clientId":"client-id","clientSecret":"client-secret"}`))
	}))
	defer server.Close()
	bundle := filepath.Join(t.TempDir(), "ca.pem")
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(bundle, certificate, 0o600); err != nil {
		t.Fatalf("証明書を書けません: %v", err)
	}

	register := func(profile, settings string, env map[string]string) (string, error) {
		setAWSConfig(t, settings)
		t.Setenv("AWS_ENDPOINT_URL_SSO_OIDC", server.URL)
		for key, value := range env {
			t.Setenv(key, value)
		}
		client, err := NewClient(t.Context(), awsconfig.SSOSession{Name: "corp", Region: "us-west-2", Profile: profile})
		if err != nil {
			t.Fatalf("NewClient が失敗: %v", err)
		}
		output, err := client.RegisterClient(t.Context(), &ssooidc.RegisterClientInput{
			ClientName: aws.String("awsp"), ClientType: aws.String("public"),
		})
		if err != nil {
			return "", err
		}
		return aws.ToString(output.ClientId), nil
	}

	if _, err := register("dev", "", nil); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("知らない証明書を受け入れた: %v", err)
	}
	if id, err := register("dev", "ca_bundle = "+bundle, nil); err != nil || id != "client-id" {
		t.Fatalf("ca_bundle が効いていない: id=%s err=%v", id, err)
	}
	// どの profile も使わず AWS_PROFILE の profile も無いセッション
	env := map[string]string{"AWS_PROFILE": "missing", "AWS_CA_BUNDLE": bundle}
	if id, err := register("", "", env); err != nil || id != "client-id" {
		t.Fatalf("AWS_CA_BUNDLE が効いていない: id=%s err=%v", id, err)
	}
}
