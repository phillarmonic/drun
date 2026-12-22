# Changelog

All notable changes to this project will be documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

### Changed

### Deprecated

### Removed

### Fixed

### Security

## [2.33.3] - 2026-12-22

### Added

### Changed

### Deprecated

### Removed

### Fixed

- On Linux, `xdrun` now checks that the Secret Service works before storing
  secrets there. Without a Secret Service, such as in containers, CI or an SSH
  session, it uses `~/.drun/secrets.enc` instead of failing every operation.
  When the service is available, secrets from the fallback file move into it.
  A locked keyring that does not answer within five seconds is skipped.

### Security

## [2.33.2] - 2026-12-22

### Added

### Changed

### Deprecated

### Removed

### Fixed

- An unreadable `~/.drun/secrets.enc` is reported and left alone. `xdrun` treated
  it as empty, and storing the next secret overwrote it. Renaming the computer was
  enough to cause this.
- Parallel `xdrun` processes no longer lose secrets in the fallback file. They now
  take turns through `~/.drun/secrets.lock`.
- Keychain requests on macOS name the item class. Without it, macOS rejected every
  request, so secrets always went to the fallback file. `xdrun` still uses the file
  until its binaries are signed by a developer team, because macOS would lock an
  unsigned `xdrun` out of its own secrets after every upgrade. The first signed
  version moves existing secrets to the Keychain.

### Security

- The fallback secrets file is encrypted with a random key, stored in
  `~/.drun/secrets.key`. The old key came from the home directory and the computer
  name, which are easy to guess. Existing files are converted when they are first
  read. Upgrade every `xdrun` that shares the file, because older versions cannot
  read the new format and can overwrite it. Secrets from an old file that may have
  leaked should be replaced.

## [2.33.1] - 2026-12-22

### Added

### Changed

### Deprecated

### Removed

### Fixed

- `xdrun` no longer keeps `~/.drun/cache.solo` open while a task runs. Every run
  opened the cache up front and held it until the end, so a nested or parallel
  `xdrun` failed on Windows because the file was in use. The cache now opens
  only for the moment it is read or written, and a run that never needs it does
  not touch the file.
- Remote includes use the cache. They were fetched again on every run even
  though verbose output reported caching as enabled.
- Parallel `xdrun` processes no longer overwrite each other's cache entries.
  SoloDB 1.1.0 locks the cache between processes through a small
  `cache.solo.lock` file next to it, and waits up to five seconds for its turn.
- A failed cache write no longer fails provisioning or `--from-template` after
  the content was fetched.
- The docs no longer promise that expired includes are served when the network
  is down, which never worked.

### Security

- Raised the Go floor to 1.27.5, which fixes four standard library
  vulnerabilities that `xdrun` could reach: GO-2026-7038, GO-2026-7049,
  GO-2026-7051 and GO-2026-7052.

## [2.33.0] - 2026-12-04

### Added

- Release assets include a `SHA256SUMS` file covering every platform binary,
  so `phillarmonic/setup-drun` can verify a download before it reaches PATH.

### Changed

### Deprecated

### Removed

### Fixed

### Security

## [2.32.0] - 2026-12-02

### Added

- `{arch}` built-in returns the CPU architecture the `xdrun` binary was built for (`runtime.GOARCH`, e.g. `amd64`, `arm64`, `386`), so a spec can pick a host-appropriate artifact beside `{os}`.
- The language server is covered by lspdev scenario suites in `testdata/lspdev/suites/` and an LSP conformance check, run with the `lsp` task, the local `ci` pipeline, or `go test ./internal/lsp` when `lspdev` is installed. An `lspdev.toml` profile serves one-off `hover`, `diagnostics`, and `inspect` commands against `xdrun cmd:lsp`.
- Release notes are now cut from the promoted `CHANGELOG.md` section: `xdrun release-notes version=vX.Y.Z` writes `build/release-notes.md`, and the tag workflow publishes that as the GitHub release body with a full-diff link to the previous release instead of GitHub's generated pull request list.

### Changed

- The `test` and release workflows install lspdev through `phillarmonic/setup-lspdev@v1`, pinned by a workflow-level `LSPDEV_VERSION` (`v0.1.0`), so the LSP suites and conformance check run on every push and in the release gate instead of skipping when the tool is absent. Both were published as public repositories, which retired the "publish lspdev before tagging" release prerequisite.

### Fixed

- Conditions now reject comparison operators the evaluator does not implement, such as `contains`, `starts with`, `ends with`, `matches` (outside `file … matches file …`), `==`, `!=`, `<`, `>`, `<=`, and `>=`. These conditions used to fall through to non-empty-string truthiness and silently take the true branch; they now fail with an error that names the operator, so the task exits non-zero.
- The content literal of `write` and `append` now accepts literal newlines, so a multi-line string writes its line breaks to the file instead of failing to parse. The lexer was treating a newline inside a string as a line start and then reporting an indentation error on the text after the closing quote.
- The language server now returns an explicit `null` result for successful requests that have no result, and only offers snippet completion items to clients that declare `snippetSupport`. Both were LSP conformance violations found by `lspdev check`.

### Security

- Raised the Go floor to 1.27.4 for GO-2026-6859, a `net/http` header race in `MaxBytesReader` that `govulncheck` traces through the remote fetcher and the update downloader. The vulnerability gate failed on 1.27.3, and CI reads the compiler version from `go.mod`, so the bump also changes the compiler behind published binaries.

## [2.31.0] - 2026-11-10

### Added

- `xdrun` ci-mode runs now end with a compact per-step summary — one `STEP=<slug> STATUS=passed|failed DURATION_MS=<n>` line per step plus a final `CI_STATUS=` line — so a passing gate carries its own evidence instead of leaving the exit code as the only signal. `--ci-summary=json` emits the same information as a single JSON line and `--ci-summary=off` restores banner-only output. Steps declared in a called task that inherits ci mode are included, in order, and a ci task with no `step` statements is unchanged.

### Changed

- CI pins `golangci-lint` (now v2.15.0) and `govulncheck` through one workflow-level `env` block, caches the Go-installed binaries so a pin only costs a compile when it moves, and reads the same `golangci-lint` pin from `scripts/test-ci.sh`. Workflows move to `actions/checkout@v7`, the release build's module cache keys on `go.sum` instead of `go.mod`, and the docs deploy uses `astral-sh/setup-uv@v10.2.0`. The spec's Go floor now matches the `go.mod` toolchain at 1.27.3, and `predeclared` flagged a shadowed `new` in the file-operation replace loop, which is renamed.

### Deprecated

### Removed

### Fixed

### Security

- Moved the toolchain floor to Go 1.27.3, which clears the standard-library advisories that `govulncheck` traces through drun's HTTP client, TLS handshakes, and header parsing: the eight fixed at 1.27.2 (GO-2026-6603, GO-2026-6605, GO-2026-6607, GO-2026-6608, GO-2026-6610, GO-2026-6611, and two others in the same patch) plus GO-2026-6809, the compromised-intermediate-certificate check in `crypto/x509`. CI and the release build both read the Go version from `go.mod`, so this also changes the compiler that produces published binaries.
- Updated the two compression dependencies `govulncheck` still flagged: `github.com/andybalholm/brotli` to v1.2.7 (GO-2026-6888) and `github.com/klauspost/compress` to v1.20.2 (GO-2026-6865). Both are reached through the remote fetcher's decompression path.

## [2.30.1] - 2026-09-23

### Added

### Changed

### Deprecated

### Removed

### Fixed

- Fixed `call task ... with` arguments being stored raw and interpolated only in the callee. The callee does not inherit the caller's parameters, so forwarding a parameter by the same name (`with app-version="{$app-version}"`) resolved to the placeholder itself, and a shell command then expanded the `$app` portion. Those arguments are now interpolated in the calling task before the call, including hyphenated names, and the callee's constraint checks see the resolved value.

### Security

## [2.30.0] - 2026-09-09

### Added

Interactive mode
- `xdrun debug` now captures the standard Go 1.27 `goroutineleak` profile (text and binary) on the critical-memory path, and drun's goroutines carry pprof labels (`drun.component`, `drun.worker`, `drun.variable`, `drun.orchestration`, `drun.service`) so panic and SIGQUIT tracebacks identify which pool, worker, or orchestration loop a goroutine belongs to.

### Changed

- Modernized the codebase onto Go 1.27 and drove `golangci-lint` from 801 findings on the go 1.27.1 tree (844 at planning time) to zero across 209 files. Every fix is mechanical or semantics-preserving: formatting (`gofumpt`/`goimports`), `perfsprint`, `modernize`, `usestdlibvars`, `errorlint` (`%v` → `%w` wrapping, and `==`/type-assertion error matching → `errors.Is`/`errors.As`), `govet` `shadow` renames, `fieldalignment` struct reordering, `wastedassign`, `nilness`, and `gocritic`. The 34 findings that remain are deliberate and each is suppressed in place with a written reason.
- JSON handling uses `encoding/json/v2` where it earns its place: the LSP JSON-RPC envelope (v2 matches member names case-sensitively and rejects duplicate members, as JSON-RPC 2.0 requires), GitHub/GitLab CLI response decoding, and the self-updater's API responses. JSON emitted into user files and small human-facing debug serializations stay on v1 so their bytes are unchanged.
- Module dependencies refreshed to their current same-major releases: cobra 1.10.2, `x/crypto` 0.57.0 together with `x/term` 0.46.0, `go-keyring` 0.2.8, `figlet` 1.3.1, and the archive-compression stack (`klauspost/compress`, `minlz`, `sevenzip`, `brotli`, `rardecode`, `lz4`, `xz`).

### Fixed

- Engine cleanup now runs when a task fails. `os.Exit` moved out of task execution into the command handler, so `defer eng.Cleanup()` releases remote-include temporary files and closes the include cache manager on the task-execution-failure and parameter-validation-failure paths, where it was previously skipped. The stderr text and exit code are unchanged.
- `xdrun` workspace config loading only falls back to defaults when the config file is genuinely absent (`fs.ErrNotExist`); permission and I/O failures on that file now surface as errors instead of being silently masked as a missing file.

### Security

- A provisioning manifest fetched from a remote source is now confined to its temporary clone directory: absolute, drive-qualified, and `..`-escaping manifest paths are rejected, so a remote source cannot address files outside its own clone. The remaining `gosec` findings are deliberate authorizations — spec-, CLI-, and hook-declared paths and commands — and each is annotated in place with the provenance of the path or command name.

## [2.29.0] - 2026-09-03

### Added

- Added the `now` built-in function: `{now}` (and `capture <name> from now`) returns the current Unix time in seconds, letting tasks record timestamps for timing purposes.

### Changed

- `for each` over a string value that contains commas now iterates per comma-separated item (each item trimmed); values without commas keep splitting on whitespace. Array literals and typed `as list` parameters iterate their elements directly.
- Pattern-match loops now require an `of $subject` clause naming the variable or parameter to match against: `for each match m in pattern "<regex>" of $subject`.
- `if`/`when` availability and running checks accept any bare tool name (for example hyphenated `my-fake-tool`), not just keyword tools and quoted strings.

### Deprecated

### Removed

### Fixed

- Fixed `call task ... with key="value"` swallowing the next statement when that statement starts with a keyword (e.g. `set $x to ...` on the line after a task call). The lexer does not emit newline tokens between statements inside a block, so the `with` parameter loop kept consuming parameter names from the following line and failed with `expected '=' after parameter name`. Parameter names must now stay on the same source line as the `with` keyword.
- Fixed range, file-line, and pattern-match loops executing against hardcoded sample items. `for $i in range a to b [step s]` iterates the real bounds (including negative steps) and rejects zero/invalid steps; `for each line text in file "f"` reads the file line by line with a clear error for missing files; `for each match m in pattern "<regex>" of $subject` returns the real regex matches of the subject and reports invalid patterns or missing subjects clearly. Dry runs report what would be processed.
- Fixed errors raised inside `catch` bodies being swallowed: they now propagate and fail the task. `rethrow` inside a catch now re-raises the original caught error with its message instead of a generic "rethrown error". A bare `ignore` is valid only inside a catch body (marks the caught error handled) and errors clearly elsewhere.
- Fixed `capture <name> from <expression>` storing the raw expression text: it now interpolates/evaluates the expression like `let`/`set`, and bare `from now` stores the `now` builtin's epoch-seconds timestamp.
- Fixed `accepts $x as list of <elem>` failing validation with "unknown data type: list of ..." at runtime. List parameters now require a list value and validate every element against the declared element type (`list of strings`, `list of numbers`, `list of booleans`); unknown element types are reported clearly.
- Fixed unquoted non-keyword tool names in availability conditions silently evaluating false: `if my-fake-tool is available` now checks the tool (any bare identifier followed by `is`/`are` + `available`/`running`/`not available`/`not running` or a comma-separated tool list), while generic comparisons such as `if tags is not empty:` remain ordinary conditionals.
- Fixed data races when `for each ... in parallel`/range bodies run concurrently: builtin-error collection is now per interpolation call and engine output writes are synchronized, so the race detector (`go test -race`) no longer trips on parallel loops. Loop tests that embed temp-file paths now use forward slashes so they are not corrupted by drun string-literal escape handling on Windows CI.

### Security

## [2.28.0] - 2026-08-11

### Added

- Added the `open url "<target>"` statement for opening URLs and local file paths in the OS default handler (`open` on macOS, `xdg-open` on Linux, `cmd /c start` on Windows). On headless machines, SSH sessions, and CI environments the statement prints a non-fatal warning with the URL and continues. Local paths without a scheme are resolved to absolute paths. Variables in the target are interpolated. Dry runs report the target without opening it.
- Added folder trust for `open url`: because the statement can launch programs, the folder must be trusted before it runs. On first use drun prompts interactively; `xdrun cmd:trust` and `xdrun cmd:untrust` manage trust from the CLI. The trusted-folder list is stored in `~/.drun/trusted.yml` and parent directories cover their children.
- Added LSP support for `open url`: keyword completion and hover documentation with examples.
- Added the `docker network "<name>" [not] exists` condition for `if`/`when` statements, e.g. `if docker network "proxy" exists:`. The condition queries the Docker daemon (via `docker network ls`), supports interpolation in the network name, and evaluates as if the network were missing in `--dry-run` mode (no daemon query). The `docker <resource> "<name>" [not] exists` shape leaves room for future resource variants (containers, images, volumes).
- Added LSP hover documentation with examples for the `if docker network` and `when docker network` conditions.

### Fixed

- Fixed Ctrl+C not stopping long-running tasks on Windows. `(*os.Process).Signal` cannot deliver `os.Interrupt`/`SIGTERM` to a child process on Windows, so the forwarded interrupt was silently discarded and child process trees (e.g. a docs server) kept running. On Windows drun now terminates the whole child process tree via `taskkill /F /T` when the interrupt is received; Unix signal forwarding is unchanged.

## [2.27.0] - 2026-08-10

### Added

- Added the `promote changelog` statement for [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) release management: `promote changelog "CHANGELOG.md" to version "X.Y.Z" [on "YYYY-MM-DD"]` moves the `## [Unreleased]` entries into a dated release section, leaves an emptied `Unreleased` skeleton behind, and rewrites `[Unreleased]: .../compare/<prev>...HEAD` comparison links when present. Re-running it for a version whose release section already exists merges new `Unreleased` entries into that section (a no-op when there is nothing new), so release preparation tasks stay idempotent. Honors dry runs and writes atomically with preserved permissions.
- Added LSP support for `promote changelog`: keyword completion and hover documentation with examples.
- Added TextMate grammar coverage for `promote changelog` in the vendored language artifacts.

### Changed

### Deprecated

### Removed

### Fixed

### Security
