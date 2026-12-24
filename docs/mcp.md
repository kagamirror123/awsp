# Using awsp from AI agents

`awsp mcp` is a stdio MCP server. Before touching AWS, an agent can check the auth state and, if the session has expired, start a login and wait for a human to approve it.

## Registration

Claude Code:

```bash
claude mcp add awsp -- awsp mcp
```

Codex (`~/.codex/config.toml`):

```toml
[mcp_servers.awsp]
command = "awsp"
args = ["mcp"]
```

## Tools

| Tool | What it does | Network |
|---|---|---|
| `auth_status` | Whether each SSO session is valid or expired. Call it first. With `autoRefresh: true`, `remainingSeconds` is the time left on the access token, which is extended automatically | None |
| `list_profiles` | Profiles with their account / role / auth state. `currentProfile` returns the profile the human selected in the shell (the `AWS_PROFILE` the server inherited) | None |
| `whoami` | Caller identity for a given profile. Does not log in automatically | STS |
| `login` | Starts a login and returns once a human approves it in the browser | SSO OIDC, plus STS when a profile is given |

Output uses the same types as the CLI's `--json`, with an outputSchema. No tool result ever contains token values or credentials.

SSO sessions whose [credentials are in the daemon](configuration.md#aws-credential-daemon) are excluded from `auth_status`.
In that case `list_profiles` and `list --json` omit `sessionState` and return no field marking the daemon.
Do not treat a missing state alone as "not logged in".
`login` and `whoami` point to the AWS CLI instead. Profiles that use only `credential_process` can be checked with `whoami`.

### How `login` behaves

- If the token is unexpired and a profile is given, it confirms with STS and returns `status: "ok"`. If AWS no longer accepts the token it logs in again; on a network failure, missing permission, or an access key that AWS rejects, it returns the original error.
- If the token has expired but a refresh token remains, it refreshes with that before opening the browser. It opens the browser only when AWS rejects the refresh; on a network failure it returns the error.
- For a profile with `source_profile`, it logs in to the SSO session that the profile starts from.
- It waits for approval, including the start-up steps (5 minutes by default, up to 15 minutes with `timeout_seconds`). The start API call itself is cut off after 30 seconds.
- If it cannot open the browser or times out, it returns `status: "pending"` and the authorization URL. The human opens the URL and approves; when the agent calls `login` again, it joins the same flow and completes.
- If the deadline arrives while still starting, it returns `status: "pending", phase: "starting"`. There is no URL yet at that point. Call again to check progress. Once the URL is known, the phase is `"authorizing"`.
- The shared flow does not stop at a caller's deadline. It ends when the server exits, when the authorization expires, or at the internal 15-minute limit.
- Concurrent calls for the same sso-session join one flow. The browser never opens twice.
- Joining works only within one server. If an awsp in another session, or `aws sso login`, finishes logging in first, the wait ends and returns with that token. If several tabs open, approving any one of them is enough.
- `use_device_code: true` switches to the device code flow (your organization may have disabled it).

### Choosing a profile

MCP cannot change the calling shell’s environment. Pass the profile name to each AWS CLI command with `--profile <name>`.

- If the task names an account, use `list_profiles` to find a matching profile and role.
- Otherwise, prefer `currentProfile` if it appears in the agent’s profile list. This field reflects the server’s inherited `AWS_PROFILE`. It can be absent or refer to a profile in a different config.
- If a file-backed SSO session expires, call `login` and retry the command. An access denial may instead require a different policy. See the scoped credentials example below.

The server sends these instructions at initialization, even when a client loads tools on demand.
To check SSO before each task, add this line to your project’s `CLAUDE.md` or `AGENTS.md`.

```markdown
- Before using AWS, call awsp's auth_status. If the target SSO session is listed and its state is not ok, call login for that profile.
```

## Separate configs for humans and AI

awsp honors `AWS_CONFIG_FILE`. Point the agent's environment at a config that contains only read-only roles,
and the human uses the usual config while the agent uses that one, with the same binary and the same token cache.

| Started from | `AWS_CONFIG_FILE` | Config read |
|---|---|---|
| Your shell | Unset | `~/.aws/config` |
| Claude Code sessions and `awsp mcp` | `env` in `~/.claude/settings.json` | e.g. `~/.aws/config-agent` |

You can make the read-only config by copying yours and replacing only `sso_role_name`.

```bash
sed 's/^sso_role_name *=.*/sso_role_name = ReadOnlyAccess/' ~/.aws/config > ~/.aws/config-agent
```

```json
{ "env": { "AWS_CONFIG_FILE": "/Users/you/.aws/config-agent" } }
```

The config currently in use appears on the second line of `awsp status` and in `configFile` of `--json`.
The SSO token cache is keyed by the sso-session name, so both configs share the same login.

## Stay read-only and add permissions only for the commands that need them

If the agent sees a read-only config, writes such as deploys fall to the human. With `awsp scoped`, the default stays read-only while the agent can run a single command with scoped-down permissions.

```bash
# Add to the agent's environment (e.g. env in Claude Code's settings.json)
AWSP_SCOPED_CONFIG_FILE=~/.aws/config   # scope down from the same-named profile in the human's config
```

```bash
awsp scoped --profile prod --policy cfn --set stack=api --reason "deploy api" -- task deploy
```

The agent's `aws` commands keep reading the read-only config. Only commands run through `awsp scoped` get the human's profile credentials, scoped down by a policy. Policies in `~/.config/awsp/policies/` decide what is allowed, and the agent client's permission rules can require confirmation for `awsp scoped`. See "[Run a command with scoped-down credentials](./usage.md#run-a-command-with-scoped-down-credentials)" in usage.md.

This makes the default safe. It is not a wall that contains an agent able to read the human's config on the same machine.

## Session start hook

`awsp preflight` prints one line and exits with code 1 for `error` or `unknown`, and 0 for `ok` or `warning`. Put it in a SessionStart hook to tell the agent about an expiry before work starts.
It is optional, since MCP `login` makes recovering mid-task cheap. Hook output uses context every session.

```json
{ "hooks": { "SessionStart": [ { "hooks": [ { "type": "command", "command": "awsp preflight 2>/dev/null || true" } ] } ] } }
```
