# awsp

シェルで AWS プロファイルを切り替え、接続先のアカウントとロールを確認できます。

[English](README.md) · [38 秒のデモ](https://github.com/user-attachments/assets/c5d0397e-0774-4040-b3ea-40bba1de78f0)

## インストール

macOS では Homebrew でインストールできます。
Linux や Homebrew を使わない環境では、[リリース](https://github.com/kagamirror123/awsp/releases/latest)から実行ファイルをダウンロードし、`PATH` の通った場所に `awsp` として置きます。

```sh
brew install --cask kagamirror123/tap/awsp
```

## プロファイルを切り替える

使っているシェルの設定ファイルに次の 1 行を追加し、ターミナルを開き直します。
これで `awsp` が現在のシェルの `AWS_PROFILE` を変更できます。

| シェル | 設定ファイル | 追加する行 |
| --- | --- | --- |
| Zsh | `~/.zshrc` | `eval "$(awsp init zsh)"` |
| Bash | `~/.bashrc` | `eval "$(awsp init bash)"` |
| Fish | `~/.config/fish/config.fish` | `awsp init fish \| source` |

```sh
awsp          # ~/.aws/config の一覧から選ぶ
awsp dev      # 名前を指定して dev に切り替える
awsp whoami   # 現在の接続先を確認する
awsp status   # ローカルの SSO セッションを確認する
```

ファイルで管理する SSO の期限が切れたら、ブラウザを開く前に自動更新を試みます。
AWS Credential Daemon を使う場合は[設定ガイド](docs/configuration.md#aws-credential-daemon)を参照してください。

[CLI](docs/usage.md) · [AI エージェント向け MCP](docs/mcp.md) · [開発](docs/development.md) · [設計](docs/design.md) · [MIT](LICENSE)
