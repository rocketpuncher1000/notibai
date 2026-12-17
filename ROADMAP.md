# NotiBai roadmap

What is built is described in `README.md`. This file keeps plans that are not built yet, and the reasoning behind them.

## Suggested roadmap

From a comparison with similar tools (2026-12-17). NotiBai's difference is ranking by what is cloned and checked out, so work that protects that comes first. A new feature should help choose or start the next task.

1. **One-click sign-in.** *In progress:* the flow copies the code and opens GitHub. The client ID is built in (`worker/auth.go`). It still needs a real sign-in test, including notifications and token renewal.
2. **Do not miss tasks.** *Built:* searches and notifications are read page by page, up to 200 per search and 300 notifications, with a message when there is more. Needs a test on an account with more than 50.
3. **Safe to install and reuse.** *License added:* Apache-2.0. *Still to do:* code signing (put off for now; SignPath Foundation offers free signing to qualifying open-source projects) and a list of third-party licenses to ship with the installer.
4. *Built:* **Clone status line** in a task's `...` menu, for example `feat/login · 2 ahead · 5 behind · 3 uncommitted`, so it is clear whether work can start right away. Later, if testers ask: the last three commits and an "Open history" action in an existing tool. No built-in commit graph.
5. **More "Open in" targets:** *Built from their docs, not yet tried with the real apps:* VS Code and Orca (`worker/openin.go`).
6. **Test with about five developers.** Did Focus show the right thing, and what did they still check on GitHub?
7. **Later:** Linux, then GitLab, if testers ask.

Not planned: multi-column dashboards and built-in code review.

## Local code context (Tree-sitter idea)

The original plan, from an earlier design chat:

- Walk the workspace, map each clone to its `owner/repo`, and query GitHub only for those repositories. **Built.**
- Use Tree-sitter (Go bindings) to pull `TODO` and `FIXME` comments from modified files and show them beside GitHub tasks.
- Use Tree-sitter to check whether a symbol named in a pull request comment exists in the local branch, and raise its priority.
- Use `fsnotify` to re-parse a file when it is saved, so the local list updates live.
- Fall back to `web-tree-sitter` (WebAssembly) in the webview if CGO is a problem.

### Assessment

Tree-sitter is the wrong tool for the first version of this. Reasons, in order of weight:

1. **It breaks the build.** The worker is built with `CGO_ENABLED=0` (`scripts/build.mjs`) and cross-compiled for x64, x86 and ARM64 on one stock runner. The Go Tree-sitter bindings need CGO, so every architecture would need its own C toolchain (MinGW x64, MinGW i686, and an ARM64 compiler such as zig or llvm-mingw), plus every grammar compiled in. That is the most fragile part of the release workflow, added for a side feature. Compiled C in an unsigned installer also raises antivirus false positives.
2. **The TODO case does not need a parser.** A `TODO` is found by `git grep -n -E "TODO|FIXME"`, or better, by looking only at added lines in `git diff -U0 <base>...HEAD`. That finds the TODOs you wrote on this branch, which is what "focus" means, in milliseconds, in any language, and honours `.gitignore`. A parser only helps to skip a `TODO` inside a string literal, which is a rare false positive.
3. **Symbol matching is low value and noisy.** It needs pull request comment bodies, which the worker does not fetch today (titles only), then a symbol list per language. Changed-file overlap (built) already captures most of the signal: a pull request that touches files you are editing.
4. **File watching is not needed.** The UI refreshes about once a minute and the worker already reads git state at each sync. Recursive watchers over many clones (with `node_modules`, `target`, `.git`) cost more than they return. Re-check at sync time, or when the widget is shown.
5. **The WebAssembly fallback does not fit.** The webview cannot read files, so contents would have to be sent over IPC. The CSP (`script-src 'self'`) also blocks WebAssembly unless `'wasm-unsafe-eval'` is added.

### Privacy gate

Listing TODOs means reading source text. The privacy policy in `ui/index.html` says NotiBai does not read source code. Changed-file overlap only reads file names, and the policy already says so. Anything in this section needs the policy reworded and `termsVersion` in `worker/welcome.go` bumped, and should be opt-in per folder.

### Suggested order

1. **Built:** TODOs on this branch, no parser (see "Decisions" below for the choices made). Per-folder opt-in. It runs `git diff -U0` from the fork point with the default branch, keeps added lines matching `TODO|FIXME`, and shows a count chip on the "Your branch" row with the list in its menu. Pure Go, no new build requirements. Code: `worker/todos.go`.
2. **Measure before going further.** If false positives (strings, docs) are a real complaint, filter by comment syntax per file extension with a small table of line and block comment markers.
3. **Only then consider a real parser,** and only a pure-Go one (no CGO), for example by running Tree-sitter grammars compiled to WebAssembly inside the Go worker with a Go WebAssembly runtime. Prototype it on one architecture and check binary size and cold-start time first. Do not take on the CGO toolchain.

### Decisions (2026-12-17)

- **Opt-in is per folder.** Each folder in Settings gets its own scan toggle, off by default.
- **Markers are `TODO` and `FIXME` only.** `HACK` and `XXX` are left out because vendored and generated code makes them noisy.
- **Informational only.** TODOs show as a count chip and a list in the task menu. They never change ranking, so they cannot bury a review request.

Still required before shipping: reword the privacy policy in `ui/index.html` (source text is read, only in folders the person turned on) and bump `termsVersion` in `worker/welcome.go`.

## Other ideas

- Fetch pull request comment bodies, only if a feature needs them. It costs more GraphQL points per sync.
- Auto-size the full widget to its content instead of a fixed 340 by 500.
- Update the landing page demo markup (`site/index.html`) to match the new row design.
