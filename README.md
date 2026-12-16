# NotiBai

A Windows tray widget that ranks your GitHub work using what is cloned and checked out on your machine.

## Run

Needs Go, Rust (MSVC), Node and git on PATH.

    npm install
    npm test        # worker tests
    npm run dev     # run the app
    npm run build   # installer in src-tauri/target/release/bundle/nsis

## Other architectures

    node scripts/build.mjs x86      # needs: rustup target add i686-pc-windows-msvc
    node scripts/build.mjs arm64    # also needs the Visual Studio ARM64 build tools

Pushing a `v*` tag builds x64, x86 and ARM64 installers and attaches them to a GitHub release. The landing page in `site/` deploys to GitHub Pages.

## First use

1. Sign in, one of three ways:
   - **GitHub CLI:** if `gh auth login` is done, choose "Use my GitHub CLI sign-in".
   - **Sign in with GitHub:** register an OAuth app once (GitHub Settings, Developer settings, OAuth Apps), turn on Device Flow, and paste its client ID. To bake the ID into a build, add `-ldflags "-X main.defaultClientID=..."` to the `worker` script.
   - **Token:** a classic token with the `repo` and `notifications` scopes.
2. In Settings, add the folders that hold your clones.
3. Click a task and choose the browser profile signed in to your account.

`Ctrl+Alt+N` or the tray icon shows and hides the widget.

## Open in herdr

With [herdr](https://herdr.dev) installed, the menu on a cloned task has **Open in herdr**. It opens a workspace for the task (a separate git worktree for a pull request), starts the agent chosen in Settings and types the task link without sending it. No agent is started for a pull request unless its branch is known to be in the same repository.

With the herdr desktop app, the link is copied to the clipboard for you to paste, and pull request worktrees are made in `%LOCALAPPDATA%\NotiBai-worktrees`. Without the app, the terminal `herdr` is used.

## Layouts

- **Island:** a small pill with one focus task at a time.
- **Full:** every list. Retract it into the island with the arrow in its header.

On first use the app lists prerequisites and asks you to accept the privacy policy and terms. Their text is in `ui/index.html`; bump `termsVersion` in `worker/welcome.go` when it changes.

## Tabs

- **Focus:** review requests, your branch, mentions, assignments and pins, from cloned repositories only.
- **Local:** everything from cloned repositories.
- **Not cloned:** everything else.

## Layout

- `worker/` Go: GitHub sync, repo scan, ranking, settings, browser launch
- `src-tauri/` Rust: window, tray, shortcut, toasts
- `ui/` widget HTML, CSS and JS

Settings are saved in `%APPDATA%\NotiBai\config.json`. The token is saved in Windows Credential Manager.

## Limits

- Updates arrive about once a minute.
- Only the first 50 results of each search and 50 notifications are read.
- Not built yet: changed-file overlap, TODO listing (Tree-sitter), mute, light theme, start with Windows.
