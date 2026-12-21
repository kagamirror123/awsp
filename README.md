# awsp

Switch AWS profiles in your shell and see which account and role you’re using.

[日本語](README.ja.md) · [38-second demo](https://github.com/user-attachments/assets/c5d0397e-0774-4040-b3ea-40bba1de78f0)

## Install

On macOS, install with Homebrew. For Linux or a standalone binary, download a [release](https://github.com/kagamirror123/awsp/releases/latest) and put `awsp` on your `PATH`.

```sh
brew install --cask kagamirror123/tap/awsp
```

## Switch profiles

Add the line for your shell to its startup file, then open a new terminal.
This lets `awsp` set `AWS_PROFILE` in the current shell.

| Shell | File | Add this line |
| --- | --- | --- |
| Zsh | `~/.zshrc` | `eval "$(awsp init zsh)"` |
| Bash | `~/.bashrc` | `eval "$(awsp init bash)"` |
| Fish | `~/.config/fish/config.fish` | `awsp init fish \| source` |

```sh
awsp          # Pick a profile from ~/.aws/config
awsp dev      # Switch to dev by name
awsp whoami   # Check the active identity
awsp status   # Check local SSO sessions
```

For file-backed SSO, `awsp` tries to renew expired sessions before opening your browser.
For AWS Credential Daemon, see the [configuration guide](docs/configuration.md#aws-credential-daemon).

[CLI](docs/usage.md) · [MCP for agents](docs/mcp.md) · [Development](docs/development.md) · [Design](docs/design.md) · [MIT](LICENSE)
