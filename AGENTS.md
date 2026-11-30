# mrdrive

mrdrive keeps local directories in two-way sync with Google Drive. The
server `mrdrived` embeds rclone v1.76 (`cmd/bisync`, `backend/drive`,
`backend/local`). The client `mrdrive` reads the status file and talks to
the control socket. Usage is in [README.md](README.md). Configuration and
files are in [docs/configuration.md](docs/configuration.md). The status
file and the socket protocol are in [docs/interface.md](docs/interface.md).

Every change follows [CONTRIBUTING.md](CONTRIBUTING.md). The sections of
`CONTRIBUTING.md` from `## License` to the end come from `claude-contrib
render`. Change the rule source, not the file.

## Build and test

| Command | Purpose |
| --- | --- |
| `go build ./...` | Build both binaries |
| `go test -race -count=1 ./...` | Run the tests, with real bisync between two local directories |
| `golangci-lint run` | Lint with `.golangci.yml` |
| `gofumpt -l .` | List files that need formatting |
| `nix build` | Build the package and run the tests in the sandbox |
| `nix flake check` | Evaluate the Home Manager module |
| `nix fmt` | Format the Nix files |

To measure the memory of the daemon without Drive, use a `:local:` remote
and an `XDG_RUNTIME_DIR` with a short path, then read `/proc/<pid>/status`.
The reference value is about 35 MB RSS and 13 MB anonymous memory with 2000
files.

## Layout

| Path | Content |
| --- | --- |
| `cmd/mrdrived` | The server. Flag parsing, command wiring, the rclone CLI passthrough. Registers the rclone backends. |
| `cmd/mrdrive` | The client: `status`, `trigger`, `tui`. Does not import rclone (`deps_test.go`). |
| `internal/config` | Parses `config.json` into checked types. Resolves XDG paths. |
| `internal/engine` | rclone initialization, `bisync.Bisync`, Drive `ChangeNotify`, resync detection, listing reads. |
| `internal/schedule` | Per-folder loop: debounce, max delay, retry, full-sync ticker, `Now`, sync causes. |
| `internal/watch` | Recursive inotify through `syscall`. Adds watches for new subdirectories. |
| `internal/control` | Unix socket, one line per request (`sync [names]`), reply `ok` or `error <msg>`. |
| `internal/status` | `status.json`, rewritten atomically after each state change. |
| `internal/daemon` | Composes everything for `mrdrived watch`. |
| `internal/tui` | The dashboard of `mrdrive tui`. Terminal mode through `syscall`, rendering as pure functions. |
| `internal/version` | The version line of both binaries. |
| `nix/` | The Home Manager module and its check. |
| `docs/` | Configuration, the OAuth client setup, and the interface for status bars. |
| `.github/` | The CI workflow, the issue forms and the dependabot configuration. |

## Architecture

These facts are not visible in the code at a glance. A change must keep
them.

- Bisync runs under `context.WithoutCancel`. A cancel in the middle of a run
  makes bisync rename the listings to `-err`, and the folder then needs a
  resync. Shutdown goes through the rclone SIGTERM handler instead.
- `lib/atexit` in rclone installs a SIGINT and SIGTERM handler on the first
  `atexit.Register`. On a signal it runs the registered functions, where the
  graceful stop of bisync waits up to 90 seconds, then calls `os.Exit(143)`.
  The same signal cancels the context of `main`, and `daemon.Run` returns
  once the running bisync ends, so `main` can exit with 0 first. Cleanup that
  must happen on exit runs on both paths: the `atexit.Register` function in
  `daemon.Run` (state `stopped`, socket removal) and the code after
  `server.Serve`.
- Only one bisync runs at a time across all folders (`syncMu` in `daemon`).
- `engine.Folder.Sync` reports `ErrNeedsResync` when the workdir has no
  `*.path1.lst`. Bisync in `--resilient` mode returns `ErrBisyncAborted`
  both for retryable errors and for errors that need a resync. Only the
  listing files tell the two cases apart.
- `engine.ErrNeedsAuth` marks a token that the OAuth server rejects. rclone
  formats the OAuth error as text, so `engine.needsAuth` matches the hints
  that rclone adds to it. bisync returns only `ErrBisyncAborted`, so a failed
  sync asks the remote for its quota to find the cause. The daemon does not
  retry `needs-auth`. The next trigger reads the new token from `rclone.conf`.
- One bisync workdir per folder: `state/bisync/<name>/`.
- `engine.remotePath` appends Drive options to the connection string:
  `skip_gdocs=true` when `skipGoogleDocs` is set, and
  `skip_dangling_shortcuts=true` unless the remote names that option. Other
  backends ignore both. `config.SplitRemote` keeps the leading colon of the
  on-the-fly form `:<backend>:<path>`.
- bisync runs with `CreateEmptySrcDirs` and without `RemoveEmptyDirs`. The two
  are incompatible: a folder that holds only skipped files looks empty, and
  `RemoveEmptyDirs` then tries to delete it on both sides.
- A resync of two empty directories leaves an empty listing. The next run
  then fails with "Empty prior Path1 listing". Tests seed one file before
  each resync.
- The Drive backend reports the changes that bisync makes as remote changes.
  A sync that only remote changes cause is skipped when each changed path
  still matches the path2 listing of the last sync (`Folder.RemoteUnchanged`).
  Files compare by size and modification time, directories by existence.
  A failed check, a failed last sync, or more than 50 paths run the sync. A
  skip moves neither the full sync nor the retry.
- `engine` does not import backends. `main` and the tests register them with
  blank imports. A new backend import goes in `cmd/mrdrived`.
- `engine.Init` runs once per process (`sync.Once`). An empty config path
  gives an in-memory rclone config, which the tests use.
- Unix socket paths are limited to 108 bytes. A long `TMPDIR` breaks socket
  tests, so they use `os.MkdirTemp("", ...)` with a short pattern.
- `status.SchemaVersion` increases when a field of `status.json` changes its
  meaning or goes away. A new field does not change it.
