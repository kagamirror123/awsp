package mcp

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kagamirror123/awsp/internal/awscli"
	"github.com/kagamirror123/awsp/internal/awsconfig"
	"github.com/kagamirror123/awsp/internal/awsp"
	"github.com/kagamirror123/awsp/internal/ssologin"
)

// daemonDeps は AWS Credential Daemon が持つ sso-session と その古いトークンキャッシュを用意する(D42)
func daemonDeps(t *testing.T) (Deps, *fakeAWSClient) {
	t.Helper()
	deps := baseDeps(t)
	deps.Profiles = &fakeProfileStore{
		profiles: []awsconfig.Profile{{Name: "dev", SSOSession: "corp", SSOAccountID: "111122223333", SSORoleName: "Dev"}},
		sessions: []awsconfig.SSOSession{{Name: "corp", StartURL: "https://example.awsapps.com/start", Region: "us-east-1", Daemon: true}},
	}
	aws := &fakeAWSClient{byProfile: map[string]awscli.Identity{"dev": {Account: "111122223333"}}}
	deps.AWS = aws
	deps.NewOIDCClient = func(string) ssologin.OIDCClient {
		t.Fatal("daemon のセッションで OIDC クライアントを作った")
		return nil
	}
	writeTokenFile(t, deps.SSOCacheDir, "corp", deps.now().Add(time.Hour), true)
	return deps, aws
}

func toolErrorText(t *testing.T, res *sdkmcp.CallToolResult) string {
	t.Helper()
	if !res.IsError {
		t.Fatalf("ツールエラーになっていない: %+v", res.StructuredContent)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if text, ok := c.(*sdkmcp.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}

func TestLogin_CredentialDaemonGuidesAWSCLI(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	deps, aws := daemonDeps(t)
	cs := testServer(ctx, t, deps)

	// 明示の profile と 引数なしの自動解決の両方で ファイルに書かず AWS CLI を案内する
	for _, args := range []map[string]any{{"profile": "dev"}, {}} {
		res, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "login", Arguments: args})
		if err != nil {
			t.Fatalf("CallTool が失敗: %v", err)
		}
		if text := toolErrorText(t, res); !strings.Contains(text, "aws sso login") {
			t.Fatalf("AWS CLI の案内が無い: %s", text)
		}
	}
	if aws.calls != 0 {
		t.Fatalf("古いキャッシュで identity を確かめた: %d 回", aws.calls)
	}
	entries, err := os.ReadDir(deps.SSOCacheDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("キャッシュに書いた: %v %v", entries, err)
	}
}

func TestWhoami_CredentialDaemonGuidesAWSCLI(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	deps, aws := daemonDeps(t)
	cs := testServer(ctx, t, deps)

	res, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "whoami", Arguments: map[string]any{"profile": "dev"}})
	if err != nil {
		t.Fatalf("CallTool が失敗: %v", err)
	}
	if text := toolErrorText(t, res); !strings.Contains(text, "aws sts get-caller-identity --profile dev") {
		t.Fatalf("AWS CLI の案内が無い: %s", text)
	}
	if aws.calls != 0 {
		t.Fatalf("SDK で identity を確かめた: %d 回", aws.calls)
	}
}

func TestAuthStatus_CredentialDaemonExcluded(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	deps, _ := daemonDeps(t)
	cs := testServer(ctx, t, deps)

	res, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "auth_status", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("CallTool が失敗: %v", err)
	}
	var got awsp.StatusReport
	decodeStructured(t, res.StructuredContent, &got)
	if len(got.Sessions) != 0 || got.Overall != "ok" {
		t.Fatalf("daemon のセッションが判定に入った: %+v", got)
	}
}
