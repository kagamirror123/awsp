# Development

## Prerequisites

- [Task](https://taskfile.dev/)(`task` コマンド)
- `mise`(go と開発ツールの版を mise.toml で決める)

## セットアップと日常コマンド

```bash
mise install    # go と開発ツール(gofumpt・goimports・golangci-lint・goreleaser)。版は mise.toml
task fmt
task lint
task test
task build      # ./bin/awsp
task check      # 整形の確認 + vet + lint + test
```

## コードの置き場所

| ディレクトリ | 役割 |
|---|---|
| `cmd` | CLI エントリとサブコマンド |
| `internal/awsp` | ユースケースと JSON 出力の型 |
| `internal/awsconfig` | config の読み取り(profile と sso-session) |
| `internal/ssocache` | `~/.aws/sso/cache` と `~/.aws/cli/cache` の状態モデル(読み取り専用) |
| `internal/ssologin` | Authorization Code + PKCE と device code のログイン |
| `internal/awscli` | STS の呼び出し |
| `internal/mcp` | MCP サーバー(4 ツール) |
| `internal/ui` | Lip Gloss v2 の描画部品 |
| `internal/prompt` | Bubble Tea v2 の対話 UI |
| `demo` | 紹介動画の Remotion プロジェクト |

コーディング規約は [AGENTS.md](../AGENTS.md)、設計の決定と却下した案は [design.md](./design.md) にあります。

## デモ動画

```bash
cd demo
npm install
npm run render   # out/awsp-demo.mp4
npm run stills   # out/still-*.png
```

MP4 と静止画は git に入れません。

## 変更の反映

本人とエージェントは PR を作らず、検証後に `main` に直接 push します。
別の worktree でも、最新の `origin/main` に変更を載せてから同じ手順で反映できます。

```bash
# 意図した差分だけをコミットしたことを確認する
git fetch origin main
git log --oneline origin/main..HEAD
git diff --stat origin/main HEAD

# 最新の main を含む場合に限り、検証したコミットを反映する
git merge-base --is-ancestor origin/main HEAD &&
  task check && task build &&
  git push origin HEAD:main
```

先に `main` が進んでいた場合は、その変更を取り込んで検証し直します。
外部からの変更は従来どおり Issue や Pull Request で受け付けます。
CI は `main` への push と Pull Request で実行されます。

## リリース

リリースするコミットの CI が成功したことを確認します。
`main` をチェックアウトしている作業ディレクトリで次を実行します。

```bash
# リモートに合わせ、リリース対象のコミットを確認する
git pull --ff-only origin main
git log -1 --oneline

# VERSION に未使用のタグ名を指定する
task release-tag VERSION="${VERSION:?v で始まる版を指定してください}"
```

`task release-tag` は、ローカルの `main` が `origin/main` と一致するときだけタグを作成して push します。
`v*` タグで GoReleaser が GitHub Release を公開し、`kagamirror123/homebrew-tap` の cask を更新します。
tap の更新には対象リポジトリに書き込める `HOMEBREW_TAP_GITHUB_TOKEN` が必要です。
配布設定は `task release-check`、配布物は `task release-snapshot` で事前に確認できます。

### 依存更新

- Go 本体とモジュールは週次の `deps-update` が検証し、件名を `chore(deps): ` で始めて `main` に直接 push します。
- GitHub Actions の更新は Dependabot が PR を作り、必須 CI が通ると自動マージされます。
- `auto-release.yml` が平日 10〜18 時（日本時間）に毎時、`main` の先頭が未タグの依存更新ならパッチ版を公開します。手動でも起動できます。
