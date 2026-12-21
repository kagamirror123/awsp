# Configuration

awsp は `~/.aws/config`(または `AWS_CONFIG_FILE`)の `[profile ...]` と `[sso-session ...]` を読みます。書き込みはしません。

## SSO の最小構成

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

`sso_session` を使わず profile に `sso_start_url` を直書きする旧形式も読めます。

## AWS Credential Daemon

### 認証を確認して切り替える

[AWS の手順](https://docs.aws.amazon.com/cli/latest/userguide/getting-started-credsd-credential-process.html)で `credsd` を起動し、使うアカウントとロールを登録します。
以下は既存の `dev` を残し、登録名 `work` の認証情報を別名で使う例です。
`creds` の絶対パスは `command -v creds` で確認してください。

```ini
[profile dev-sdk]
region = us-west-2
credential_process = /Users/alice/.local/bin/creds get --quiet --credential work --format credential-process
```

この profile に `sso_session` を併記すると、Go SDK が SSO を優先します。
`awsp whoami dev-sdk` で接続先を確認してから `awsp dev-sdk` で切り替えます。
再認証には `creds login --credential work` を使います。

### AWS CLI がデーモンに預けた SSO を切り替える

[AWS CLI の設定](https://docs.aws.amazon.com/cli/latest/userguide/cli-authentication-credsd.html)で
`[sso-session]` に `credential_storage = daemon` があるか、共有する profile に `credential_daemon` があると、awsp はその SSO のキャッシュを判定しません。
古いファイルが残っていても使いません。

- `awsp <profile>` は確認を省いて切り替えます。接続先は `aws sts get-caller-identity --profile <profile>` で確認します。
- ログインにはデーモン対応の AWS CLI で `aws sso login --profile <profile>` を使います。awsp はトークンをファイルに保存しません。
- `current`、`whoami`、`--login-only`、`scoped` は処理を中止します。`source_profile` 経由でも同じです。SDK から使うときは上の `dev-sdk` のように設定してください。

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

このような profile は SSO の状態を持たないので、一覧では 🪪 で表示します。

## 環境変数

| 変数 | 意味 |
|---|---|
| `AWS_CONFIG_FILE` | 読む config。未設定なら `~/.aws/config`。人間と AI で使い分ける方法は [mcp.md](./mcp.md) |
| `AWS_PROFILE` | `awsp current` と `awsp whoami` の既定の profile。`awsp <profile>` が設定する |
| `AWSP_SCOPED_CONFIG_FILE` | `awsp scoped` が元の認証情報を取る config。未設定なら `AWS_CONFIG_FILE` と同じ |
| `XDG_CONFIG_HOME` | `awsp scoped` のポリシーの置き場(`$XDG_CONFIG_HOME/awsp/policies`)。未設定なら `~/.config` |
| `NO_COLOR` | 装飾を付けない |
| `COLUMNS` | 非 TTY のときの表の幅(無ければ 120) |

## 読むファイルと書くファイル

| パス | 読み書き | 何を見るか |
|---|---|---|
| `~/.aws/config` | 読む | profile と sso-session |
| `~/.aws/sso/cache/<sha1(sso-session 名)>.json` | 読む・書く | 期限と refresh token の有無を読む。ログイン時に aws CLI 互換の形式で書く |
| `~/.config/awsp/policies/*.json` | 読む | `awsp scoped` が重ねるポリシー |
| `~/.aws/cli/cache/*.json` | 読む | 一覧の認証情報取得時刻とロール認証情報の期限 |

トークン値・credentials は読み取っても出力せず、ログにも残しません。

## シェル連携

```bash
echo 'eval "$(awsp init zsh)"' >> ~/.zshrc                              # zsh
echo 'eval "$(awsp init bash)"' >> ~/.bashrc                            # bash
echo 'awsp init fish | source' >> ~/.config/fish/config.fish            # fish
```

生成される関数は、`awsp <profile>` のときだけ `awsp <profile> --shell` を呼んでその出力を `eval` します。
bash / zsh には `export` / `unset`、fish には `--shell=fish` で `set -gx` / `set -e` を返します。
サブコマンド(`current` `list` `status` `login` など)はそのままバイナリに渡します。
