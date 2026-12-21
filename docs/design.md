# awsp design decisions

This document records the decisions behind awsp, including the alternatives we rejected and why.

## 1. Purpose

awsp lets people switch AWS profiles in their shell. Its MCP server lets agents answer four questions before they use AWS.

1. Is the SSO session valid?
2. Which profile has the account and role I need?
3. Which identity does AWS see for that profile?
4. If the session has expired, how can I start a login and confirm that the user approved it?

## 2. Background

Over 60 days, awsp’s predecessor, authdoc, ran 1,230 preflight checks, detected 157 expired sessions, and ran 12 repairs.
Most of its value came from checking sessions when work began. The author cancelled the separate menu bar app, awsee, on 2026-09-16 and moved those checks into awsp.

## 3. Principles

- A public, general-purpose tool. Do not embed any specific person's config file names or role names.
- Never put token values or credentials in output, logs, or MCP results. Save them only at login, to the AWS CLI-compatible sso/cache (never for sessions stored in AWS Credential Daemon; D42). State checks use expiresAt and whether a refreshToken exists, and never expose token values that were read.
- Use local files for status checks and profile lists. Identity checks, login, and issuing scoped credentials can contact AWS.
- Error messages include the next command to run.

## 4. Decisions

| # | Topic | Decision | Reason |
|---|---|---|---|
| D1 | Delivery | Two exits, a CLI and an MCP server (stdio), sharing the same Go functions | A SessionStart hook can only call a CLI. For normal agent use, typed tools win on discoverability and structure |
| D2 | MCP tools | Four: auth_status / list_profiles / whoami / login | One-to-one with what agents need (§1) |
| D3 | login style | Blocking. Waits until the human approves, re-checks with STS, then returns | "Call login once → continue" closes the loop. authdoc's fix worked the same way, 12 times |
| D4 | login conventions | If locally unexpired and a profile is given, confirm with STS and log in again on an auth error / awsp owns the wait limit itself / past the limit, keep the flow running and return pending with the URL and code / a second start while one is in progress joins it | Avoids managing timeouts twice alongside the client, and makes retries possible. Since D12 moved the flow in-process, "kill the child process" is no longer needed, and a repeat call can join the same flow until the authorization expires (revised during implementation on 2026-09-16). In the CLI the flow ends with the process |
| D5 | AWS_CONFIG_FILE | Honor it. Drop the current hardcoded `~/.aws/config` | Agent sessions point at a different config. Today `awsp list` returns the human's config |
| D6 | Output contract | schemaVersion in JSON. MCP tools have an outputSchema | Models read this output, so make the contract explicit and changes detectable |
| D7 | preflight | CLI only. One line, no styling, exit code. Judged locally | For SessionStart hooks. Ports authdoc's state model |
| D8 | Rendering | Lip Gloss v2 only. Help and errors via Fang. TUI via Bubble Tea v2 | Ends the three-way split of pterm / go-pretty / lipgloss |
| D9 | TUI | List rows show auth state and a marker for the current profile. Details show the credential fetch time. **Revised 2026-09-25**: removed the time left from list rows (D34) | You can see "is it usable" at the moment of choosing. The time left was the access token's, so profiles in the same sso-session just repeated the same value |
| D10 | Non-TTY | If stdin is not a terminal, skip the TUI and exit with an error that includes the next command | An agent that starts the interactive UI by mistake does not hang |
| D11 | Switching | Leave switching AWS_PROFILE to the human's shell function (D24). Agents learn names from list_profiles and call with `--profile` | MCP cannot change environment variables in the agent's Bash |
| D12 | SSO login implementation | Implement **Authorization Code + PKCE** with a localhost redirect using the Go SDK’s `ssooidc` client. Write the CLI-compatible `~/.aws/sso/cache`. The human's `awsp login` uses the same code. Keep device code as an opt-in via `--use-device-code` | The URL and code come back structured, so D4 is straightforward. Before this, login was delegated to the CLI to save maintenance (`internal/awscli/client.go`); back then an in-house implementation had zero benefit. The requirements changed, so that decision is reversed. Condition: keep a step that verifies "`aws sts get-caller-identity` works with a token awsp wrote". **Revised 2026-09-16**: device code was adopted first, but on the author's Identity Center even the official CLI's `--use-device-code` was rejected on the approval screen with "Sign-in credentials could not be verified" (translated), and it turned out that the device code grant itself did not go through. Switched to PKCE, the CLI default. The OIDC client is registered fresh every time to avoid managing another cache. The registered URI has no port, so reuse is technically possible. **Added 2026-11-11**: the real cause of the device code rejection was not the grant but a mismatch between the IPv4 OIDC endpoint and the dual-stack ACS URL (D37) |
| D13 | login wait and notifications | The wait limit is 5 minutes by default, including start-up, and can be changed with a flag. Registration and start API calls have their own 30-second limit. In MCP, if the call deadline arrives while still starting, it also returns pending (phase=starting, no URL). Once the authorization URL is known, phase=authorizing. The shared work ends with the server's lifetime, the authorization expiry, or at most 15 minutes. In MCP, progress notifications carry the authorization URL (PKCE has no code; only device code adds a userCode). If the browser fails to open, put the authorization URL in the result and return at once (pending); the flow continues in the server, and the next login call joins and blocks | The URL reaches the human even on clients that do not display progress notifications |
| D14 | Unit of judgment | Per sso-session. If the config has several, judge them all; if any is error, overall is error | Profiles share a session, so judging per profile is redundant |
| D15 | Deriving a read-only config | **Withdrawn on 2026-09-16 and moved to rejected** (see §5) | — |
| D16 | Per-TTY state file | Not doing it | The ps approach was measured and does not work. Wait for demand |
| D17 | TUI layout | At 96 columns or wider, list on the left and details on the right; stacked on narrow terminals. Details scroll with PgUp/PgDn and stay on screen | No reason to break a familiar layout |
| D18 | Grace after expiry | 8 hours by default, changeable with `--grace` | IAM Identity Center's default session duration is 8 hours, and the refreshToken works only within it. The cache has no session end, so it is estimated from expiresAt |
| D19 | Command names | `status` / `preflight` / `whoami` / `login` / `mcp`. Keep `current` and `list` | Do not break existing users' habits |
| D20 | Distribution | Keep goreleaser. Homebrew tap added in D28. For MCP registration, document `claude mcp add awsp -- awsp mcp` in the README; do not build a generator command | Registration is one line |
| D21 | SessionStart hook | Not used in the author's environment. Keep `awsp preflight` as a CLI for those who want it | Hook output uses context every session, which is wasteful. MCP `login` turned recovery from a mid-task expiry into one call + one browser click, so checking up front is worth less (2026-09-16). The authdoc hook has been removed |
| D22 | Table width | Human-facing tables fit the terminal width (COLUMNS on a non-TTY, 120 if unset). Drop the lowest-priority columns first; if it still overflows, wrap. Truncate ID columns with "…". Put counts in the table instead of lists (such as profile names) | Long content breaks the table until it is unreadable (it happened with the status Profiles column on 2026-09-16). Tables are an overview; details belong to another command or JSON |
| D23 | Redoing login | Add `awsp login --force` to the CLI (logs in again even when valid). Do not expose it in MCP `login` | There was no way to re-check the screens and behavior. It stays out of the agent side so an agent never chooses on its own to open the browser while the session is valid (MCP keeps D4's "return at once if valid") |
| D24 | Shell integration | `awsp init` supports zsh / bash / fish. `--shell` with no value means posix (export / unset); `--shell=fish` means fish syntax (`set -gx` / `set -q ...; and set -e -g`). Each line of the fish output ends with `;` | With `completion` supporting four shells, a zsh-only switcher was a visible gap for a public tool. bash runs the same function as zsh. fish has no `export` / `unset`, so its syntax is separate. The trailing `;` is needed because fish turns command substitution into a list of lines and eval joins them with spaces. No PowerShell, since D25 drops Windows (2026-09-18) |
| D25 | Windows | Drop it from the build targets (darwin / linux, amd64 / arm64 only) | Browser auto-open is not implemented, there is no shell integration, and the author has no environment to verify. Dropping it honestly beats shipping a binary that does not work. If demand appears, bring it back together with honoring the `BROWSER` environment variable and PowerShell integration (2026-09-18) |
| D26 | Automatic releases for dependency updates | Dependabot opens weekly PRs for GitHub Actions updates, which merge automatically after the required CI passes. Go updates are D39. Hourly on weekdays from 10:00 to 18:00 JST, if the head of main is untagged and its author is Dependabot or its subject starts with `chore(deps): `, bump the patch version from the highest of all tags | Merges and tags created through `GITHUB_TOKEN` do not trigger the next push workflow, so a scheduled run calls release.yml. Tags were once placed off main, so all tags are checked |
| D27 | SBOM | goreleaser's `sboms` uses syft to attach an SPDX JSON per archive to the Release | A record of the public binaries' dependencies. Two lines of config and one step to install syft. Signing artifacts (cosign keyless) is not started; it leaves a record in Rekor's public log, so wait until there is demand (2026-09-18) |
| D28 | Homebrew tap | goreleaser's `homebrew_casks` generates and pushes a cask to `kagamirror123/homebrew-tap`. `brew install --cask kagamirror123/tap/awsp`. The binary is unsigned, so post-install removes the quarantine attribute (`hooks.post.install_steps` emits `postflight_steps`; the `postflight` that Homebrew deprecated is not used). Linux stays on curl from Releases | Since v2.10 goreleaser deprecates `brews` (formulae) and recommends casks for binary distribution. Casks are macOS-only, but awsp users are mostly on macOS, and few people install Homebrew on Linux. GITHUB_TOKEN cannot push to the tap, so a fine-grained PAT lives in Secrets (2026-09-18) |
| D29 | Profile name completion | Cobra's ValidArgsFunction returns profile names from the config for the positional arguments of `awsp` / `login` / `whoami`. Completion scripts are generated at release and bundled in the tar.gz and cask (Homebrew renames zsh's `awsp.zsh` to `_awsp`). The shell function passes `__complete` / `__completeNoDesc` through | Typing a dozen profile names exactly is a burden, and `awsp de<Tab>` is faster than opening the TUI. It reads only the config, with no network. `(unset)` is left out of the candidates because escaping parentheses in completion is hard to read. Without the pass-through, the function mistakes completion calls for a switch and adds `--shell` (2026-09-19) |
| D30 | currentProfile | Add `currentProfile` (the process's `AWS_PROFILE`) to `list --json` and MCP `list_profiles`. The MCP server inherits the environment of the shell that started it, so this is the human's choice. The tool description steers "use this unless told otherwise". schemaVersion stays 1 (an optional field added) | Under D11 agents cannot switch, and they picked the profile to call by guessing or asking. Passing the human's choice in one field saves round trips. With separate configs for humans and AI, the name may not be in this config, so the description says so (2026-09-19). **Limitation (2026-09-25)**: it only works when the agent is started from that shell. An agent started outside a shell, such as from a desktop app, has no `AWS_PROFILE`, so the field is absent. In all of the author's sessions since 9/16 it never appeared, but agents picked profiles fine from the request or the pasted prompt, so nothing was added |
| D31 | Opening the console | `awsp console [profile] [url]`. Builds an IAM Identity Center access portal deep link (`<start_url>/#/console?account_id=…&role_name=…[&destination=…]`) and opens it in the browser. Without a profile, uses AWS_PROFILE. destination is limited to https AWS consoles (`*.aws.amazon.com` / `*.amazonaws.com` and similar). Has `--no-browser` and `--json`. Not exposed in MCP | When awsee was cancelled, the judgment was that "the only value left for a GUI is the console deep link", and this brings that one point to the CLI. You move to the console with the profile you are using in the terminal. Console URLs in Slack or tickets land in whatever account you are signed in to, so destination points them at the right account. It only builds and opens a URL, touches no tokens, and uses no network. There is no use for an agent opening a browser, so it is not an MCP tool. Profiles without SSO need federation (sending credentials to GetSigninToken), so they are out of scope (2026-09-19) |
| D32 | MCP server instructions | Send brief instructions during MCP initialization. Use `list_profiles` and `--profile` for other accounts, call `login` for expired sessions, and use `awsp scoped` for operations that need a specific permission (D38). | On 2026-09-18, an agent that had first used another MCP server pinned to one account (whose instructions asked it not to use the AWS CLI) told the human "I'm only connected to this account" and asked them to read for it, and did not call list_profiles until corrected. Claude Code loads tools lazily, so tool descriptions are not read until searched. Instructions are read every session even when tools are lazy. The cost is about 70 tokens per session, the same kind of cost as D21. It is a short fixed text that prevents a failure that stopped a human's work, so the cost is accepted (2026-09-25) |
| D33 | Card width | The cards after switching and for `current`, `whoami`, `console`, and `login` get a frame only when they fit the terminal width; when they overflow, the frame is dropped and only indentation is used. The cards after switching and for `login` omit the ARN and show the role name taken from the ARN (for IAM Identity Center roles, the permission set name) and the UserId. See the ARN with `current` / `whoami` / `--json` | The frame width is set by the longest line, which was 133–137 columns with an ARN or console URL. On narrower terminals every line wrapped and the frame broke. Wrapping inside the frame mixes box characters into ARNs and URLs, so they can no longer be copied or clicked; when overflowing, drop the frame and let the terminal wrap. Without the ARN, the most-seen card, after switching, is about 60 columns and keeps its frame on most terminals (2026-09-25) |
| D34 | Showing time left | When auto-refresh works (a named sso-session with a refreshToken), do not show time left for ok. The `status` / `auth_status` / `preflight` summary says "Valid (auto-refresh)" in Japanese, and the Remaining column of the `status` table says "Auto-refresh" in Japanese. Remove time left from TUI list rows and the `list` table. Where auto-refresh does not work, such as the legacy form, keep showing time left. JSON keeps `expiresAt` / `remainingSeconds` and adds the optional field `autoRefresh` (schemaVersion stays 1) | The time left is for the access token (1 hour), which the SDK / CLI re-fetch with the refreshToken, so for ok it always reads just under an hour. It reads as "log in again in N minutes". On 2026-09-18 it showed "35m left" and then worked for 8 hours. The real deadline (session end) is not in the cache (Q12). In the TUI the same value repeated to the right of every profile and got in the way (2026-09-25) |
| D35 | Picking up a login from another process | While waiting for approval, re-read the token cache every 2 seconds. If a valid token different from the one before the wait appears, return with it without waiting for our own approval. `--force` does not re-read | D4's joining works only within one process, and each agent session runs its own `awsp mcp` process. On 2026-10-27 two sessions called login 90 seconds apart and opened two tabs; the author approved the later one, and the earlier session kept waiting for its own tab and failed after 10 minutes. The cache is CLI-compatible, so the SDK / CLI use a token no matter who wrote it. Only expiresAt and whether a refreshToken exists are read (§3). Merging flows into one across processes to avoid the second tab was not adopted: it adds cleanup for locks left by crashed processes, and all it prevents is one unapproved tab left open. `--force` is a redo for checking screens and behavior, so other updates do not end it (2026-11-09) |
| D36 | login after expiry | If the token has expired but a refreshToken exists, login first tries the same refresh as the SDK / CLI (`ssocreds.SSOTokenProvider`) before opening the browser, and returns with that token if it works. Otherwise it asks for browser approval as before. The warning guidance changes from "tries to auto-refresh on use" to "run login", and the MCP descriptions also tell agents to call login for anything but ok. This settles Q10 | Between 2026-10-14 and 10-26 warning appeared 5 times, and all 5 auto-refreshes failed. Following the guidance, agents called aws first, failed, and only then called login. warning is D18's estimate, and the session end is not in the cache (Q12), so it is unreliable. But having agents call login on warning would ask for browser approval even when a refresh would work, against D23. If login tries a refresh first, agents need only be told "call login for anything but ok". It also tries for error past the grace period if a refreshToken exists, because refresh works in organizations that set the Identity Center session longer than 8 hours, and a failure costs one API call (2026-11-10) |
| D37 | Dual-stack Identity Center | If the access portal URL is `*.app.aws`, use the dual-stack endpoint (`oidc.<region>.api.aws`) for both the OIDC API and the authorization URL. Follow `AWS_USE_DUALSTACK_ENDPOINT` when set. Only OIDC goes dual-stack; other SDK calls (STS and so on) are unchanged | Since 2026-11-10, starting authorization at the IPv4 `oidc.<region>.amazonaws.com` makes Identity Center put the IPv4 ACS URL (`<region>.signin.aws/...`) in the SAML request. A Google Workspace SAML app holds only one ACS URL, and only the dual-stack `<region>.sso.signin.aws/...` was registered, so Google rejected the request and the browser showed "Sign-in credentials could not be verified" (translated). Until then authorization went through the access portal (`*.app.aws`), so it worked. Signing in to the portal first skips SAML and works (the success at 15:02 on 11/10 was this). The AWS CLI has the same reports (aws/aws-cli#10507, #10834). The device code rejection on 9/16 had the same cause (D12). A `*.app.aws` portal marks a move to dual-stack, at which point the IdP also switched to the dual-stack ACS URL. For cases the URL cannot decide, such as an issuer-URL-style start URL, an environment variable can override it. Extending dual-stack to the whole SDK could break services and regions without dual-stack, so it is limited to OIDC (2026-11-11) |
| D38 | Running a command with scoped-down credentials | `awsp scoped --profile <p> --policy <name\|path> --reason <purpose> -- <command>`. STS GetScopedCredentials layers policies over the profile's credentials and passes them, as environment variables, only to the command after `--`. Policies are `~/.config/awsp/policies/<name>.json` or a path, and users provide the content (awsp ships none). If `always.json` exists, it is always the first layer. `{{key}}` is replaced by `--set key=value`, with values limited to alphanumerics and some symbols. The config for the source credentials can differ from `AWS_CONFIG_FILE` via `--source-config` or `AWSP_SCOPED_CONFIG_FILE`. The default lifetime is 15 minutes. `--reason` is required and recorded in the CloudTrail issuance event (limited to ASCII because STS accepts only up to Latin-1). Credentials are never printed | The agent's default stays read-only, while the one command that needs a write gets scoped-down permissions. The boundary is the credentials themselves, not a deny in the tool (separate from §5's "write-blocking logic"). Policy content depends on the user's environment, so per §3 nothing is embedded. Scoped credentials cannot be revoked individually, so the default lifetime is short (this session, 2026-11-21) |
| D39 | Updating Go modules and Go itself | Every Monday at 10:00 JST the local deps-update picks versions published more than 3 days ago. After `task check` and `task build` succeed, it pushes directly to main with a subject starting with `chore(deps): ` | Uses the same verification as the other personal repositories, and the subject identifies the commit for D26's automatic release |
| D40 | Dev tool versions | Versions of gofumpt, goimports, golangci-lint, and goreleaser live in [tools] in mise.toml. Locally `mise install`; CI installs the same versions with mise-action, and go also uses the mise.toml version. Release also uses the mise.toml go version and does not restore caches. Dropped the Taskfile `tools` task and its pinned versions | Versions were pinned in two places, Taskfile and ci.yml, and the weekly dependency update (D39) did not bump them. On 2026-12-06, raising go to 1.27 made golangci-lint v2.10.1 fail type checking because it could not read go 1.27's standard library. With mise.toml, the dependency update bumps them with a cooldown, mise verifies the artifacts, and CI and local versions match (until then CI used go 1.26.7 from go.mod and local used mise's 1.26.0). golangci-lint officially recommends the release binary over go install. The Taskfile `tools` task skipped tools already installed, so raising a version left the old one in place locally (2026-12-06) |
| D41 | Unused `--set` | A `--set key=...` whose `{{key}}` appears in none of the layered policies is an error, and no credentials are issued | Silently dropping it hides a policy mix-up at issuance. On 2026-12-09, in the author's environment, the Athena preset was split in two by whether it keeps the result location in S3. Issuing with the variant that has no result location while still passing the old `--set results=...` would reveal the missing permission only midway through running Athena |
| D42 | SSO stored in AWS Credential Daemon | If `[sso-session]` has `credential_storage = daemon`, or a profile using that session has `credential_daemon`, judge the session as held by the daemon (for the legacy form, the profile's `credential_daemon`). The judgment lives in one place, `awsconfig.SSOSession.Daemon`. Stored sessions are excluded from status / preflight / auth_status; list shows `daemon` and the TUI shows 🔐. login (explicit in CLI / MCP, and automatic in `current` and switching) refuses before reading the cache and points to `aws sso login`. Switching continues without an SDK check, and `current` / `whoami` point to `aws sts get-caller-identity`. Profiles with only `credential_process` are left to the SDK; awsp does not hold the command string. No new commands, dependencies, or JSON fields | When stored in the daemon, tokens are not written to `~/.aws/sso/cache`. If awsp logged in, it would leave a plaintext token in a file, against the choice to store it in the daemon. The AWS SDK for Go (as of v1.34) cannot read `credential_daemon` and uses `sso_session` before `credential_process`, so an SDK check would either answer with a token left from before the move or wrongly judge the session expired. Even after switching back to `credential_storage = file`, the AWS CLI removes the profile's `credential_daemon` only at the next sign-in, so until then it is treated as daemon (2026-12-21) |
| D43 | Changes by the owner and agents | Verify locally and push directly to main. Keep PRs from outside contributors and the required CI for Dependabot | Personal changes land with existing admin rights, without the steps of opening and merging a PR. Releases use `task release-tag`, which confirms main matches origin/main (2026-12-21) |

## 5. Rejected alternatives

| Alternative | Reason | Source |
|---|---|---|
| Menu bar GUI / awsp as a GUI backend / Go + systray integration | Cannot read AWS_PROFILE from other shells or switch them. Cost of maintaining a JSON boundary between two languages | `awsee-cancelled-awsp-ai-native`, `awsee-rebuild-from-authdoc` |
| Embed an LLM to choose profiles in natural language | A fuzzy filter is enough for a dozen profiles. It only adds network dependence and key management | This session |
| Put write-blocking logic in awsp | The boundary is credential separation (a read-only config); a deny in the tool is not a boundary | `ai-aws-readonly-guardrail` |
| login returns the URL and code and exits at once, and auth_status confirms | More round trips. Blocking (D3) was adopted | This session |
| `awsp derive` (generate a read-only config with only sso_role_name replaced) | Implemented once, then withdrawn. It was the same as one sed line, used only at first setup and when adding profiles. It locked the use case to one approach, "split configs and show AI a read-only one", and was the only write command, outside the core of the public tool (read local state, log in, show it to agents). Drift in config-agent is a problem of "knowing", not "creating", and a generator does not solve it. How to make one stays in the README as a single sed line | This session (2026-09-16) |
| Separate names for the binary and the function (`awsp` stays the binary, switching becomes a function like `ap`; the same shape as zoxide's `z` and Granted's `assume`) | It removes the oddity of `which awsp` returning a function definition instead of a path, but you then remember two names, `awsp list` and `ap dev`. A child process cannot change the parent shell's environment, so making switching a function is unavoidable, and the only cost of today's single name is how `which` looks. No functional difference | This session (2026-09-18) |
| Suggest candidates for typos (`awsp lit` → "Did you mean: awsp list") | The author's shell history had `lit` / `sattus` / `consple` / `agoop-edv` / `agoop0dev`, all ending with just "profile not found", but the author decided to skip it | Review of usage history (2026-09-25) |

## 6. State model

### 6.1 SSO sessions (auth_status / preflight)

The only input is `expiresAt` and whether a `refreshToken` exists in `~/.aws/sso/cache/<sha1(sso_session name)>.json`.
Sessions stored in AWS Credential Daemon are not in a file, so they are not judged (D42).
For the legacy form (`sso_start_url` written directly), the key is `sha1(start URL)`.

| State | Condition | Display |
|---|---|---|
| ok | expiresAt is in the future | Valid (auto-refresh). Where auto-refresh does not work, such as legacy, valid (time left) (D34) |
| warning | Named sso-session, expired but with a refreshToken, within the grace period | Points to awsp login. login tries to refresh with the refreshToken before opening the browser (D36) |
| error | Legacy and expired, no refreshToken, past the grace period, or a cache read error | Expired. Points to `awsp login` |
| unknown | No cache file | Not logged in |

The grace period defaults to 8 hours (D18). The real expiry of the refresh token cannot be known from the cache, so auto-refresh is not guaranteed to succeed. The legacy form is not auto-refreshed by the SDK/CLI. A corrupt cache does not stop judging other sessions; that session gets a diagnostic and becomes error.

### 6.2 Credential fetch time per profile (TUI / list_profiles)

Uses the mtime and `Credentials.Expiration` of `~/.aws/cli/cache/<sha1(json)>.json`.
The mtime is when the CLI fetched or refreshed the credentials, not the time of the last API call. Go SDK use does not update it.
It is displayed as Fetched, and the existing JSON field name `lastUsedAt` is kept for compatibility.

The key is the SHA-1 of `{"accountId","roleName","sessionName"}` as JSON with sorted keys, no whitespace, and ASCII escaping.
The legacy form uses `startUrl` instead of `sessionName`. Only Expiration is read from `Credentials`.
Read errors go into the profile's diagnostics and do not stop the whole list or switching to other profiles.

### 6.3 JSON contract

The CLI JSON of `current` / `list` / `status` / `login` / `whoami` and every MCP output carry `schemaVersion: 1`.
whoami keeps profile / account / userId / arn flat. login uses a type shared by the CLI and MCP, and its status is ok or pending.
The CLI prints JSON to stdout only on success, and the URL and approval guidance to stderr. MCP keeps managing the continuing flow and notifications.
New optional fields are added in version 1; the version goes up for changes that break the meaning or type of existing fields.

## 7. Commands and tools

| Feature | CLI | MCP |
|---|---|---|
| Auth state | `awsp status [--json]` / `awsp preflight` | auth_status |
| Profile list | `awsp list --json` | list_profiles |
| Caller identity | `awsp current --json` / `awsp whoami <profile>` | whoami |
| Open the console | `awsp console [profile] [url]` | None (for humans, D31) |
| Run with scoped-down credentials | `awsp scoped ... -- <command>` | None (pointed to in instructions, D38) |
| Login | `awsp login [profile]` | login |
| Switching | `awsp <profile>` (zsh / bash / fish function, D24) | None (D11) |
| MCP server | `awsp mcp` | - |

## 8. Open questions

Add issues that come up during implementation here, and move them to §4 once decided.

| # | Question | Current recommendation |
|---|---|---|
| Q11 | A permanent fix for Fang's help and error display title-casing the first word of descriptions ("AWS" → "Aws") | Work around it by starting descriptions in Japanese (codified in AGENTS.md). Errors are printed verbatim by a custom handler. Replace this if Fang adds an option to disable it |
| Q12 | Even within 8 hours of expiry, the refresh token may be invalid | The session end since the first authentication is not in the cache. Do not build a separate history; show warning as an estimate and point to login. login tries a refresh first (D36), so a wrong estimate costs only one extra API call. Legacy is error |

## 9. Stack

See [go.mod](../go.mod) for the current dependency versions.

| Role | Choice |
|---|---|
| MCP | `modelcontextprotocol/go-sdk` over stdio |
| TUI | Bubble Tea v2, Bubbles v2, Lip Gloss v2 |
| CLI | Cobra and Fang |
| AWS | AWS SDK for Go v2, including `ssooidc` |
| Tests | TUI uses goldens that run Update and commands synchronously, with a non-blinking cursor and a fixed time and time zone. MCP uses the in-memory transport |

## 10. Implementation and verification

AWS_CONFIG_FILE, JSON, non-TTY, status / preflight, PKCE login, MCP, and unified rendering are implemented.
Derived config generation was withdrawn (D15). The 2026-09-18 review fixed auth recovery, corrupt caches, MCP concurrency and deadlines, JSON output, and fitting the TUI to the terminal width.
D24–D28 were implemented the same day. D29–D31 on 2026-09-19, D32–D34 on 2026-09-25, D35 on 2026-11-09, D36 on 2026-11-10, D37 on 2026-11-11, and D38 on 2026-11-21 (D38 was verified on a real account: allow, deny, two-layer stacking, and an aws:CalledVia condition that allows only calls through CloudFormation). D41 on 2026-12-09 and D42 on 2026-12-21 (D42 verified daemon-managed SSO with a test config, and switching and identity checks through credential_process with credsd v0.4.0 and real AWS). The bash / zsh functions were verified with the real binary through applying `awsp <profile> --no-login`. fish is not in the author's environment, and its syntax has not been checked.

The real-AWS check for D12 was done on 2026-09-16: `aws sts get-caller-identity --profile <profile>` succeeded with the cache written by `awsp login <profile>`, the token file had the same 8 keys as the CLI's, permissions 0600, and a refreshToken. The automated tests for the review fixes use no real AWS; they use OIDC/STS fakes, an isolated cache, and a localhost callback.

The real-environment compatibility check needed before a release is done by the user running `awsp login <profile> --force`, then `aws sts get-caller-identity --profile <profile>`.

The hook was removed from the author's environment on 2026-09-16 (D21). Nothing of the predecessor tool authdoc remains in use.

## 11. References

- Shape of authdoc's `status --json`: schemaVersion / generatedAt / overall / targets[]{id, state, summary, expiresAt, remainingSeconds, detail}
- The predecessor tool authdoc's design and measurements (key derivation for sso/cache and cli/cache, the principle of never exposing token values) are folded into §6 above
