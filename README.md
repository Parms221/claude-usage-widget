<div align="center">

# Claude Usage Widget

**A native Windows 11 taskbar widget for your Claude plan usage — the 5-hour
session and the weekly limits live in the taskbar, and one click opens a
dashboard of your Claude Code activity by model, project and session.**

[Español](README.es.md)

[![CI](https://github.com/Parms221/claude-usage-widget/actions/workflows/ci.yml/badge.svg)](https://github.com/Parms221/claude-usage-widget/actions/workflows/ci.yml)
[![Security](https://github.com/Parms221/claude-usage-widget/actions/workflows/security.yml/badge.svg)](https://github.com/Parms221/claude-usage-widget/actions/workflows/security.yml)
![Windows 11](https://img.shields.io/badge/Windows%2011-widget-0078D4?logo=windows11&logoColor=white)
![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)
![No CGo](https://img.shields.io/badge/CGo-none-success)
![License](https://img.shields.io/badge/license-MIT-green)

<br>

<img src="docs/dashboard-dark.png" width="840" alt="Dashboard, dark theme">

A pill that lives *inside* the taskbar…

<img src="docs/pill-dark.png" width="190" alt="Taskbar pill">

…and opens a dashboard drawn natively with Direct2D.

</div>

---

## Features

- **Taskbar pill** — Claude spark, session percentage, a mini bar and a
  countdown until the 5-hour window frees up. It is a real *child window of
  the taskbar* drawn with per-pixel transparency: it has no background of
  its own, so it matches the bar under any theme, accent color or wallpaper,
  never fights the shell over z-order, and disappears together with the bar
  when a game or a video goes full screen.
- **Dashboard** — six views behind one click:

  | View | What it shows |
  | --- | --- |
  | **Resumen** | Session, week, tokens and prompts today with sparklines; stacked token trend per model; share per model; recent sessions |
  | **Límites** | Every limit of the plan (session, week, per-model week) with how much of the window has elapsed and where the current pace lands; usage by surface (Claude Code, chats…); tokens per model in the plan week |
  | **Modelos** | Trend plus a table: tokens, share, input / output, cache written / read, subagent share |
  | **Proyectos** | Tokens, sessions, prompts, main model and last activity per project (git worktrees count towards their repository) |
  | **Sesiones** | Every conversation: title, project, model, active time, prompts, tokens |
  | **Actividad** | Streak, active days, peak day, weekday × hour heat map, calendar, kinds of token |

  with a 7 / 30 / 90 day range, exact figures on hover, and light and dark
  themes (following Windows or pinned).

  <img src="docs/limits-dark.png" width="415" alt="Limits view"> <img src="docs/activity-light.png" width="415" alt="Activity view, light theme">
  <img src="docs/models-light.png" width="415" alt="Models view, light theme"> <img src="docs/sessions-dark.png" width="415" alt="Sessions view">

- **Native rendering** — plain Win32 windows painted with Direct2D and
  DirectWrite, called from pure Go. No WebView2, no browser processes, no
  HTML.
- **Official numbers** — the limits come from the same OAuth usage endpoint
  that Claude Code's `/usage` screen reads. Everything else is aggregated
  from your local Claude Code transcripts (incremental, deduplicated).
- **Respectful token handling** — an expired access token is refreshed by
  invoking the official CLI (`claude -p .`), never by calling the OAuth
  refresh endpoint directly, so your Claude Code session is never invalidated.
- **Reliable autostart** — "Iniciar con Windows" registers a per-user
  Scheduled Task with a 10-second logon delay (the `Run` registry key is
  silently skipped by SmartScreen for unsigned executables).
- Single ~7 MB executable. Pure Go, **zero CGo**, no frameworks, no runtime
  to install; the only module dependency is `golang.org/x/sys`.

> The UI is currently Spanish-only. PRs adding localization are welcome.

## How it works

| Data | Source |
| --- | --- |
| Session (5 h) and weekly utilization, per-model weekly limits, usage by surface, reset times | `GET https://api.anthropic.com/api/oauth/usage`, authenticated with your local Claude Code OAuth token |
| OAuth token, plan tier (`Max · 5x`, …) | `%USERPROFILE%\.claude\.credentials.json` (written by Claude Code) |
| Tokens per model, project, session, day and hour; prompts; streak | `%USERPROFILE%\.claude\projects\**\*.jsonl` transcripts, deduplicated by `message.id + requestId` |

The endpoint is polled every 5 minutes (configurable) with automatic backoff
on rate limiting. The transcripts are read incrementally — only the bytes
appended since the last pass — every 30 seconds while the dashboard is open
and every 5 minutes otherwise; the aggregates are kept in a small cache so a
restart does not read everything again. Everything runs locally; nothing is
sent anywhere except the usage request to Anthropic's API.

## Requirements

- Windows 11.
- [Go](https://go.dev/dl/) ≥ 1.26 to build.
- A logged-in [Claude Code](https://claude.com/claude-code) installation
  (`claude login`) — Pro, Max, Team or Enterprise plan.

## Build & run

```powershell
git clone https://github.com/Parms221/claude-usage-widget.git
cd claude-usage-widget
.\build.ps1          # manifest check + go vet + go build (windowed, stripped)
.\ClaudeUsageWidget.exe
```

| Flag | Effect |
| --- | --- |
| `-debug` | Verbose logging |
| `-demo` | Made-up data: no network, no transcripts read. For trying it out and for screenshots |
| `-offline` | Your real local history, without ever calling the usage endpoint |
| `-id name` | Run a second copy next to the installed one (own instance lock, window and log; never writes the config) |
| `-margin N`, `-theme t`, `-open View`, `-scale F` | Development helpers: override `marginX` or the theme for one run, open the dashboard on a view at startup, force the UI scale |

The executable carries `app.manifest` (Windows 8+ compatibility and DPI
awareness) through the committed `rsrc_windows_amd64.syso`. After editing the
manifest, regenerate it with `go run ./tools/mkmanifest`.

## Usage

- **Click the pill** to open the dashboard; click anywhere else, press `Esc`,
  or click the pill again to close it.
- **Pin** (top right) keeps it open when it loses the focus and lets you drag
  it by its top bar.
- **Sidebar** — the six views, and under *Ajustes*: theme (Auto → Light →
  Dark), start with Windows, open claude.ai's usage page, quit.
- **7 d / 30 d / 90 d** changes the range of every view except *Límites*.
- **Actualizar** (or `F5`) asks for a fresh reading and re-reads the
  transcripts; the endpoint's cooldown still applies.
- Hover the charts for exact figures; the mouse wheel scrolls the tables.

## Configuration

`%APPDATA%\ClaudeUsageWidget\config.json` (created on first run):

| Field | Default | Description |
| --- | --- | --- |
| `theme` | `auto` | `auto` follows Windows; `dark` / `light` pin it |
| `overlayTaskbar` | `true` | Embed the pill in the taskbar; `false` floats it above the work area |
| `marginX` | `16` | Left offset in logical pixels |
| `pollSeconds` | `300` | Usage endpoint poll interval (clamped to 120 s minimum: the endpoint rate limits hard) |
| `scanDays` | `90` | How far back the transcripts are read, 8–365 (bounds the calendar and the streak) |
| `rangeDays` | `30` | Range shown by the dashboard: `7`, `30` or `90` (its selector writes this) |
| `autoRefreshCli` | `true` | Allow `claude -p .` to renew an expired token |
| `planLabel` | — | Override the plan caption under the title |

Next to it live `widget.log` (appended across runs, rotated to `widget.log.1`
past 512 KB), `usage-cache.json` and `history.cache` (the transcript
aggregates; safe to delete, it is rebuilt).

The last successful reading is cached in `usage-cache.json`, so a cold start shows real numbers (flagged as stale, with the time of the reading) while the endpoint is unreachable or rate limited. On a 429 the widget backs off 5 → 10 → 20 → 40 → 60 minutes, honouring `Retry-After` when the server sends a usable one; retrying faster only renews the limit.

## Architecture

```
main.go                  wiring: single instance, poller, history loop, model
app.manifest             Windows 8+ compatibility (layered child windows), DPI
tools/mkmanifest         writes the manifest into rsrc_windows_amd64.syso
internal/winutil         pure Win32: windows, DIB surfaces, layered presentation,
                         taskbar parenting, DWM corners, scheduled task, OS theme
internal/d2d             minimal Direct2D / DirectWrite binding over COM vtables,
                         plus the SVG path parser for the logo
internal/auth            Claude Code credentials + CLI-driven token refresh
internal/api             OAuth usage endpoint client (limits, models, surfaces)
internal/history         incremental JSONL aggregation by hour × model × session
                         and the queries over it (models, projects, sessions…)
internal/vm              typed view-model and formatting
internal/ui              immediate-mode UI: canvas, widgets, charts, tables,
                         the pill and the dashboard
```

Two windows draw from the same model:

- The **pill** is parented into `Shell_TrayWnd` (`SetParent`), so full-screen
  detection, z-order and taskbar-hiding come for free. It is a *layered
  child window* presented with `UpdateLayeredWindow` and premultiplied
  alpha: only the glyphs are opaque and the taskbar shows through the rest.
  It gets its mouse input directly — no overlay window, no hooks.
- The **dashboard** is a regular top-level popup: topmost while open, closes
  on focus loss or `Esc`, hides with `SW_HIDE`. It also owns the message
  loop and receives `TaskbarCreated`, recreating the pill if Explorer
  restarts.

More implementation notes (the fun ones):

- Direct2D and DirectWrite are driven through raw COM vtables with
  `syscall.SyscallN` — no CGo and no binding library. Frames go to an
  `ID2D1DCRenderTarget` bound to a 32-bpp DIB, rasterized on the CPU: they
  are small and drawn only when something changes, and it spares the process
  a Direct3D device.
- A window that is layered *before* it is parented into the taskbar is never
  composed there; it has to become a child first and layered afterwards. And
  without the Windows 8 `supportedOS` entry in the manifest the OS refuses
  layered child windows altogether — hence `tools/mkmanifest`, which writes
  the COFF resource object by hand so a plain `go build` is enough.
- The UI is immediate mode: every frame is drawn from the model and the
  cursor position, registering its clickable regions as it goes. There is no
  widget tree and no retained state beyond the scroll offsets.
- Fully transparent pixels of a layered window do not receive the mouse, so
  the pill fills its rectangle with alpha 1/255: invisible, but clickable.
- A session resumed over three weeks is not a three-week session: the
  "active time" column adds up only the gaps between events shorter than
  five minutes.
- The config loader tolerates UTF-8 BOMs, PowerShell 5.1's favorite gift.

## Troubleshooting

| Symptom | Where to look |
| --- | --- |
| Pill shows `—`, status says "Inicia sesión" | Run `claude login`; the widget reads Claude Code's credentials |
| "Límite de consultas · reintento en …" | Endpoint rate limit (429); the widget backs off and recovers alone |
| Widget didn't start at logon | Task Scheduler → `ClaudeUsageWidget` shows the last run result |
| Pill missing from the taskbar | Launch the exe again: the running copy re-attaches its pill and opens the dashboard (it also re-checks by itself every 30 s) |
| Numbers look off after an update | Delete `history.cache`; the transcripts are read again |
| Anything else | `%APPDATA%\ClaudeUsageWidget\widget.log`, or run with `-debug` |

## Credits

- Monitoring approach inspired by
  [Claude-Code-Usage-Monitor](https://github.com/CodeZeno/Claude-Code-Usage-Monitor).
- Spark path from [Simple Icons](https://simpleicons.org/); interface icons
  from Segoe Fluent Icons, the system font.

## Disclaimer

This is an **unofficial**, community-built tool. It is not affiliated with,
endorsed by, or sponsored by Anthropic. "Claude" and the Claude spark logo
are trademarks of Anthropic, PBC, used here only to identify the service the
widget reports on.

## License

[MIT](LICENSE)
