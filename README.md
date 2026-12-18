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
   - **Sign in with GitHub:** the code is copied and GitHub opens; paste it and choose Authorize. The OAuth client ID is built in (`worker/auth.go`).
   - **Token:** a classic token with the `repo` and `notifications` scopes.
2. In Settings, add the folders that hold your clones.
3. Click a task and choose the browser profile signed in to your account.

`Ctrl+Alt+N` or the tray icon shows and hides the widget.

## Open in herdr

With [herdr](https://herdr.dev) installed, the menu on a cloned task has **Open in herdr**. It opens a workspace for the task (a separate git worktree for a pull request), starts the agent chosen in Settings and types the task link without sending it. No agent is started for a pull request unless its branch is known to be in the same repository.

With the herdr desktop app, the link is copied to the clipboard for you to paste, and pull request worktrees are made in `%LOCALAPPDATA%\NotiBai-worktrees`. Without the app, the terminal `herdr` is used.

## Open in VS Code or Orca

- **VS Code:** opens the clone, or a worktree for a pull request, and copies the task link. No agent is started.
- **Orca:** register its command first (Orca, Settings, General, Orca CLI). Each issue or pull request gets its own Orca worktree, reopened on the next click, with the agent chosen in Settings and no prompt sent.

## Clone status

A task from a cloned repository shows its clone in the `...` menu, for example `feat/login · 2 ahead · 5 behind · 3 uncommitted`. Ahead and behind are as of your last fetch; NotiBai does not fetch to show them.

## Layouts

- **Island:** a small pill with one focus task at a time.
- **Full:** every list. Retract it into the island with the arrow in its header.

**Updates:** Settings, General has a Check for updates button. It makes one unauthenticated request to the latest-release endpoint of this repository, compares versions, and offers a button to the releases page. There is no automatic check. The version comes from the app itself (`tauri.conf.json`), and the repository is the `repoSlug` constant in `worker/updates.go`.

On first use the app lists prerequisites and asks you to accept the privacy policy and terms. Their text is in `ui/index.html`; bump `termsVersion` in `worker/welcome.go` when it changes.

## Tabs

- **Focus:** review requests, your branch, mentions, assignments, pins and pull requests that touch files you changed locally, from cloned repositories only.
- **Local:** everything from cloned repositories.
- **Not cloned:** everything else.

## Working the list

- Each pull request or issue shows its number and who opened it, such as "PR #42 · by mia-santos", under the title. Your own show "by you". Pages that are not a pull request or an issue, such as a CI failure on a branch, show neither.
- Each task has a round badge: mango needs you, sea is on your machine, coral has failing checks, grey is the rest. From four tasks on, the list is grouped under small headings.
- Hover a task, or tab to it, for **Pin**, **Snooze 4 hours** and **Done**. **Done** and **Snooze** show an Undo for six seconds.
- **New pull requests:** other people's open, non-draft, non-bot pull requests from the last 7 days in your cloned repositories show quietly in the Local tab (never Focus, never an alert), so a pull request nobody has asked you to review is not invisible. One batched GraphQL request reads the newest 10 per repository, up to 40 repositories. Settings, General can turn it off.
- **Moving and resizing:** double-click the header to retract the widget into the one-task island, and double-click the island to open it again. The island moves when dragged from anywhere on it.
- **New-task alerts:** when a review request arrives, when somebody else comments on a pull request or issue you opened or joined, or when a mention or assignment arrives in a cloned project, NotiBai plays a ding (five to choose from in Settings, or your Windows notification sound), shows a toast, and, if the widget is hidden, shows it as an island for a few seconds with the task highlighted. Each of the three is a switch in Settings, General. The pop-up does not take keyboard focus and stays while the pointer is on it. Comments from bots, such as preview deploys, are ignored. A comment shows as a "New comment" task until you read it on GitHub. The first sync after NotiBai starts is silent, and muted, snoozed and done tasks never alert.
- The `...` menu has longer snoozes, **Copy link**, **Mute repository** and **Open in herdr**. Muted repositories are listed, and can be unmuted, in Settings under Projects. Their tasks and toasts are hidden.
- Keys: arrows move between tasks, `P` pins, `S` snoozes 4 hours, `D` marks done, `Esc` closes a menu.
- A green "3 files" chip means the pull request changes files you have also changed in that clone and not pushed yet. Only file names are read, never contents.
- Under Settings, Projects, tick **TODOs** on a folder to list `TODO` and `FIXME` notes from the lines you added on the checked-out feature branch, compared with the default branch and including uncommitted edits. They show as a chip on the "Your branch" row and in its menu, and never change ranking. It is off by default, because it reads source text in that folder. Nothing leaves your computer.
- **Restore** in the footer appears when tasks are hidden, and brings back everything marked done or snoozed.
- Settings, General, has **Start NotiBai with Windows**. It works in the installed app, not in `npm run dev`.

## Layout

- `worker/` Go: GitHub sync, repo scan, ranking, settings, browser launch
- `src-tauri/` Rust: window, tray, shortcut, toasts and the pop-up for new tasks
- `ui/` widget HTML, CSS and JS

Settings are saved in `%APPDATA%\NotiBai\config.json`. The token is saved in Windows Credential Manager.

## Limits

- Updates arrive about once a minute.
- One sync reads up to 200 results of each search and 300 notifications, newest first. The widget says so when there is more.
- Changed-file overlap looks at the first 100 files of a pull request, and at uncommitted changes plus commits ahead of the upstream branch.
- TODO notes are found by plain text match on added lines, so a `TODO` inside a string also counts. Only the "Your branch" row shows them, so a checked-out branch with no open pull request shows nothing. Up to 50 notes per clone.
- Not built yet: parsing code with Tree-sitter. See `ROADMAP.md` for why it is not planned.

## License

[Apache-2.0](LICENSE). Copyright 2026 rocketpuncher1000.
