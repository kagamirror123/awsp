# AGENTS

このリポジトリで作業するエージェント向けのガイド

## 目的

- `awsp` は AWS プロファイル切り替え CLI
- `~/.aws/config`(`AWS_CONFIG_FILE` があればそちら)の profile を選択して利用する
- caller identity は AWS SDK v2 で確認する
- ファイルで管理する SSO のセッション開始は aws CLI を使わず `internal/ssologin`(SDK 内製、既定は Authorization Code + PKCE)で行う
- AWS Credential Daemon に預けた SSO はローカルキャッシュで判定せず、awsp からログインしない。`credential_process` 専用の profile は SDK に任せる。[設定例](docs/configuration.md) と [設計判断](docs/design.md) を参照。

## リポジトリ前提

- 公開リポジトリ: `kagamirror123/awsp`
- ドキュメントや設定で旧オーナーや組織名を残さない

## 変更の反映

- 本人とエージェントは検証後に `main` へ直接 push する。本人が指定しない限り、PR は作らない。共通スキルの PR 手順よりこの運用を優先する。
- 別の worktree では最新の `origin/main` を起点にし、検証したコミットを `git push origin HEAD:main` で反映する。先に進んでいたら載せ直して再検証する。force push はしない。
- リリースは [開発手順](docs/development.md) に従い、対象のコミットと CI の成功を確かめてから `main` で行う。

## コミット規約

- Semantic Commit Messages に準拠
- 形式: `type(scope)?: メッセージ`
- メッセージ本文は日本語で書く
- 代表的な type: `feat` `fix` `docs` `refactor` `test` `chore` `ci`
- 例: `feat(list): テーブルヘッダの視認性を改善`

## 技術スタック

- Go 1.26+
- Cobra + Fang(ヘルプ・エラー表示・version)
- slog
- AWS SDK for Go v2
- Bubble Tea v2 / Bubbles v2 / Lip Gloss v2(D8)
- Taskfile
- mise

## 実装ルール

- 型は厳密に保つ
- 可読性優先で責務を小さく分割する
- docstring とコメントは日本語で書く
- 不要な抽象化は避ける
- エラーメッセージは利用者が次の行動を判断できる内容にする
- Cobra の `Short` / `Long` は日本語で書き始める(Fang が先頭の単語を Title Case にするため「AWS」が「Aws」になる)。設計番号(D1 など)は利用者向け文言に出さない

## 主要ディレクトリ

- `cmd`: CLI エントリとサブコマンド
- `internal/awsp`: ユースケースと JSON 出力の型
- `internal/awscli`: STS による本人確認と権限を絞った認証情報の発行
- `internal/awsconfig`: `~/.aws/config` の読み取り(profile と sso-session)
- `internal/ssocache`: `~/.aws/sso/cache` `~/.aws/cli/cache` の状態モデル(読み取り専用 ネットワーク禁止)
- `internal/ssologin`: SSO ログインフローの実装。既定は Authorization Code + PKCE、`--use-device-code` で device authorization flow に切り替え
- `internal/prompt`: TUI
- `internal/ui`: CLI 出力(カード・表・行・バッジ)の描画を Lip Gloss v2 に一本化する共通部品(D8)
- `internal/mcp`: MCP サーバー(stdio)。auth_status / list_profiles / whoami / login の 4 ツール

## 主要コマンド

- `awsp [profile]`
- `awsp current`
- `awsp list --json`
- `awsp status [--json]`
- `awsp preflight`
- `awsp login [profile]`
- `awsp whoami [profile]`(省略時は AWS_PROFILE)
- `awsp console [profile] [url]`(アクセスポータルの deep link でコンソールを開く。D31)
- `awsp scoped --profile <profile> --policy <名前> --reason <用途> -- <コマンド>`
- `awsp mcp`
- `awsp init zsh|bash|fish`
- `awsp completion zsh|bash|fish`(profile 名の補完付き。D29)

## 変更時のチェック

1. 初回やツールの更新時は `mise install` で [mise.toml](mise.toml) の版をそろえる。
2. Go の変更を `task fmt` で整形する。
3. `task check`（整形の確認、vet、lint、test）と `task build` を通す。
4. CLI の変更は一時的な `HOME` と `AWS_CONFIG_FILE` で `./bin/awsp` の表示と終了コードを確かめる。

## 備考

- `Taskfile` は `mise` がある場合に自動で `mise exec` を使う
- `awsp init zsh|bash|fish` で関数を導入すると `awsp <profile>` 実行時に親シェルへ反映される
- `--shell` はその関数が内部で使う出力モード。値なしは posix(export / unset)、`--shell=fish` は set -gx / set -e
- 配布は darwin / linux のみ(Windows は D25 で対象外)。依存更新の経路は [開発手順](docs/development.md) を参照。
