# NotiBai roadmap

What is built is described in `README.md`. This file keeps plans that are not built yet, and the reasoning behind them.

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
