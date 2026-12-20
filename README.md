# Construct Lab

Desktop app: Wails v2 (Go) + SvelteKit (Svelte 5) + NEONDECK.

## Requirements

Users need [uv](https://docs.astral.sh/uv/getting-started/installation/) installed. The app
uses it to run its Python service and to make each project's `.venv`. uv installs Python
itself, so nothing else is needed.

```sh
curl -LsSf https://astral.sh/uv/install.sh | sh                        # Linux, macOS
powershell -ExecutionPolicy ByPass -c "irm https://astral.sh/uv/install.ps1 | iex"   # Windows
```

The app finds uv on PATH, or in the folders its installers use (`~/.local/bin`, `~/.cargo/bin`,
Homebrew, WinGet). If uv is missing, the home page says so and gives the install page.

Papers are built with [Tectonic](https://tectonic-typesetting.github.io) (MIT). The Paper view
fetches release 0.17.0 from GitHub on first use, checks it against its published SHA-256, and
keeps it in the app's data folder. Its first build fetches the LaTeX packages most papers use
into Tectonic's cache, so later builds work offline. A `tectonic` on PATH is used when there's
no release for the system.

Papers that use biblatex need [biber](https://github.com/plk/biber) (Artistic 2.0). Tectonic's
biblatex is 3.17, which only works with biber 2.17. When a paper loads biblatex, the Paper view
offers to fetch biber 2.17 from SourceForge, checks it against a pinned SHA-256, and puts it
first on Tectonic's PATH. There's no 2.17 build for Linux on ARM.

git is optional. Each new project is a git repo from the start, made by the app (go-git). The
Project page commits, pushes and pulls, and sets the upstream. An upstream set with the git CLI
shows there too.

- **With git installed,** push and pull run it, so your ssh config, keys and credential helpers
  work as in a terminal.
- **Without git,** an SSH upstream uses ssh-agent, or a key in `~/.ssh` with no passphrase. An
  https upstream uses an access token saved on the Project page, in `git-tokens.json` next to
  the settings (owner-only). An upstream in a folder needs git.
- **Pull only fast-forwards.** If both sides have new commits, merge them with git.
- **Commits leave data out.** Files in `data/` stay out of git, except DVC pointer files.

On Windows, ssh (for Slurm clusters) is the OpenSSH client that ships with Windows 10 and 11. A
key file must be readable by you only, or ssh refuses it:
`icacls <key> /inheritance:r /grant:r "%USERNAME%:F"`.

## Setup (development)
```bash
source .venv/bin/activate          # node/npm live in the venv (uv + nodeenv)
make dev                           # live reload
make build                         # binary in build/bin/
make test                          # go vet + go test
make bindings                      # after adding/changing exported Go methods
make dist VERSION=0.2.0            # release archives + SHA256SUMS in build/dist/
```

The Python service uses `cyberpunk-shared` from `../sharable_assets/python` (topic groups and
kernel runs, shared with the Zettelkasten). `go:embed` can't reach outside this folder, so every
make target that builds copies it into `sidecar/src/cyberpunk_shared/` first (`make shared`).
That copy is in `.gitignore`. Change the code in `sharable_assets`, never in the copy.
UI-only work without Go: `cd frontend && npm run dev`. Backend calls fall back to stubs
(`src/lib/backend.ts`), and the status bar shows `BROWSER` instead of `NATIVE`.

Browser work against the real Python service and a local model, instead of stubs:
start the sidecar (`RC_TOKEN=<32+ chars> PYTHONPATH=src .venv/bin/python -m rc_sidecar`
in `sidecar/`, which prints its port), then

```sh
RC_DEV_SIDECAR=http://127.0.0.1:<port> RC_DEV_TOKEN=<token> RC_DEV_LIBRARY=~/Research/library \
RC_DEV_MODEL=qwen3-30b-a3b-16k:latest npm run dev
```

The dev server proxies the service and Ollama, and holds the token. See `vite.config.ts`.

## Layout
| Path | What |
|---|---|
| `main.go` | window options: frameless, NEONDECK background, `appName` |
| `app.go` | exported methods = frontend API (`AppInfo`, `Ping`, settings) |
| `settings.go` | JSON settings in `~/.config/<app>/settings.json`, atomic writes |
| `env_linux.go` | disables WebKit's DMA-BUF renderer (blank window on NVIDIA) |
| `frontend/src/lib/backend.ts` | typed Go calls + browser stubs. Call Go only through this |
| `frontend/src/lib/wailsjs/` | generated bindings (`make bindings`), committed |
| `frontend/src/lib/config.ts` | app name, brand, sidebar nav |
| `frontend/src/routes/` | pages; hash router (`#/settings`) |
| `workspace.go`, `terminal.go` | the Code view's file access (inside the project only) and its terminals |
| `tracking/` | the MLflow-compatible tracking server (REST API 2.0, SQLite) and its conformance suite |
| `runs.go` | one tracking server per open project, and the Runs view's reads |
| `launcher.go` | launches: a script run as its own program, recorded (command, copy of `code/`, packages, output) so it can run again |
| `cluster.go`, `slurm.go` | launches on Slurm clusters over the system's `ssh`: send code and data, make the environment, submit, watch, copy runs and outputs back |
| `remote/` | `make trackingd` builds the tracking server for Linux clusters here. The app embeds it and runs it beside each job |
| `dev/slurm/` | a small Slurm cluster in Docker for testing launches. `RC_SLURM_TEST=1 go test -run Cluster` runs a job on it |
| `git.go`, `gitsync.go` | the project's git repo (go-git), commit, push and pull |
| `plan.go`, `osf.go` | the analysis plan (`analysis/plan.toml`), its locks (`prereg-vN` tags) and exports, and OSF draft registrations. `RC_OSF_API` points the app at a stand-in OSF |
| `datasets.go` | datasets for analysis: recipes in `analysis/datasets/<name>.toml` (a file in `data/` or the MLflow runs, variables, cleaning steps). The Python service reads the file and runs the steps; the file is never changed |
| `sidecar/` | the Python service: library, index, Q&A, reviews, Jupyter kernels, statistics (pingouin), data files and steps (pandas) |

## Release
0. Once per machine: `go run ./scripts/release-sign -keygen`. It writes the update signing key to
   `~/.config/cyberpunk-apps/release-signing.key` and prints the public key, which goes in
   `updatePublicKey` in `updater.go`. All the apps share one key. **Back the private key up.** Without
   it, installed apps can't verify new releases, and users have to download the next one by hand.
1. `make dist VERSION=x.y.z` sets the version in `app.go` and `wails.json`, builds Linux and Windows,
   signs each archive (`*.sig`), and writes them and `SHA256SUMS` to `build/dist/`.
2. Commit, tag `vx.y.z` and push. Then `gh release create vx.y.z -F notes.md build/dist/*`.
3. Publishing the release starts `.github/workflows/macos.yml`. It builds a universal macOS app
   on a GitHub Mac runner and attaches the zip and its checksum to the release. To build for
   a release that already exists: `gh workflow run macos.yml -f tag=vx.y.z`.

The Mac app is ad-hoc signed only (no Apple Developer ID, not notarised). Tell users how to
get past Gatekeeper: *System Settings → Privacy & Security → Open Anyway*, or
`xattr -dr com.apple.quarantine /Applications/<app>.app`. Needs macOS 12 or later.

## Auto-update
`updater.go` checks the latest GitHub release of `updateRepo` (set in `main.go`).

- **When:** once a day at startup, if Settings → Updates allows it, which is the default. "Check now" checks any time.
- **What it does:** shows a banner with Update, What's new and Later. Update downloads this system's archive and its `.sig`,
  checks the ed25519 signature against `updatePublicKey`, and swaps the new binary in. Restart runs it.
  An archive whose signature fails is never installed.
- **Linux and Windows** update in place. Windows renames the running `.exe` aside first, and the next start deletes it.
- **macOS** gets the banner and a download link. Its build happens in CI, which doesn't hold the signing key.
- **No write access** to the app's folder (say `/usr/bin` or Program Files): the banner offers the download instead.
- **Testing:** `UPDATE_API_BASE=http://127.0.0.1:8799 make dev` points it at a local stand-in for the GitHub API.
  Downloads from it still have to pass the signature check.

## Notes
- `main.go` sets a large max window size. Without it, Wails caps the window at the size of the
  monitor it opened on, and xfwm4 won't maximise on a monitor with a different shape.
- The top bar is the title bar (`--wails-draggable: drag`). Buttons and links inside opt out.
- NEONDECK, Markdown and the editor are copied in from `sharable_assets` (`install-links=true`). After
  changing one, build it there (`npm run build`), then run `cd frontend && npm run update:shared` here.

## License

Copyright © 2026 Andrew R. Kane.

This program is free software: you can redistribute it and/or modify it under the terms of the
GNU General Public License as published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version. See `LICENSE`.

It was MIT-licensed until 2026-12-19, before any release. It moved to the GPL so it can use GPL
libraries, such as pingouin for statistics.
