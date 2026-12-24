package cmd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kagamirror123/awsp/internal/awsp"
	"github.com/kagamirror123/awsp/internal/ssocache"
)

// このファイルのテストは awsp を別のプロセスとして起動し 偽の AWS に向けて入口から出口まで流す
// 標準出力・標準エラー・終了コードと 呼んだ API の順番を確かめる

// asCLI は テストのバイナリを awsp として動かす印の環境変数 子や孫のプロセスにも引き継がれる
// 起動した名前だけで見分けると リンクの先(テストのバイナリ)の名前で呼ばれたときに テスト全体を起動し直し続ける
const asCLI = "AWSP_TEST_AS_CLI"

// TestMain は テストのバイナリを awsp とブラウザの代わりにも使う(cliEnv が別名のリンクを作る)
func TestMain(m *testing.M) {
	if os.Getenv(asCLI) == "" {
		os.Exit(m.Run())
	}
	switch filepath.Base(os.Args[0]) {
	case "open", "xdg-open":
		// 認可 URL を開くと 承認したものとしてコールバックへ転送される
		resp, err := http.Get(os.Args[1]) //nolint:gosec,noctx // 偽の AWS の URL だけを開く
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		_ = resp.Body.Close()
	default:
		os.Exit(Execute())
	}
}

// 本物と取り違えない偽の値 どの出力にも出てはいけない
const (
	fakeToken  = "FAKE-SSO-TOKEN" //nolint:gosec // 偽の値
	fakeSecret = "FAKE-SECRET"
)

const cliConfig = `[sso-session corp]
sso_start_url = https://example.awsapps.com/start
sso_region = us-west-2

[profile dev]
sso_session = corp
sso_account_id = 111122223333
sso_role_name = Dev
region = us-west-2

[profile admin]
role_arn = arn:aws:iam::111122223333:role/Admin
source_profile = dev
region = us-west-2

[default]
sso_session = corp
sso_account_id = 111122223333
sso_role_name = Default
region = us-west-2

[profile ops]
role_arn = arn:aws:iam::111122223333:role/Ops
source_profile = default
region = us-west-2
`

// cliEnv は awsp を動かす一時的な HOME と偽の AWS
type cliEnv struct {
	home string
	bin  string
	aws  *fakeAWS
	url  string
}

func newCLIEnv(t *testing.T) *cliEnv {
	t.Helper()

	env := &cliEnv{home: t.TempDir(), bin: t.TempDir(), aws: &fakeAWS{}}
	server := httptest.NewServer(env.aws)
	t.Cleanup(server.Close)
	env.url = server.URL

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"awsp", "open", "xdg-open"} {
		if err := os.Symlink(self, filepath.Join(env.bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	env.write(t, ".aws/config", cliConfig)
	return env
}

func (e *cliEnv) write(t *testing.T, name string, content string) {
	t.Helper()

	path := filepath.Join(e.home, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeToken は sso-session corp のトークンキャッシュを置く
func (e *cliEnv) writeToken(t *testing.T, expiresAt time.Time) {
	t.Helper()

	e.write(t, filepath.Join(".aws/sso/cache", filepath.Base(ssocache.TokenPath("", "corp"))), fmt.Sprintf(
		`{"startUrl":"https://example.awsapps.com/start","region":"us-west-2","accessToken":%q,"expiresAt":%q,"clientId":"client","clientSecret":%q,"refreshToken":%q}`,
		fakeToken, expiresAt.UTC().Format(time.RFC3339), fakeSecret, fakeToken,
	))
}

// command は awsp を起動する準備をする extraEnv は KEY=値
func (e *cliEnv) command(t *testing.T, extraEnv []string, args ...string) *exec.Cmd {
	t.Helper()

	command := exec.CommandContext(t.Context(), filepath.Join(e.bin, "awsp"), args...) //nolint:gosec // 自分のテストのバイナリ
	command.Env = append([]string{
		asCLI + "=1",
		"HOME=" + e.home,
		"PATH=" + e.bin + ":/usr/bin:/bin",
		"AWS_ENDPOINT_URL_SSO_OIDC=" + e.url,
		"AWS_ENDPOINT_URL_SSO=" + e.url,
		"AWS_ENDPOINT_URL_STS=" + e.url,
		"AWS_EC2_METADATA_DISABLED=true",
		"AWS_MAX_ATTEMPTS=1",
		// go test -race のバイナリは 終了のたびに既定で 1 秒待つ
		"GORACE=atexit_sleep_ms=0",
	}, extraEnv...)
	return command
}

type cliResult struct {
	stdout, stderr string
	code           int
	// calls は この実行が呼んだ API
	calls []string
}

func (e *cliEnv) run(t *testing.T, extraEnv []string, args ...string) cliResult {
	t.Helper()

	e.aws.takeCalls()
	command := e.command(t, extraEnv, args...)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatalf("awsp を起動できない: %v", err)
	}

	result := cliResult{stdout.String(), stderr.String(), command.ProcessState.ExitCode(), e.aws.takeCalls()}
	if output := result.stdout + result.stderr; strings.Contains(output, fakeToken) || strings.Contains(output, fakeSecret) {
		t.Errorf("トークンか秘密の値が出力に載った: %s", output)
	}
	// 案内や進捗が標準出力に混ざると 読む側が JSON として読めない
	if slices.Contains(args, "--json") && result.code == 0 && !json.Valid(stdout.Bytes()) {
		t.Errorf("%v の標準出力が JSON ではない: %s", args, result.stdout)
	}
	return result
}

// fakeAWS は OIDC・SSO・STS の代わりに答え 呼ばれた API を記録する
// 認証情報のアクセスキーにロール名を入れて返すので STS はどの認証情報で呼ばれたかを答えられる
type fakeAWS struct {
	// refreshError は refreshToken での更新に返すエラー 空なら成功する
	refreshError string

	mu    sync.Mutex
	calls []string
}

func (f *fakeAWS) takeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}

var signerPattern = regexp.MustCompile(`Credential=AKID([^/]+)/`)

func (f *fakeAWS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	signer := ""
	if m := signerPattern.FindStringSubmatch(r.Header.Get("Authorization")); m != nil {
		signer = m[1]
	}

	var call, response string
	switch r.URL.Path {
	case "/client/register":
		call = "RegisterClient"
		response = fmt.Sprintf(`{"clientId":"client","clientSecret":%q,"clientSecretExpiresAt":4102444800}`, fakeSecret)
	case "/authorize":
		call = "authorize"
		query := r.URL.Query()
		//nolint:gosec // awsp のコールバックへ戻すだけの偽のサーバー
		http.Redirect(w, r, query.Get("redirect_uri")+"?code=code&state="+url.QueryEscape(query.Get("state")), http.StatusFound)
	case "/token":
		var input struct{ GrantType string }
		_ = json.Unmarshal(body, &input)
		call = "CreateToken(" + input.GrantType + ")"
		if input.GrantType == "refresh_token" && f.refreshError != "" {
			status := http.StatusBadRequest
			if f.refreshError == "InternalServerException" {
				status = http.StatusInternalServerError
			}
			w.Header().Set("X-Amzn-ErrorType", f.refreshError)
			w.WriteHeader(status)
			response = `{"error":"refused"}`
			break
		}
		response = fmt.Sprintf(`{"accessToken":%q,"refreshToken":%q,"expiresIn":3600}`, fakeToken, fakeToken)
	case "/federation/credentials":
		role := r.URL.Query().Get("role_name")
		call = "GetRoleCredentials(" + role + ")"
		response = fmt.Sprintf(
			`{"roleCredentials":{"accessKeyId":"AKID%s","secretAccessKey":%q,"sessionToken":%q,"expiration":4102444800000}}`,
			role, fakeSecret, fakeToken,
		)
	default:
		call, response = f.sts(signer, string(body))
		if signer == "Disabled" {
			w.WriteHeader(http.StatusForbidden)
			response = `<ErrorResponse><Error><Code>InvalidClientTokenId</Code></Error></ErrorResponse>`
		}
	}

	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
	_, _ = io.WriteString(w, response) //nolint:gosec // 読むのは awsp だけ
}

func (f *fakeAWS) sts(signer string, body string) (call string, response string) {
	input, _ := url.ParseQuery(body)
	action := input.Get("Action")
	call = signer + ": " + action
	// 絞った認証情報は + を足した名前にする ロールは変わらない
	arn := "arn:aws:sts::111122223333:assumed-role/" + strings.TrimRight(signer, "+") + "/me"
	credentials := func(role string) string {
		return fmt.Sprintf(
			`<Credentials><AccessKeyId>AKID%s</AccessKeyId><SecretAccessKey>%s</SecretAccessKey><SessionToken>%s</SessionToken><Expiration>2100-01-01T00:00:00Z</Expiration></Credentials>`,
			role, fakeSecret, fakeToken,
		)
	}

	var result string
	switch action {
	case "GetCallerIdentity":
		result = "<Arn>" + arn + "</Arn><UserId>AROA:me</UserId><Account>111122223333</Account>"
	case "AssumeRole":
		result = credentials(filepath.Base(input.Get("RoleArn")))
	case "GetScopedCredentials":
		call += fmt.Sprintf(" policy=%s duration=%s", input.Get("Policy"), input.Get("DurationSeconds"))
		result = credentials(signer+"+") + "<SessionInfo><Arn>" + arn + "</Arn></SessionInfo>"
	}
	return call, fmt.Sprintf(
		`<%[1]sResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><%[1]sResult>%[2]s</%[1]sResult></%[1]sResponse>`,
		action, result,
	)
}

// 使っていない・切れたセッションでも 承認の回数と API の呼び出しが必要な分だけになることを確かめる
func TestCLI_SSOSession(t *testing.T) {
	t.Parallel()

	valid, expired := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	browserLogin := []string{"RegisterClient", "authorize", "CreateToken(authorization_code)"}
	devIdentity := []string{"GetRoleCredentials(Dev)", "Dev: GetCallerIdentity"}
	adminIdentity := []string{"GetRoleCredentials(Dev)", "Dev: AssumeRole", "Admin: GetCallerIdentity"}

	for _, tc := range []struct {
		name         string
		token        time.Time
		credentials  string
		refreshError string
		env          []string
		args         []string
		wantCode     int
		wantStdout   string
		wantStderr   string
		wantCalls    []string
	}{
		{
			name: "role の profile を指定すると認証元の SSO にログインする", args: []string{"login", "admin", "--json"},
			wantStdout: `"arn":"arn:aws:sts::111122223333:assumed-role/Admin/me"`, wantStderr: "ブラウザで承認してください",
			wantCalls: slices.Concat(browserLogin, adminIdentity),
		},
		{
			name: "認証元が default の role でもログインできる", args: []string{"login", "ops", "--json"},
			wantStdout: `"arn":"arn:aws:sts::111122223333:assumed-role/Ops/me"`, wantStderr: "ブラウザで承認してください",
			wantCalls: slices.Concat(browserLogin, []string{"GetRoleCredentials(Default)", "Default: AssumeRole", "Ops: GetCallerIdentity"}),
		},
		{
			name: "有効なら切り替えで承認を求めない", token: valid, args: []string{"--shell", "dev"},
			wantStdout: "export AWS_PROFILE=", wantStderr: "Role    : Dev", wantCalls: devIdentity,
		},
		{
			name: "一覧に出さない default にも 名前を指定すれば切り替える", token: valid, args: []string{"--shell", "default"},
			wantStdout: "export AWS_PROFILE='default'", wantCalls: []string{"GetRoleCredentials(Default)", "Default: GetCallerIdentity"},
		},
		{
			name: "期限切れは更新だけで済ませる", token: expired, env: []string{"AWS_PROFILE=dev"}, args: []string{"current", "--json"},
			wantStdout: `"arn":"arn:aws:sts::111122223333:assumed-role/Dev/me"`,
			wantCalls:  slices.Concat([]string{"CreateToken(refresh_token)"}, devIdentity),
		},
		{
			// 更新は SDK での確認と ログインの前の2回試す
			name: "更新を断られたら1度だけ承認を求める", token: expired, refreshError: "InvalidGrantException", args: []string{"--shell", "dev"},
			wantStdout: "export AWS_PROFILE=", wantStderr: "ブラウザで承認してください",
			wantCalls: slices.Concat([]string{"CreateToken(refresh_token)", "CreateToken(refresh_token)"}, browserLogin, devIdentity),
		},
		{
			name: "同じ名前のアクセスキーがあれば SDK はそちらを使うので承認を求めない", args: []string{"--shell", "dev"},
			credentials: "[dev]\naws_access_key_id = AKIDStatic\naws_secret_access_key = " + fakeSecret + "\n",
			wantStdout:  "export AWS_PROFILE=", wantCalls: []string{"Static: GetCallerIdentity"},
		},
		{
			name: "同じ名前のアクセスキーが無効でも ログインでは直らないので承認を求めない", args: []string{"--shell", "dev"},
			credentials: "[dev]\naws_access_key_id = AKIDDisabled\naws_secret_access_key = " + fakeSecret + "\n",
			wantCode:    1, wantStderr: "InvalidClientTokenId", wantCalls: []string{"Disabled: GetCallerIdentity"},
		},
		{
			name: "AWS 側の障害では承認を求めない", token: expired, refreshError: "InternalServerException",
			env: []string{"AWS_PROFILE=dev"}, args: []string{"current"},
			wantCode: 1, wantStderr: "caller identity の取得に失敗", wantCalls: []string{"CreateToken(refresh_token)"},
		},
		{
			name: "STS に届かないだけならセッションは有効と伝える", token: valid, env: []string{"AWS_ENDPOINT_URL_STS=http://127.0.0.1:1"}, args: []string{"login", "dev"},
			wantCode: 1, wantStderr: "SSO セッションは有効ですが、caller identity の取得に失敗", wantCalls: []string{"GetRoleCredentials(Dev)"},
		},
		{
			name: "承認しないまま上限を過ぎたらやり直しを案内する", args: []string{"login", "--no-browser", "--timeout", "2s"},
			wantCode: 1, wantStderr: "'awsp login' をやり直してください", wantCalls: []string{"RegisterClient"},
		},
		{
			name: "whoami はログインせずに案内する", args: []string{"whoami", "admin"},
			wantCode: 1, wantStderr: "'awsp login admin'",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			env := newCLIEnv(t)
			env.aws.refreshError = tc.refreshError
			if !tc.token.IsZero() {
				env.writeToken(t, tc.token)
			}
			env.write(t, ".aws/credentials", tc.credentials)
			got := env.run(t, tc.env, tc.args...)
			if got.code != tc.wantCode || !strings.Contains(got.stdout, tc.wantStdout) || !strings.Contains(got.stderr, tc.wantStderr) {
				t.Errorf("終了コード=%d want %d\nstdout=%s\nstderr=%s", got.code, tc.wantCode, got.stdout, got.stderr)
			}
			if !slices.Equal(got.calls, tc.wantCalls) {
				t.Errorf("API の呼び出し\n got=%v\nwant=%v", got.calls, tc.wantCalls)
			}
		})
	}
}

// ログインで書いたトークンは 続くコマンドと AWS CLI がそのまま使える形で 本人だけが読める
func TestCLI_LoginIsReusedByFollowingCommands(t *testing.T) {
	t.Parallel()

	env := newCLIEnv(t)
	if got := env.run(t, nil, "preflight"); got.code != 1 || !strings.Contains(got.stdout, "awsp login --sso-session corp") {
		t.Fatalf("未ログインの preflight: %+v", got)
	}
	if got := env.run(t, nil, "login"); got.code != 0 {
		t.Fatalf("login が失敗: %+v", got)
	}

	info, err := os.Stat(ssocache.TokenPath(filepath.Join(env.home, ".aws/sso/cache"), "corp"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("トークンのファイル: %v %v", info, err)
	}
	if got := env.run(t, nil, "preflight"); got.code != 0 || !strings.Contains(got.stdout, "有効(corp 自動更新あり)") {
		t.Fatalf("ログイン後の preflight: %+v", got)
	}
	got := env.run(t, nil, "status", "--json")
	var status awsp.StatusReport
	if err := json.Unmarshal([]byte(got.stdout), &status); err != nil || got.code != 0 {
		t.Fatalf("status --json: %+v %v", got, err)
	}
	if status.Overall != ssocache.StateOK || len(status.Sessions) != 1 || !status.Sessions[0].AutoRefresh {
		t.Fatalf("status=%+v", status)
	}
	if got := env.run(t, nil, "whoami", "admin"); got.code != 0 || !strings.Contains(got.stdout, "assumed-role/Admin/me") {
		t.Fatalf("ログイン後の whoami: %+v", got)
	}
}

// 一覧・状態・コンソールの URL は 手元のファイルだけから組み立てる
func TestCLI_ReportsWithoutCallingAWS(t *testing.T) {
	t.Parallel()

	env := newCLIEnv(t)
	env.writeToken(t, time.Now().Add(time.Hour))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"list"}, `current=dev(?s:.*)admin +│ us-west-2 │ - +│ - +│ dev .*(?s:.*)dev +│ us-west-2 │ 111122223333 │ Dev +│ - +│ ok `},
		{[]string{"list", "--json"}, `"name":"dev","region":"us-west-2","ssoSession":"corp","ssoAccountId":"111122223333","ssoRoleName":"Dev","sessionState":"ok"`},
		{[]string{"status"}, `corp +│ ok +│ [^│]+ │ 自動更新 +│ 1 `},
		{
			[]string{"console", "dev", "https://us-west-2.console.aws.amazon.com/s3/home", "--no-browser"},
			`https://example\.awsapps\.com/start/#/console\?account_id=111122223333&destination=https%3A%2F%2Fus-west-2\.console\.aws\.amazon\.com%2Fs3%2Fhome&role_name=Dev\n`,
		},
		{[]string{"console", "--json", "--no-browser"}, `"profile":"dev","account":"111122223333","role":"Dev","url":"https://example\.awsapps\.com/start/#/console`},
	} {
		got := env.run(t, []string{"AWS_PROFILE=dev"}, tc.args...)
		if got.code != 0 || got.stderr != "" || len(got.calls) != 0 || !regexp.MustCompile(tc.want).MatchString(got.stdout) {
			t.Errorf("%v: want=%s got=%+v", tc.args, tc.want, got)
		}
	}
}

// ポリシーを重ねて絞った認証情報を コマンドにだけ渡す
func TestCLI_ScopedRunsCommandWithScopedCredentials(t *testing.T) {
	t.Parallel()

	env := newCLIEnv(t)
	env.writeToken(t, time.Now().Add(time.Hour))
	env.write(t, ".config/awsp/policies/always.json", `{"Statement": [{"Effect": "Allow"}]}`)
	env.write(t, ".config/awsp/policies/deploy.json", `{"Resource": "{{stack}}"}`)
	scoped := []string{"scoped", "--profile", "dev", "--policy", "deploy", "--set", "stack=api", "--reason", "deploy api", "--"}

	got := env.run(t, []string{"AWS_PROFILE=other"}, append(scoped, "sh", "-c", `echo "$AWS_ACCESS_KEY_ID ${AWS_PROFILE-unset} $AWS_REGION"; exit 3`)...)
	if got.code != 3 || got.stdout != "AKIDDev++ unset us-west-2\n" || !strings.Contains(got.stderr, "(Dev) ポリシー 2 層") {
		t.Errorf("終了コード=%d\nstdout=%s\nstderr=%s", got.code, got.stdout, got.stderr)
	}
	// 2 層目は 1 層目の認証情報で重ね 期限は最初の発行だけで決める
	want := []string{
		"GetRoleCredentials(Dev)",
		`Dev: GetScopedCredentials policy={"Statement":[{"Effect":"Allow"}]} duration=900`,
		`Dev+: GetScopedCredentials policy={"Resource":"api"} duration=`,
	}
	if !slices.Equal(got.calls, want) {
		t.Errorf("API の呼び出し\n got=%q\nwant=%q", got.calls, want)
	}

	// 続けられないと分かっているときは 認証情報を取りに行かない
	env.write(t, ".aws/noregion", strings.ReplaceAll(cliConfig, "\nregion = us-west-2", ""))
	for _, tc := range []struct {
		env     []string
		command string
		wantErr string
	}{
		{nil, "no-such-command", "コマンドが見つかりません"},
		{[]string{"AWSP_SCOPED_CONFIG_FILE=~/.aws/noregion"}, "true", "config に region を書いてください"},
		{[]string{"HOME="}, "true", "HOME を設定してください"},
		{[]string{"XDG_CONFIG_HOME=.config"}, "true", "絶対パスにしてください"},
		{[]string{"XDG_CONFIG_HOME=" + env.home + "/link/../.config"}, "true", ".. の無い絶対パスにしてください"},
		// 値の末尾の空白を落とすと 別の置き場を見て always.json を黙って外す
		{[]string{"XDG_CONFIG_HOME=" + env.home + "/.config "}, "true", "/.config /awsp/policies/deploy.json"},
	} {
		got := env.run(t, tc.env, append(scoped, tc.command)...)
		if got.code != 1 || !strings.Contains(got.stderr, tc.wantErr) || len(got.calls) != 0 {
			t.Errorf("want %q got=%+v", tc.wantErr, got)
		}
	}
}

// 止めるシグナルはコマンドに直接届き awsp は後始末が終わるまで戻らない
func TestCLI_ScopedPassesSignalsToCommand(t *testing.T) {
	t.Parallel()

	env := newCLIEnv(t)
	env.writeToken(t, time.Now().Add(time.Hour))
	env.write(t, "policy.json", `{}`)
	command := env.command(t, nil, "scoped", "--profile", "dev", "--policy", filepath.Join(env.home, "policy.json"), "--reason", "test", "--",
		"sh", "-c", `trap 'echo cleaned; exit 7' TERM; echo ready; while :; do sleep 0.05; done`)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(stdout)
	if !lines.Scan() || lines.Text() != "ready" {
		t.Fatalf("コマンドが始まらない: %q", lines.Text())
	}
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if !lines.Scan() || lines.Text() != "cleaned" {
		t.Errorf("SIGTERM がコマンドに届いていない: %q", lines.Text())
	}
	if err := command.Wait(); command.ProcessState.ExitCode() != 7 {
		t.Errorf("コマンドの終了コードになっていない: %v", err)
	}
}

// 関数に埋め込むのは 起動に使ったパス リンクの先は Homebrew の更新で消える
func TestCLI_InitEmbedsInvokedPath(t *testing.T) {
	t.Parallel()

	env := newCLIEnv(t)
	got := env.run(t, nil, "init", "zsh")
	if want := "'" + filepath.Join(env.bin, "awsp") + "'"; got.code != 0 || !strings.Contains(got.stdout, want) {
		t.Fatalf("%s を呼んでいない: %+v", want, got)
	}
}

// init の関数を読み込んだシェルで 切り替えと解除が親シェルに効き ほかのサブコマンドはそのままバイナリへ渡る
func TestCLI_InitSwitchesParentShell(t *testing.T) {
	t.Parallel()

	// 引用符を間違えると展開されたり構文が壊れたりする名前
	const oddProfile = "odd'$HOME\\"
	posix := `eval "$(awsp init %[1]s)"
awsp dev >/dev/null; echo "$AWS_PROFILE ${AWS_ACCESS_KEY_ID-unset}"
awsp "$ODD" --no-login >/dev/null; echo "$AWS_PROFILE"
awsp missing 2>/dev/null; echo "$? $AWS_PROFILE"
awsp dev --help >/dev/null; echo "$? $AWS_PROFILE"
awsp __complete de; awsp help >/dev/null; echo "$? $AWS_PROFILE"
awsp --no-login dev >/dev/null; echo "$AWS_PROFILE"
awsp '(unset)' >/dev/null; echo "${AWS_PROFILE-unset}"
`
	fish := `awsp init %[1]s | source
awsp dev >/dev/null; echo $AWS_PROFILE (set -q AWS_ACCESS_KEY_ID; or echo unset)
awsp $ODD --no-login >/dev/null; echo $AWS_PROFILE
awsp missing 2>/dev/null; echo $status $AWS_PROFILE
awsp dev --help >/dev/null; echo $status $AWS_PROFILE
awsp __complete de; awsp help >/dev/null; echo $status $AWS_PROFILE
awsp --no-login dev >/dev/null; echo $AWS_PROFILE
awsp '(unset)' >/dev/null; set -q AWS_PROFILE; or echo unset
`
	want := strings.Join([]string{
		"dev unset", oddProfile, "1 " + oddProfile, "0 " + oddProfile, "dev", ":4", "0 " + oddProfile, "dev", "unset", "",
	}, "\n")

	for shell, script := range map[string]string{"bash": posix, "zsh": posix, "fish": fish} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()

			path, err := exec.LookPath(shell)
			if err != nil {
				t.Skipf("%s が無い", shell)
			}
			env := newCLIEnv(t)
			env.writeToken(t, time.Now().Add(time.Hour))
			env.write(t, ".aws/config", cliConfig+"[profile "+oddProfile+"]\nregion = us-west-2\n")

			command := env.command(t, []string{"ODD=" + oddProfile, "AWS_ACCESS_KEY_ID=old"})
			command.Path, command.Args = path, []string{shell, "-c", fmt.Sprintf(script, shell)}
			var stderr bytes.Buffer
			command.Stderr = &stderr
			stdout, err := command.Output()
			if err != nil || string(stdout) != want {
				t.Errorf("err=%v\n got=%q\nwant=%q\nstderr=%s", err, stdout, want, stderr.String())
			}
		})
	}
}
