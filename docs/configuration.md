# Configuration

awsp reads the `[profile ...]`, `[default]`, and `[sso-session ...]` sections of `~/.aws/config` (or `AWS_CONFIG_FILE`). It never writes to them.

`[default]` does not appear in the list, the picker, or completion, but you can name it (`awsp default`) or use it as a `source_profile`.

## Minimal SSO setup

```ini
[sso-session corp]
sso_start_url = https://example.awsapps.com/start
sso_region = us-west-2
sso_registration_scopes = sso:account:access

[profile dev]
region = us-west-2
sso_session = corp
sso_account_id = 123456789012
sso_role_name = AdministratorAccess
```

The legacy form, with `sso_start_url` written directly in the profile instead of `sso_session`, is also supported.

## AWS Credential Daemon

### Check credentials, then switch

Start `credsd` and register the accounts and roles you use, following the [AWS guide](https://docs.aws.amazon.com/cli/latest/userguide/getting-started-credsd-credential-process.html).
The example below keeps the existing `dev` and uses the credentials registered as `work` under a separate profile name.
Find the absolute path of `creds` with `command -v creds`.

```ini
[profile dev-sdk]
region = us-west-2
credential_process = /Users/alice/.local/bin/creds get --quiet --credential work --format credential-process
```

If this profile also has `sso_session`, the Go SDK prefers SSO.
Check the target with `awsp whoami dev-sdk`, then switch with `awsp dev-sdk`.
To re-authenticate, use `creds login --credential work`.

### Switch to credentials that the AWS CLI stored in the daemon

When the [AWS CLI configuration](https://docs.aws.amazon.com/cli/latest/userguide/cli-authentication-credsd.html) has
`credential_storage = daemon` in `[sso-session]`, or a profile sharing that session has `credential_daemon`, awsp does not judge that SSO session from its cache.
It ignores any stale files left behind.
A profile without SSO (`aws login` or access keys) is treated the same way when it has `credential_daemon`.

- `awsp <profile>` skips the check and switches. Confirm the target with `aws sts get-caller-identity --profile <profile>`.
- To log in, use `aws sso login --profile <profile>` (or `aws login --profile <profile>`) with a daemon-aware AWS CLI. awsp does not save the token to a file.
- `current`, `whoami`, `--login-only`, and `scoped` stop with an error. The same applies through `source_profile`.

To use these credentials from the SDK, and so from awsp, add a `credential_process`.
For SSO, put it in a separate profile like `dev-sdk` above, because the SDK would still prefer `sso_session`.
For `aws login` and access keys, it can go in the same profile:

```bash
aws configure set credential_process "$(which aws) configure export-credentials --profile dev --format process" --profile dev
```

If that profile also has a `login_session` line, remove it, because the SDK uses it before `credential_process`.
`aws login` in an AWS CLI without daemon support writes that line back.

## role + source_profile

```ini
[profile base]
region = ap-northeast-1
output = json

[profile prod-readonly]
region = ap-northeast-1
role_arn = arn:aws:iam::123456789012:role/ProdReadOnly
source_profile = base
```

Profiles like this have no SSO state, so the list shows them with 🪪.
If `base` uses SSO, `awsp prod-readonly` and `awsp login prod-readonly` log in to that session.

## Environment variables

| Variable | Meaning |
|---|---|
| `AWS_CONFIG_FILE` | The config to read. Defaults to `~/.aws/config`. See [mcp.md](./mcp.md) for separate configs for humans and AI |
| `AWS_PROFILE` | Default profile for `awsp current` and `awsp whoami`. Set by `awsp <profile>` |
| `AWSP_SCOPED_CONFIG_FILE` | The config `awsp scoped` takes the source credentials from. Defaults to the same as `AWS_CONFIG_FILE` |
| `XDG_CONFIG_HOME` | Where `awsp scoped` policies live (`$XDG_CONFIG_HOME/awsp/policies`). Must be an absolute path without `..`. Defaults to `~/.config` |
| `AWS_CA_BUNDLE`, `HTTPS_PROXY`, `AWS_ENDPOINT_URL_SSO_OIDC`, and other AWS SDK settings | Apply to login as well as to the identity check |
| `NO_COLOR` | Disables styling |
| `COLUMNS` | Table width when not on a TTY (120 if unset) |

## Files read and written

| Path | Access | What awsp looks at |
|---|---|---|
| `~/.aws/config` | Read | Profiles and sso-sessions |
| `~/.aws/sso/cache/<sha1(sso-session name)>.json` | Read / write | Reads the expiry and whether a refresh token exists. Writes in an AWS CLI-compatible format at login |
| `~/.config/awsp/policies/*.json` | Read | Policies that `awsp scoped` layers on |
| `~/.aws/cli/cache/*.json` | Read | Credential fetch time in the list and the expiry of role credentials |

Token values and credentials are never printed or logged, even when read.

## Shell integration

```bash
echo 'eval "$(awsp init zsh)"' >> ~/.zshrc                              # zsh
echo 'eval "$(awsp init bash)"' >> ~/.bashrc                            # bash
echo 'awsp init fish | source' >> ~/.config/fish/config.fish            # fish
```

The generated function calls `awsp <profile> --shell` only for `awsp <profile>` and `eval`s its output.
It returns `export` / `unset` for bash / zsh, and `set -gx` / `set -e` for fish via `--shell=fish`.
Subcommands (`current` `list` `status` `login` and so on) are passed straight to the binary.
