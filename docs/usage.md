# Usage

`awsp --help` lists the commands. This page covers how each command behaves, with sample output.

The examples translate Japanese CLI messages and JSON `summary` values into English. Table headers, field names, and states match the CLI output.

## Switching

| Command | What it does |
|---|---|
| `awsp` | Interactive UI. Type to filter, ↑↓ to move, Enter to select, q to cancel |
| `awsp <profile>` | Switch directly. Logs in first if the session has expired |
| `awsp "(unset)"` | Clear `AWS_PROFILE` and static credentials (such as `AWS_ACCESS_KEY_ID`) |
| `awsp current` | Caller identity for the current `AWS_PROFILE`. Logs in automatically if expired |
| `awsp whoami [profile]` | Only checks the caller identity. Does not log in. Defaults to `AWS_PROFILE` |
| `awsp list` | The profile list, including auth state and credential fetch time |
| `awsp console [profile] [url]` | Open the AWS Management Console in the browser with that profile's account / role. Defaults to `AWS_PROFILE` |
| `awsp scoped ... -- <command>` | Issue temporary credentials scoped down by policies and pass them only to that command |

`awsp de<Tab>` completes profile names. The arguments of `login` and `whoami` complete the same way. A Homebrew install includes the completion scripts. To install them by hand, generate them like this:

```bash
awsp completion zsh > ~/.zsh/completions/_awsp          # somewhere on fpath
awsp completion bash > /etc/bash_completion.d/awsp
awsp completion fish > ~/.config/fish/completions/awsp.fish
```

On a wide terminal the interactive UI shows the list on the left and details on the right; on a narrow one it stacks them. Each row has a state, and ● marks the current profile, which is selected initially. If the details do not fit, scroll with PgUp/PgDn.

Typing starts a search. While searching, q is entered as a character; otherwise it cancels. To search for something starting with q, press / first. Ctrl+C cancels in any state.

| Symbol | Meaning |
|---|---|
| 🟢 | SSO session is valid |
| 🟡 | Expired but a refresh token exists. At login, awsp tries to refresh with it before opening the browser (not guaranteed to succeed) |
| 🔴 | Expired. Login required |
| ⚪ | Not logged in |
| 🔐 | Credentials that the AWS CLI stored in the daemon. Shown as `daemon` in the list |
| 🪪 | Profile without SSO (static credentials or `source_profile`) |

```text
$ awsp list

📚 Available profiles
total=3  current=dev

╭───────────┬────────────────┬──────────────┬─────────────────────┬────────┬─────────┬─────────╮
│ Profile   │ Region         │ Account      │ Role                │ Source │ State   │ Fetched │
├───────────┼────────────────┼──────────────┼─────────────────────┼────────┼─────────┼─────────┤
│ ▶ dev     │ us-west-2      │ 123456789012 │ AdministratorAccess │ -      │ unknown │ -       │
│   dev-sdk │ us-west-2      │ -            │ -                   │ -      │ 🪪      │ -       │
│   prod    │ ap-northeast-1 │ 210987654321 │ ReadOnlyAccess      │ -      │ daemon  │ -       │
╰───────────┴────────────────┴──────────────┴─────────────────────┴────────┴─────────┴─────────╯
```

Normally awsp checks and shows the caller identity when switching.
Profiles whose [credentials are in the daemon](configuration.md#aws-credential-daemon) switch without the check.
Their SSO sessions are also excluded from `status` and `preflight`.

```text
$ awsp dev
🪪 AWS Caller Identity
╭────────────────────────────────────╮
│ 🔐 Profile : dev                   │
│ 🧾 Account : 123456789012          │
│ 🎭 Role    : AdministratorAccess   │
│ 👤 UserId  : AROA…:you@example.com │
╰────────────────────────────────────╯
✅ Set AWS_PROFILE=dev
```

If the card does not fit the terminal width, awsp drops the frame and uses indentation only. See the ARN with `awsp current` or `--json`.

To apply `awsp <profile>` to the parent shell, you need shell integration. The function `eval`s the output of `awsp ... --shell`.

| Shell | Line to add to your config file |
|---|---|
| zsh | `eval "$(awsp init zsh)"` |
| bash | `eval "$(awsp init bash)"` |
| fish | `awsp init fish \| source` |

## Opening the console

`awsp console` builds an IAM Identity Center access portal deep link (`<start_url>/#/console?account_id=…&role_name=…`) and opens it in the browser. If the browser still has an SSO session, you reach the console without signing in again. It never touches tokens or credentials.

| Command | What it does |
|---|---|
| `awsp console` | Open the console with the current `AWS_PROFILE`'s account / role |
| `awsp console prod` | Open with the given profile |
| `awsp console prod <URL>` | Open a console URL shared in Slack or a ticket in that account. Only https AWS console URLs are accepted |
| `awsp console --no-browser` | Print the URL without opening it |
| `awsp console --json` | Print profile / account / role / url as JSON |

Profiles without SSO (`source_profile` or static credentials) cannot build a deep link, so they fail with an error.

## Run a command with scoped-down credentials

`awsp scoped` narrows a profile's credentials to the scope of the given policies with STS GetScopedCredentials, then runs the command after `--`, passing the credentials to it only, as environment variables. The permissions never exceed those of the source profile.

```bash
awsp scoped --profile prod --policy query --reason "investigate 5xx" -- aws athena start-query-execution ...
awsp scoped --profile prod --policy cfn --set stack=api --reason "deploy api" -- task deploy
```

| Option | Meaning |
|---|---|
| `--profile` | The source profile to scope down. Defaults to `AWS_PROFILE` |
| `--policy` | A name in `~/.config/awsp/policies/<name>.json` (under `$XDG_CONFIG_HOME` if set), or a file path. Repeat to layer policies in the given order |
| `--set key=value` | Replaces `{{key}}` in the policies. Values may contain only alphanumerics and `._/*:@+=,-` |
| `--reason` | Purpose. Required. Recorded in the CloudTrail event for GetScopedCredentials. Use ASCII letters, digits, and symbols |
| `--duration` | Lifetime. 15 minutes by default |
| `--source-config` | The config to take the source credentials from. Defaults to `AWSP_SCOPED_CONFIG_FILE`, then `AWS_CONFIG_FILE` |

You provide the policies yourself. If `always.json` exists in the directory for named policies, it is always layered first, before any `--policy` (use it for restrictions that should always apply, such as removing IAM actions). If it is there but cannot be read, for example through a broken link, awsp stops without issuing credentials. Up to three layers can be stacked, including `always.json`, and each policy may be at most 2,048 characters as compact JSON. When stacking two or more layers, the earlier layers must allow `sts:GetScopedCredentials`.

awsp replaces itself with the command, so the exit code is the command's own, and Ctrl+C and SIGTERM reach it directly.

`AWS_PROFILE`, the source credentials, and a Bedrock API key (`AWS_BEARER_TOKEN_BEDROCK`) are removed from the command's environment. If the command passes `--profile` explicitly, the scoped credentials are not used. Issued credentials cannot be revoked individually; they end at their expiry or when the source session ends. Profiles that use an IAM user's long-term keys are not supported.

## Auth state and login

| Command | What it does |
|---|---|
| `awsp status [--json] [--grace 8h]` | Valid or expired per sso-session. No network |
| `awsp login [profile]` | Login that only needs approval in the browser. Does nothing if already valid. For a profile with `source_profile`, logs in to the SSO session it starts from |
| `awsp login --sso-session <name>` | Target an sso-session instead of a profile |
| `awsp login --no-browser` | Print the URL without opening the browser |
| `awsp login --force` | Log in again even if a valid session remains |
| `awsp login --use-device-code` | Device code flow (your organization may have disabled it) |
| `awsp login --timeout 5m` | Maximum wait for approval |
| `awsp preflight [--grace 8h]` | One line and an exit code. ok / warning exit 0; error / unknown exit 1 |

```text
$ awsp status

🔐 AWS SSO Status (error)

╭─────────┬───────┬─────────────┬───────────┬──────────╮
│ Session │ State │ Expires     │ Remaining │ Profiles │
├─────────┼───────┼─────────────┼───────────┼──────────┤
│ corp    │ error │ 09-15 09:00 │ -1d       │ 2        │
╰─────────┴───────┴─────────────┴───────────┴──────────╯
❌ corp: expired (1d ago). Run 'awsp login --sso-session corp'

$ awsp preflight; echo exit=$?
awsp preflight: AWS SSO expired (corp 1d ago). Run 'awsp login --sso-session corp' before using AWS
exit=1
```

### What the states mean

| State | Condition |
|---|---|
| `ok` | The token is unexpired |
| `warning` | Expired, but a refresh token exists and it is within the grace period (8 hours by default). Run `awsp login <profile>`. If the refresh token works, the browser does not open |
| `error` | Legacy form and expired, no refresh token, past the grace period, or the cache cannot be read. `awsp login` is required |
| `unknown` | No token cache (not logged in) |

The state comes from the expiry in the local cache and whether a refresh token exists. awsp may decode values, but never includes token values in its output. Whether a token has really expired, or can be refreshed, cannot be settled from local data alone.

A corrupt cache shows as an error for that session only, and you can still list and switch other profiles. A normal `awsp login` also repairs the token cache.

Fetched in the list and fetched in the details are the times the CLI fetched or refreshed the role credential cache. They are not the time of the last API call, and Go SDK use does not update them. The JSON keeps the existing name `lastUsedAt`.

Even with an unexpired token, if AWS no longer accepts it when awsp checks a given profile, awsp logs in again. On a network failure, missing permission, or an access key that AWS rejects, it does not open the browser and returns the original error. The same goes for refreshing an expired token: the browser opens only when AWS rejects the refresh. The start API waits at most 30 seconds.

### How login works

Authorization Code + PKCE is implemented in Go. `awsp login` starts listening on a free port on 127.0.0.1 and opens the browser.
Click "Allow access" and the browser returns to localhost and the login completes automatically. The AWS CLI and every language's SDK use the token cache it writes as is.

If the access portal URL is `*.app.aws` (an Identity Center moved to IPv6-capable dual-stack), authorization starts from the dual-stack OIDC endpoint (`oidc.<region>.api.aws`). Starting from the IPv4 endpoint makes IdPs that registered only the dual-stack ACS URL (such as Google Workspace) reject the sign-in, and the browser shows an error saying your sign-in credentials could not be verified. When the URL cannot decide it, set `AWS_USE_DUALSTACK_ENDPOINT=true` / `false`. An `endpoint_url` set for `sso_oidc` in the AWS config is used as is.

## JSON output

`current` / `list` / `status` / `login` / `whoami` / `console` become machine-readable with `--json`. All of them carry `schemaVersion` and never include token values. `list --json` puts the name in `currentProfile` when `AWS_PROFILE` is set. On success the whole stdout is one JSON document; the approval URL and guidance go to stderr. whoami is a flat profile / account / userId / arn, and login uses a type shared by the CLI and MCP.

```text
$ awsp status --json
{
  "schemaVersion": 1,
  "generatedAt": "2026-09-16T03:00:00Z",
  "configFile": "/Users/you/.aws/config",
  "overall": "error",
  "sessions": [
    {
      "name": "corp",
      "state": "error",
      "expiresAt": "2026-09-15T00:00:00Z",
      "remainingSeconds": -102532,
      "summary": "expired (1d ago). Run 'awsp login --sso-session corp'",
      "profiles": ["dev", "prod"]
    }
  ]
}
```

## Other options

| Option | Description |
|---|---|
| `--login-only` | Check the login state without changing the profile |
| `--no-login` | Skip the caller identity check and login, and only apply the switch |
| `--shell[=posix\|fish]` | Output mode the `awsp init` function uses internally. With no value it prints posix (export / unset for bash / zsh); fish prints `set -gx` / `set -e` |

## Terminal and output

- Tables fit the terminal width. On a narrow terminal, the lowest-priority columns drop first; if it still overflows, rows wrap.
- When piped or with `NO_COLOR`, no styling is applied. On a non-TTY, `COLUMNS` sets the width (120 if unset).
- Running `awsp` with no arguments on a non-TTY does not start the interactive UI and exits with code 2.
