package awscli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/smithy-go"

	"github.com/kagamirror123/awsp/internal/ssocache"
)

// STS が断る理由は キーが古い・権限が無い・呼びすぎで どれもログインでは直らない
func TestIsAuthRelatedError_RefusedBySTS(t *testing.T) {
	t.Parallel()

	for _, code := range []string{"ExpiredToken", "InvalidClientTokenId", "AccessDenied", "Throttling"} {
		if IsAuthRelatedError(fmt.Errorf("caller identity の取得に失敗: %w", &smithy.GenericAPIError{Code: code})) {
			t.Errorf("%s を認証エラーと判定した", code)
		}
	}
	if IsAuthRelatedError(nil) || IsAuthRelatedError(errors.New("token has expired")) {
		t.Error("型の無いエラーを認証エラーと判定した")
	}
}

// SDK が実際に返すエラーで判定を確かめる 文字列や型を手で作ると SDK の変更に気づけない
func TestIsAuthRelatedError_FromSDK(t *testing.T) {
	const expired = "2026-01-01T00:00:00Z"
	valid := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	refreshable := map[string]string{"refreshToken": "r", "clientId": "c", "clientSecret": "s", "registrationExpiresAt": valid}

	for _, tc := range []struct {
		name string
		// expiresAt が空なら トークンのキャッシュを置かない
		expiresAt string
		fields    map[string]string
		// status と body は SSO の API の応答 offline なら応答せずに接続を切る
		status  int
		body    string
		offline bool
		want    bool
	}{
		{name: "キャッシュが無い", want: true},
		{name: "期限切れで refreshToken が無い", expiresAt: expired, want: true},
		{name: "更新を拒否された", expiresAt: expired, fields: refreshable, status: http.StatusBadRequest, body: `{"__type":"InvalidGrantException","error":"invalid_grant"}`, want: true},
		{name: "クライアント登録が切れた", expiresAt: expired, fields: refreshable, status: http.StatusUnauthorized, body: `{"__type":"InvalidClientException","error":"invalid_client"}`, want: true},
		{name: "更新を呼びすぎだと断られた", expiresAt: expired, fields: refreshable, status: http.StatusBadRequest, body: `{"__type":"SlowDownException","error":"slow_down"}`},
		{name: "更新が AWS 側の障害で失敗した", expiresAt: expired, fields: refreshable, status: http.StatusInternalServerError, body: `{"__type":"InternalServerException"}`},
		{name: "更新の通信が切れた", expiresAt: expired, fields: refreshable, offline: true},
		{name: "期限内のトークンを無効にされた", expiresAt: valid, status: http.StatusUnauthorized, body: `{"__type":"UnauthorizedException","message":"Session token not found or invalid"}`, want: true},
		{name: "ロールの割り当てが無い", expiresAt: valid, status: http.StatusForbidden, body: `{"__type":"ForbiddenException","message":"No access"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				if tc.offline {
					panic(http.ErrAbortHandler)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			setSSOHome(t, server.URL)

			if tc.expiresAt != "" {
				token := map[string]string{"accessToken": "a", "expiresAt": tc.expiresAt}
				maps.Copy(token, tc.fields)
				writeSSOToken(t, "corp", token)
			}

			_, err := NewClient().CallerIdentity(t.Context(), "dev")
			if err == nil {
				t.Fatal("失敗するはずの呼び出しが成功した")
			}
			if got := IsAuthRelatedError(err); got != tc.want {
				t.Fatalf("want=%v got=%v: %v", tc.want, got, err)
			}
			if called := requests.Load() > 0; called != (tc.offline || tc.status != 0) {
				t.Fatalf("SDK の要求がテスト用のサーバーに来ていない(called=%v): %v", called, err)
			}
		})
	}
}

// setSSOHome は SSO の profile dev を持つ一時 HOME を作り SDK の向き先を endpoint にする
func setSSOHome(t *testing.T, endpoint string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, "config")
	content := `[profile dev]
region = us-west-2
sso_session = corp
sso_account_id = 111122223333
sso_role_name = Dev
[sso-session corp]
sso_start_url = https://example.awsapps.com/start
sso_region = us-west-2
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"AWS_PROFILE", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_CA_BUNDLE",
		// 残っていると 下の向き先が効かず 本物の AWS に出る
		"AWS_IGNORE_CONFIGURED_ENDPOINT_URLS",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("AWS_CONFIG_FILE", path)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(home, "credentials"))
	// SDK が SSO の認証情報を取るときは AWS_ENDPOINT_URL を見ないので サービスごとに向ける
	for _, name := range []string{"AWS_ENDPOINT_URL_SSO", "AWS_ENDPOINT_URL_SSO_OIDC", "AWS_ENDPOINT_URL_STS"} {
		t.Setenv(name, endpoint)
	}
	// 失敗を確かめるテストなので 再試行で待たない
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
}

func writeSSOToken(t *testing.T, key string, token map[string]string) {
	t.Helper()
	dir, err := ssocache.DefaultCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(token)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ssocache.TokenPath(dir, key), data, 0o600); err != nil {
		t.Fatal(err)
	}
}
