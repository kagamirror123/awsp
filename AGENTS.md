# AGENTS

A guide for agents working in this repository.

## Purpose

- `awsp` is a CLI for switching AWS profiles.
- It selects and uses a profile from `~/.aws/config` (or `AWS_CONFIG_FILE` when set).
- It checks caller identity with the AWS SDK for Go v2.
- It starts file-managed SSO sessions without the AWS CLI, through `internal/ssologin` (built on the SDK; Authorization Code + PKCE by default).
- For SSO sessions managed by AWS Credential Daemon, skip local cache checks and automatic login. Let the SDK handle profiles that use only `credential_process`. See the [configuration examples](docs/configuration.md) and the [design decisions](docs/design.md).

## Repository

- Public repository: `kagamirror123/awsp`
- Do not leave former owner or organization names in docs or settings.
- Write Markdown in English. Keep the root `README.md` short and update its Japanese translation, `README.ja.md`, alongside it.

## Landing changes

- The owner and agents push directly to `main` after verification. Do not open a PR unless the owner asks for one. This rule takes precedence over the PR steps in shared skills.
- In a separate worktree, start from the latest `origin/main` and land verified commits with `git push origin HEAD:main`. If `main` has moved ahead, rebase onto it and verify again. Never force-push.
- Release from `main` by following the [development guide](docs/development.md), after confirming the target commit and its CI success.

## Commit conventions

- Follow Semantic Commit Messages.
- Format: `type(scope)?: message`
- Write the message in Japanese.
- Common types: `feat` `fix` `docs` `refactor` `test` `chore` `ci`

## Tech stack

- Go 1.27+
- Cobra + Fang v2 (help, error display, version)
- slog
- AWS SDK for Go v2
- Bubble Tea v2 / Bubbles v2 / Lip Gloss v2 (D8)
- Taskfile
- mise

## Implementation rules

- Keep types strict.
- Favor readability and split responsibilities into small units.
- Write docstrings and comments in Japanese.
- Avoid unnecessary abstraction.
- Write error messages that tell the user what to do next.
- Start Cobra `Short` / `Long` text in Japanese. Fang title-cases everything up to the first space, flag descriptions included, which turns "AWS" into "Aws". Do not show design IDs (such as D1) in user-facing text.

## Main directories

- `cmd`: CLI entry point and subcommands
- `internal/awsp`: use cases and JSON output types. `credential_source.go` decides where a profile's credentials come from
- `internal/awscli`: identity checks through STS and issuing scoped-down credentials
- `internal/awsconfig`: reading `~/.aws/config` (profiles and sso-sessions)
- `internal/ssocache`: state model for `~/.aws/sso/cache` and `~/.aws/cli/cache` (read-only, no network)
- `internal/ssologin`: SSO login flows. Authorization Code + PKCE by default; `--use-device-code` switches to the device authorization flow
- `internal/prompt`: TUI
- `internal/ui`: shared parts that render all CLI output (cards, tables, lines, badges) with Lip Gloss v2 (D8)
- `internal/mcp`: MCP server (stdio) with four tools: auth_status / list_profiles / whoami / login

## Main commands

- `awsp [profile]`
- `awsp current`
- `awsp list --json`
- `awsp status [--json]`
- `awsp preflight`
- `awsp login [profile]`
- `awsp whoami [profile]` (defaults to AWS_PROFILE)
- `awsp console [profile] [url]` (opens the console through an access portal deep link; D31)
- `awsp scoped --profile <profile> --policy <name> --reason <purpose> -- <command>`
- `awsp mcp`
- `awsp init zsh|bash|fish`
- `awsp completion zsh|bash|fish` (with profile name completion; D29)

## Checks before landing

1. On first setup or after a tool update, run `mise install` to match the versions in [mise.toml](mise.toml).
2. Format Go changes with `task fmt`.
3. Pass `task check` (golangci-lint for formatting, vet, and lint, plus tests with the race detector; CI runs the same) and `task build`.
4. For CLI changes, extend `cmd/cli_test.go`, which runs awsp against a fake AWS, and check the output and exit codes of `./bin/awsp` with a temporary `HOME` and `AWS_CONFIG_FILE`.

## Notes

- `Taskfile` uses `mise exec` automatically when `mise` is available.
- After installing the function with `awsp init zsh|bash|fish`, `awsp <profile>` applies the change to the parent shell. The function passes every registered subcommand straight to the binary.
- `--shell` is the output mode that function uses internally. With no value it prints posix (export / unset); `--shell=fish` prints set -gx / set -e.
- Builds ship for darwin / linux only (Windows is out of scope per D25). See the [development guide](docs/development.md) for how dependencies are updated.
