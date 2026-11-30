<div align="center">

# mrdrive

Two-way Google Drive sync for Linux, built on rclone bisync.

[![CI](https://github.com/mrrubinos/mrdrive/actions/workflows/ci.yml/badge.svg)](https://github.com/mrrubinos/mrdrive/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/mrrubinos/mrdrive)](https://goreportcard.com/report/github.com/mrrubinos/mrdrive)
[![Release](https://img.shields.io/github/v/tag/mrrubinos/mrdrive?label=release)](https://github.com/mrrubinos/mrdrive/tags)
[![License](https://img.shields.io/github/license/mrrubinos/mrdrive)](LICENSE)

<img src="docs/images/tui.png" alt="The mrdrive dashboard with three folders" width="760">

</div>

mrdrive keeps local directories in two-way sync with Google Drive. A small
daemon watches both sides and runs rclone bisync when something changes. A
client shows the state in the terminal and gives status bars a JSON stream.

- Edits, new files and deletes on either side reach the other side. bisync
  compares each run with the listings of the last run.
- inotify reports local changes, and the Drive changes API reports remote
  changes. A burst of changes causes one sync.
- `mrdrived` embeds rclone, so no separate rclone install is necessary. The
  client `mrdrive` does not contain rclone.
- `mrdrive tui` shows each folder live. Status bars read
  `mrdrive status -json -follow`.
- The flake builds both binaries and exports a Home Manager module.

## Safety

- A resync copies the files that are missing on each side and deletes
  nothing.
- bisync stops a run that deletes more than half of the files on one side.
- When both sides change a file, the newer copy keeps the name. The other
  copy gets a conflict suffix, and the dashboard lists it.
- A shutdown never cancels a bisync in the middle of a run. The daemon lets
  the current transfer finish and saves the listings.
- By default, Google Docs, Sheets and Slides are not touched.
- mrdrive talks to Google with your own OAuth client. No other server sees
  your files.

## Install

mrdrive requires Linux. With Nix:

```sh
nix profile install github:mrrubinos/mrdrive
```

With Go 1.26 or later:

```sh
go install github.com/mrrubinos/mrdrive/cmd/...@latest
```

To run `mrdrived watch` as a service, use the Home Manager module or the
systemd unit in [docs/configuration.md](docs/configuration.md).

## Quick start

1. Create your own Google OAuth client and the rclone remote `gdrive`. The
   steps are in [docs/oauth-client.md](docs/oauth-client.md).
2. Write `~/.config/mrdrive/config.json`:

   ```json
   {
     "folders": [
       { "name": "documents", "local": "/home/me/Documents", "remote": "gdrive:Documents" }
     ]
   }
   ```

3. Make the first sync a resync. Look at the dry run before the real one:

   ```sh
   mrdrived sync -resync -dry-run documents
   mrdrived sync -resync documents
   ```

4. Start the daemon:

   ```sh
   mrdrived watch
   ```

5. In a second terminal, open the dashboard:

   ```sh
   mrdrive tui
   ```

## Usage

| Server command | Action |
| --- | --- |
| `mrdrived watch` | Run the daemon for every folder |
| `mrdrived sync [-resync] [-dry-run] [FOLDER...]` | Run one bisync now, without the daemon, and print what it changed |
| `mrdrived rclone ARGS...` | Run the embedded rclone (`config`, `authorize`, `lsf`) |
| `mrdrived version` | Print the version, and the Go and rclone versions |

Every server command accepts `-config FILE` before the command name.

| Client command | Action |
| --- | --- |
| `mrdrive status [-json] [-follow]` | Print the state of every folder |
| `mrdrive trigger [FOLDER...]` | Ask the daemon to sync now |
| `mrdrive tui` | Show a live dashboard of every folder |
| `mrdrive version` | Print the version |

Without folder names, a command applies to every folder.

In `mrdrive tui`, the arrow keys select a folder, `s` syncs it, `a` syncs
every folder, and `q` quits. The panel below the table shows the selected
folder: the progress of a running sync, the last change, the disk and Drive
space, the conflict copies and the last error. Set `NO_COLOR` to turn off
colors.

In watch mode, mrdrived syncs a folder when:

- a file changes below the local directory,
- the Drive changes API reports a change that the last sync did not make,
- the full sync interval ends,
- `mrdrive trigger` asks for a sync.

Only one bisync runs at a time.

## Documentation

- [docs/configuration.md](docs/configuration.md): the configuration file,
  shared drives, the first sync, Home Manager, systemd and the files of
  mrdrive.
- [docs/oauth-client.md](docs/oauth-client.md): the Google OAuth client and
  the rclone remote.
- [docs/interface.md](docs/interface.md): the status file, the JSON stream
  and the control socket, for status bars and panels.

## Limits

- Each sync lists both sides in full. A large tree makes each sync slower.
- Each directory takes one inotify watch. If the limit of
  `fs.inotify.max_user_watches` is too low, local changes reach Drive only
  at the full sync.
- bisync compares files by size and modification time. An edit that keeps
  both is not visible to it.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md). The tests run real bisync between
two local directories. They do not need network access or a Drive account.

## License

Apache License 2.0. See [LICENSE](LICENSE). mrdrived embeds rclone, which
is under the MIT License.
