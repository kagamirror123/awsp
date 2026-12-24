package mcp

import (
	"context"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// handlers は 4 ツールのハンドラがまとめて共有する状態を保持する
type handlers struct {
	deps    Deps
	manager *loginManager
	// rootCtx は MCP サーバーの寿命(stdio 接続そのもの)に紐づくコンテキスト
	// login のバックグラウンドのログインフロー(D3 D4)はこれを使い 個々の呼び出しの ctx より長生きする
	rootCtx context.Context
}

// D11 はどの人間向け出力(agentEnv)にも共通で載せる注記
// profile の切り替えは人間のシェル(zsh 関数)が行い エージェント側からは変更できないため
// エージェントは list_profiles で得た名前を aws コマンドの --profile に渡す
const d11Note = "AWS profiles are switched by the human's own shell; " +
	"this MCP server cannot change the human's environment. " +
	"Agents should pass `--profile <name>` on aws commands using names from list_profiles."

const noTokenNote = "Never returns SSO token or credential values."

// serverInstructions は initialize でクライアントへ渡す利用方針(D32)
// ツールが遅延読み込みでも instructions は毎セッション読まれるので 別アカウントに届く手段がここにあることを伝える
// 毎セッションのコンテキストを使うので短く保つ
const serverInstructions = "Each profile in the local AWS config can reach a different AWS account and role. " +
	"When a task targets an account other than the one you are using, call list_profiles to find a profile for it " +
	"and run the aws CLI with --profile <name>, instead of concluding the account is unreachable or asking the human " +
	"to run read-only commands. If the SSO session has expired, call login. " +
	"When a profile's role lacks a permission the task needs, `awsp scoped --profile <name> --policy <name|path> " +
	"--reason <why> -- <command>` runs one command with policy-scoped credentials if the human has set up policies " +
	"(see `awsp scoped --help`)."

// NewServer は 4 つのツール(auth_status list_profiles whoami login)を登録した MCP サーバーを作る(D1 D2)
// initialize では利用方針(instructions)も返す(D32)
//
// ctx はログイン管理の内部フロー(D3 D4 D13)を回すための長寿命コンテキスト
// stdio 接続そのものの寿命に紐づくものを渡すこと(個々のツール呼び出しの ctx を渡してはいけない)
func NewServer(ctx context.Context, deps Deps, impl *sdkmcp.Implementation) *sdkmcp.Server {
	server := sdkmcp.NewServer(impl, &sdkmcp.ServerOptions{Instructions: serverInstructions})

	h := &handlers{
		deps:    deps,
		manager: newLoginManager(),
		rootCtx: ctx,
	}

	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name: "auth_status",
		Description: "Report whether the AWS SSO sessions found in the AWS config are currently valid. " +
			"Reads only the local SSO token cache; makes no network calls. " +
			"Use this at the start of a task to check whether login is needed before touching AWS. " +
			"expiresAt is the access token's expiry; when autoRefresh is true the AWS CLI and SDKs renew it " +
			"automatically, so a short remainingSeconds does not mean a login is needed soon. " +
			"If a session is not ok, call login before touching AWS: it first renews the session with the cached " +
			"refresh token and opens a browser only if that fails. " +
			d11Note + " " + noTokenNote,
		Annotations: &sdkmcp.ToolAnnotations{
			ReadOnlyHint:  true,
			OpenWorldHint: new(false),
		},
	}, h.authStatus)

	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name: "list_profiles",
		Description: "List the AWS profiles found in the AWS config, along with the SSO session state and " +
			"role credential cache timestamps for each. Reads only local files; makes no network calls. " +
			"currentProfile, when present, is the profile the human has selected in their shell (AWS_PROFILE); " +
			"prefer it when the task does not say which profile to use. It may name a profile that is not in " +
			"this config if the human and the agent read different config files. " +
			d11Note + " " + noTokenNote,
		Annotations: &sdkmcp.ToolAnnotations{
			ReadOnlyHint:  true,
			OpenWorldHint: new(false),
		},
	}, h.listProfiles)

	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name: "whoami",
		Description: "Get the AWS STS caller identity (account, ARN) for a given profile by calling " +
			"sts:GetCallerIdentity. Does not attempt to log in automatically; if it fails with an auth error, " +
			"call login for that profile first. " + d11Note + " " + noTokenNote,
		Annotations: &sdkmcp.ToolAnnotations{
			ReadOnlyHint:  true,
			OpenWorldHint: new(true),
		},
	}, h.whoami)

	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name: "login",
		Description: "Establish an AWS SSO session for a profile or sso-session, blocking until the human " +
			"approves or timeout_seconds elapses. By default uses the Authorization Code + PKCE flow, which " +
			"opens a browser on this same machine and completes automatically once approved there; the " +
			"browser must be reachable from here. Set use_device_code=true to use the OIDC " +
			"device-authorization flow instead, which lets the human approve from any device by opening a " +
			"URL and entering a code (useful for remote/headless environments), but device-code grants may " +
			"be disabled by the organization's Identity Center. " +
			"If the cached token is unexpired, verifies the caller identity when a profile is given; reauthenticates on an invalid or expired token, but returns network or permission errors without reopening a browser. " +
			"If it has expired but a refresh token is cached, renews it first and opens a browser only if that fails. " +
			"If the browser cannot be opened automatically, returns status=pending immediately with " +
			"authorizationUrl (and userCode for device_code) for the human to open manually; call login " +
			"again with the same target to join that same in-progress flow and keep waiting. " +
			"Timeout includes startup. If no authorization URL is available yet, returns status=pending with phase=starting; call login again to check progress. The startup APIs have a 30-second deadline. Calling login again for a target that is already being logged in joins the same flow instead of " +
			"starting a duplicate one. " + d11Note + " " + noTokenNote,
		Annotations: &sdkmcp.ToolAnnotations{
			// トークンのキャッシュを足すだけで何も壊さない 有効なら何もしない
			DestructiveHint: new(false),
			IdempotentHint:  true,
			OpenWorldHint:   new(true),
		},
	}, h.login)

	return server
}
