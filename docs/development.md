# Development

## Prerequisites

- [mise](https://mise.jdx.dev/). [mise.toml](../mise.toml) pins go, [Task](https://taskfile.dev/), and the other tools

## Setup and everyday commands

```bash
mise install    # go, task, golangci-lint, goreleaser, syft
task fmt
task lint       # formatting, go vet, and lint, all through golangci-lint
task test       # with the race detector
task build      # ./bin/awsp
task check      # lint + test; CI runs exactly this
```

`cmd/cli_test.go` runs the commands from end to end. It starts the test binary as `awsp` and points it at a fake OIDC / SSO / STS server, so nothing leaves the machine.
Extend it when a change affects what a command prints, its exit code, or which APIs it calls.

## Where the code lives

| Directory | Role |
|---|---|
| `cmd` | CLI entry point and subcommands |
| `internal/awsp` | Use cases and JSON output types. `credential_source.go` decides where a profile's credentials come from |
| `internal/awsconfig` | Reading the config (profiles and sso-sessions) |
| `internal/ssocache` | State model for `~/.aws/sso/cache` and `~/.aws/cli/cache` (read-only) |
| `internal/ssologin` | Authorization Code + PKCE and device code login |
| `internal/awscli` | STS calls |
| `internal/mcp` | MCP server (four tools) |
| `internal/ui` | Lip Gloss v2 rendering parts |
| `internal/prompt` | Bubble Tea v2 interactive UI |
| `demo` | Remotion project for the intro video |

Coding conventions are in [AGENTS.md](../AGENTS.md). Design decisions and rejected alternatives are in [design.md](./design.md).

## Demo video

```bash
cd demo
npm install
npm run render   # out/awsp-demo.mp4
npm run stills   # out/still-*.png
```

MP4s and stills are not committed to git.

## Landing changes

The owner and agents do not open PRs. They push directly to `main` after verification.
From a separate worktree, put the change on top of the latest `origin/main` and land it the same way.

```bash
# Confirm that only the intended changes are committed
git fetch origin main
git log --oneline origin/main..HEAD
git diff --stat origin/main HEAD

# Land the verified commits only if they include the latest main
git merge-base --is-ancestor origin/main HEAD &&
  task check && task build &&
  git push origin HEAD:main
```

If `main` has moved ahead, bring in those changes and verify again.
External contributions are still welcome through Issues and Pull Requests.
CI runs on pushes to `main` and on Pull Requests.

## Releases

Confirm that CI succeeded on the commit you are releasing.
Run the following in a working directory with `main` checked out.

```bash
# Sync with the remote and confirm the commit to release
git pull --ff-only origin main
git log -1 --oneline

# Set VERSION to an unused tag name
task release-tag VERSION="${VERSION:?set a version starting with v}"
```

`task release-tag` creates and pushes the tag only when the local `main` matches `origin/main`.
A `v*` tag makes GoReleaser publish a GitHub Release and update the cask in `kagamirror123/homebrew-tap`.
Updating the tap needs `HOMEBREW_TAP_GITHUB_TOKEN` with write access to that repository.
Check the release config with `task release-check` and the artifacts with `task release-snapshot` beforehand.

### Dependency updates

- Go itself and Go modules are verified by the weekly `deps-update`, which pushes directly to `main` with a subject starting with `chore(deps): `.
- Dependabot opens PRs for GitHub Actions versions that are at least 7 days old, and they merge automatically once the required CI passes.
- Actions are pinned by `.github/workflows/actions.lock`. After changing a `uses:` line by hand, run `gh actions-lock`.
- `auto-release.yml` runs hourly on weekdays from 10:00 to 18:00 JST and publishes a patch release when the head of `main` is an untagged dependency update. It can also be started by hand.
