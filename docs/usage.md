# Usage

`awsp --help` で一覧が見えます。ここでは各コマンドの挙動と出力例をまとめます。

## 切り替える

| コマンド | 何をするか |
|---|---|
| `awsp` | 対話 UI。文字を打つと絞り込み、↑↓ で移動、Enter で決定、q で中止 |
| `awsp <profile>` | 直接切り替え。失効していれば自動でログインしてから反映 |
| `awsp "(unset)"` | `AWS_PROFILE` と静的認証情報(`AWS_ACCESS_KEY_ID` など)を解除 |
| `awsp current` | いまの `AWS_PROFILE` の caller identity。失効していれば自動ログイン |
| `awsp whoami [profile]` | caller identity を確認するだけ。自動ログインしない。省略時は `AWS_PROFILE` |
| `awsp list` | 一覧。認証状態と認証情報取得時刻も見える |
| `awsp console [profile] [url]` | その profile の account / role でマネジメントコンソールをブラウザで開く。省略時は `AWS_PROFILE` |
| `awsp scoped ... -- <コマンド>` | ポリシーで絞った一時認証情報を発行し、そのコマンドにだけ渡して実行する |

`awsp de<Tab>` で profile 名を補完できます。`login` と `whoami` の引数も同じです。Homebrew で入れた場合は補完スクリプトが一緒に入ります。手で置く場合は次のように生成します。

```bash
awsp completion zsh > ~/.zsh/completions/_awsp          # fpath に含まれる場所へ
awsp completion bash > /etc/bash_completion.d/awsp
awsp completion fish > ~/.config/fish/completions/awsp.fish
```

対話 UI は広い端末では左に一覧、右に詳細を表示し、狭い端末では縦に並べます。各行に状態が付き、現在の profile を ● で示して初期選択します。詳細が収まらない場合は PgUp/PgDn でスクロールできます。

文字入力で検索を開始できます。q は検索中には文字として入力でき、検索中以外は中止に使います。q で始まる検索は / を押してから入力してください。Ctrl+C はどの状態でも中止します。

| 記号 | 意味 |
|---|---|
| 🟢 | SSO セッションが有効 |
| 🟡 | 期限切れだが refresh token がある。ログインするとき、ブラウザを開く前にこれで更新を試みる(成功は未確認) |
| 🔴 | 失効。ログインが必要 |
| ⚪ | 未ログイン |
| 🔐 | AWS CLI がデーモンに預けた SSO。一覧では `daemon` と表示 |
| 🪪 | SSO を使わない profile(静的認証情報や `source_profile`) |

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

通常は切り替え時に caller identity を確認して表示します。
[デーモン管理の SSO](configuration.md#aws-credential-daemon) は確認せずに切り替えます。
`status` と `preflight` の判定対象にも含まれません。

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

端末の幅に収まらないときは枠を外して字下げだけで出します。ARN は `awsp current` か `--json` で見られます。

`awsp <profile>` の結果を親シェルに反映するにはシェル連携が必要です。関数が `awsp ... --shell` の出力を `eval` します。

| シェル | 設定ファイルに書く 1 行 |
|---|---|
| zsh | `eval "$(awsp init zsh)"` |
| bash | `eval "$(awsp init bash)"` |
| fish | `awsp init fish \| source` |

## コンソールを開く

`awsp console` は IAM Identity Center のアクセスポータルの deep link(`<start_url>/#/console?account_id=…&role_name=…`)を組んでブラウザで開きます。ブラウザに SSO のセッションが残っていれば再認証なしでコンソールに入れます。トークンや認証情報には触れません。

| コマンド | 何をするか |
|---|---|
| `awsp console` | いまの `AWS_PROFILE` の account / role でコンソールを開く |
| `awsp console prod` | 指定 profile で開く |
| `awsp console prod <URL>` | Slack やチケットで渡されたコンソールの URL を、そのアカウントで開く。URL は https の AWS コンソールに限る |
| `awsp console --no-browser` | 開かずに URL を表示するだけ |
| `awsp console --json` | profile / account / role / url を JSON で出す |

SSO を使わない profile(`source_profile` や静的認証情報)では deep link を組めないので、エラーになります。

## 絞った認証情報でコマンドを実行する

`awsp scoped` は、profile の認証情報を STS の GetScopedCredentials でポリシーの範囲に絞り、`--` の後ろのコマンドにだけ環境変数で渡して実行します。権限は元の profile より広がりません。

```bash
awsp scoped --profile prod --policy query --reason "investigate 5xx" -- aws athena start-query-execution ...
awsp scoped --profile prod --policy cfn --set stack=api --reason "deploy api" -- task deploy
```

| 指定 | 意味 |
|---|---|
| `--profile` | 絞る元の profile。省略時は `AWS_PROFILE` |
| `--policy` | `~/.config/awsp/policies/<名前>.json` の名前か、ファイルのパス。複数付けると指定順に重ねる |
| `--set key=value` | ポリシーの中の `{{key}}` を置き換える。値は英数字と `._/*:@+=,-` だけ |
| `--reason` | 用途。必須。CloudTrail の GetScopedCredentials のイベントに残る。半角の英数字と記号で書く |
| `--duration` | 有効期間。既定は 15 分 |
| `--source-config` | 元の認証情報を取る config。省略時は `AWSP_SCOPED_CONFIG_FILE`、無ければ `AWS_CONFIG_FILE` |

ポリシーは自分で置きます。`~/.config/awsp/policies/always.json` があれば、どの `--policy` より先に必ず重ねます(IAM の操作を外すなど、常に効かせたい制限に使う)。重ねられるのは `always.json` を含めて 3 層まで、1 つのポリシーは詰めた JSON で 2,048 文字までです。2 層以上重ねるときは、前の層が `sts:GetScopedCredentials` を許可している必要があります。

子プロセスからは `AWS_PROFILE` と元の認証情報を取り除きます。コマンドの中で `--profile` を明示すると絞った認証情報は使われません。発行した認証情報は個別に失効できず、期限か元のセッションの失効で切れます。IAM ユーザーの長期キーの profile では使えません。

## 認証状態とログイン

| コマンド | 何をするか |
|---|---|
| `awsp status [--json] [--grace 8h]` | sso-session ごとの有効・失効。ネットワークは使わない |
| `awsp login [profile]` | ブラウザで承認するだけのログイン。有効なら何もしない |
| `awsp login --sso-session <name>` | profile ではなく sso-session を指定 |
| `awsp login --no-browser` | ブラウザを開かず URL を表示するだけ |
| `awsp login --force` | 有効なセッションが残っていてもログインし直す |
| `awsp login --use-device-code` | device code 方式(組織側で無効な場合あり) |
| `awsp login --timeout 5m` | 承認待ちの上限 |
| `awsp preflight [--grace 8h]` | 1 行と exit code。ok / warning は 0、error / unknown は 1 |

```text
$ awsp status

🔐 AWS SSO Status (error)

╭─────────┬───────┬─────────────┬───────────┬──────────╮
│ Session │ State │ Expires     │ Remaining │ Profiles │
├─────────┼───────┼─────────────┼───────────┼──────────┤
│ corp    │ error │ 09-15 09:00 │ -1d       │ 2        │
╰─────────┴───────┴─────────────┴───────────┴──────────╯
❌ corp: 失効(1d 前)。'awsp login --sso-session corp' を実行してください

$ awsp preflight; echo exit=$?
awsp preflight: AWS SSO 失効(corp 1d 前)。AWS を使う前に 'awsp login --sso-session corp' を実行してください
exit=1
```

### 状態の意味

| 状態 | 条件 |
|---|---|
| `ok` | トークンの期限内 |
| `warning` | 期限切れだが refresh token があり、猶予(既定 8 時間)以内。`awsp login <profile>` を実行する。refresh token で更新できればブラウザは開かない |
| `error` | legacy 形式の期限切れ、refresh token が無い、猶予超過、またはキャッシュを読めない。`awsp login` が必要 |
| `unknown` | トークンキャッシュが無い(未ログイン) |

判定はローカルキャッシュの期限と refresh token の有無を使います。値をデコードすることはありますが、トークン値を出力には含めません。実際の失効や更新可否はローカルだけでは確定できません。

壊れたキャッシュは該当セッションの error として表示し、他の profile の表示・切り替えは続けられます。通常の `awsp login` でもトークンキャッシュを修復できます。

一覧の Fetched と詳細の fetched は CLI がロール認証情報のキャッシュを取得・更新した時刻です。API の最終使用時刻ではなく、Go SDK の利用でも更新されません。JSON の `lastUsedAt` は既存の名前を維持しています。

期限内のトークンでも、profile 指定時の STS 確認で認証エラーになれば再ログインします。通信障害や権限不足ではブラウザを開かず、元のエラーを返します。開始 API の待機上限は 30 秒です。

### ログインの仕組み

Authorization Code + PKCE を Go で実装しています。`awsp login` は 127.0.0.1 の空きポートで待ち受けを始めてブラウザを開き、
「Allow access」を押すと localhost に戻って自動で完了します。書き出したトークンキャッシュは aws CLI や各言語の SDK がそのまま使います。

アクセスポータルの URL が `*.app.aws`(IPv6 対応の dual-stack に移した Identity Center)なら、認可は dual-stack の OIDC エンドポイント(`oidc.<region>.api.aws`)から始めます。IPv4 のエンドポイントから始めると、dual-stack の ACS URL だけを登録した IdP(Google Workspace など)がサインインを弾き、ブラウザに「サインイン認証情報を確認できませんでした」と出ます。URL から決められない場合は `AWS_USE_DUALSTACK_ENDPOINT=true` / `false` で指定できます。

## JSON 出力

`current` / `list` / `status` / `login` / `whoami` / `console` は `--json` で機械可読になります。すべて `schemaVersion` を持ち、トークン値は含みません。`list --json` は `AWS_PROFILE` が設定されていれば `currentProfile` にその名前を載せます。成功時の stdout 全体が 1 つの JSON になり、承認 URL や案内は stderr に出ます。whoami はフラットな profile / account / userId / arn、login は CLI と MCP 共通の型です。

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
      "summary": "失効(1d 前)。'awsp login --sso-session corp' を実行してください",
      "profiles": ["dev", "prod"]
    }
  ]
}
```

## その他のオプション

| オプション | 説明 |
|---|---|
| `--login-only` | profile は変更せずログイン状態だけ確認 |
| `--no-login` | caller identity の確認とログインを省略して反映処理のみ |
| `--shell[=posix\|fish]` | `awsp init` の関数が内部で使う出力モード。値なしは posix(bash / zsh の export / unset)、fish は `set -gx` / `set -e` |
| `-v, --verbose` | 詳細ログ |

## 端末と出力

- 表は端末幅に収まります。狭ければ優先度の低い列から落とし、それでも超えれば折り返します
- パイプ先や `NO_COLOR` では装飾を付けません。非 TTY では `COLUMNS` を幅として使います(無ければ 120)
- 引数なしの `awsp` を非 TTY で呼ぶと対話 UI を起こさず exit 2 で終わります
