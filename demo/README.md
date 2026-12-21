# awsp demo video

A Remotion project that builds the `awsp` intro demo video (1920x1080 / 30fps / 38 s / no audio).
The terminal, interactive UI, browser approval card, and chat screen are all drawn in React (Remotion). No real screenshots are used.

## Rendering

```bash
npm install
npm run render   # writes out/awsp-demo.mp4
npm run stills    # writes out/still-<sec>s.png (2/8/15/24/32/37s)
```

`npm start` launches Remotion Studio so you can review along the timeline.

- Assumes Node v24 / npm. pnpm is not used.
- ffmpeg comes from the bundled `@remotion/compositor-*`, so no separate install is needed.
- The output (`out/`) and `node_modules/` are in `.gitignore`. MP4s and stills are not committed.

## Scenes and timing

| # | Time | Scene | Content |
|---|---|---|---|
| 1 | 0–3s | Title | `awsp` wordmark (remocn `SoftBlurIn`) + subtitle highlighted with `MarkerHighlight` |
| 2 | 3–12s | Human flow | Type `awsp` → interactive UI mock (left: profile list + auth state and time left, right: details) → ↓↓ to select `dev` → Enter → identity card → `✅ Set AWS_PROFILE=dev` |
| 3 | 12–19s | Auth | `awsp status` (State 🔴 error / Remaining `-11h`) → `awsp login --sso-session corp` → browser approval card (clicked with remocn `SimulatedCursor`) → `✅ AWS SSO Login` card → table switches to 🟢 ok (remocn `ValueSwap`) |
| 4 | 19–30s | Agent flow (climax) | Claude Code-style chat on the left, MCP JSON on the right. `auth_status` (error) → `login` (waiting for browser approval → approved) → `aws s3 ls --profile prod` → bucket list |
| 5 | 30–35s | Design highlights | Three cards appear in turn (remocn icons `CodeIcon` / `EyeOffIcon` / `ShieldIcon`) |
| 6 | 35–38s | Closing | `claude mcp add awsp -- awsp mcp` and `github.com/kagamirror123/awsp` → ends on the wordmark |

Frame ranges are defined in `SCENES` in `src/theme.ts` (at 30fps).

## remocn components used

Fetched from the registry API at `https://remocn.dev/r/<name>.json` and placed as-is in `src/components/remocn/` (a few have only the background color or import paths adjusted, noted in a comment at the top of the file).

- `soft-blur-in` — blur reveal of the wordmark (title / closing)
- `marker-highlight` — subtitle highlight (title)
- `mask-reveal-up` — label at the top left of each scene (`SceneLabel`). Adds an `align` prop (defaults to `center`, same as upstream)
- `staggered-fade-up` — URL display in the closing
- `simulated-cursor` — click effect on the browser approval card
- `value-swap` — State / Remaining switch in `awsp status`
- `caret` — blinking cursor while typing in the terminal
- `icon-code` / `icon-eye-off` / `icon-shield` (+ the shared library `icons-core`) — icons on the design highlight cards

`npx shadcn@latest add @remocn/<component>` asks for confirmation before creating `components.json`, and that prompt is interactive only. It cannot be answered in this environment (non-TTY), so it could not be automated.
The registry JSON was therefore fetched directly and the files placed by hand (the content is identical to what the CLI generates).

remocn's "replace the whole scene" transition components are for swapping text (replacing one phrase with another),
and could not be used between scenes. All scene transitions are a custom fade (`SceneFade`) built with `useCurrentFrame()` / `interpolate()`.

## Other structure

- `src/components/` — custom components: terminal window, identity card, status table, interactive UI mock, browser approval card, chat parts, and more
- `src/scenes/` — the six scenes
- `src/theme.ts` — colors (following the ANSI palette in `internal/ui/palette.go`) and frame ranges
- All profile names, account IDs, ARNs, and similar values shown are dummies (`123456789012` / `you@example.com`). No real values are used.
