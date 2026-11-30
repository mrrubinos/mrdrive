# Configuration

## Configuration file

The configuration file is `~/.config/mrdrive/config.json`:

```json
{
  "pollInterval": "1m",
  "debounce": "5s",
  "fullSyncInterval": "30m",
  "retryDelay": "1m",
  "folders": [
    {
      "name": "documents",
      "local": "/home/me/Documents",
      "remote": "gdrive:Documents",
      "exclude": ["*.tmp", ".git/**"]
    }
  ]
}
```

| Key | Default | Meaning |
| --- | --- | --- |
| `rcloneConfig` | `~/.config/mrdrive/rclone.conf` | rclone config file, an absolute path |
| `pollInterval` | `1m` | Interval between two Drive change polls |
| `debounce` | `5s` | Quiet period after a change before a sync starts |
| `fullSyncInterval` | `30m` | Interval between two full syncs without changes |
| `retryDelay` | `1m` | Delay before mrdrive retries a failed sync |
| `folders[].name` | | Name in commands and in the status file |
| `folders[].local` | | Local directory, an absolute path |
| `folders[].remote` | | `<remote>:<path>`, or `:<backend>:<path>` |
| `folders[].exclude` | `[]` | rclone filter patterns to exclude |
| `folders[].skipGoogleDocs` | `true` | Ignore Google Docs, Sheets and Slides |

A continuous stream of changes delays a sync by 12 debounce periods at most.
A change to an excluded path does not start a sync.

Google Docs have no file content that bisync can copy. Keep
`skipGoogleDocs` set to `true` unless you know that you need them.

mrdrive also skips dangling shortcuts: shortcuts to files that the account
cannot open. One of them stops a whole bisync run. To keep them in the
listings, add `skip_dangling_shortcuts=false` to the remote, for example
`gdrive,skip_dangling_shortcuts=false:Documents`.

## Drive remote

mrdrive uses your own Google OAuth client. The shared client ID of rclone
does not work for this purpose. To create the client and the remote, follow
[oauth-client.md](oauth-client.md).

The remote goes to `~/.config/mrdrive/rclone.conf`. mrdrive writes the
refreshed OAuth token back to this file, so the file must be writable.

To make sure that the remote works, run `mrdrived rclone lsf gdrive:`.

## Shared drives

One remote points at My Drive or at one shared drive. To sync a shared
drive, create a second remote for it:

1. Run `mrdrived rclone config`. Create a remote of type `drive`, for
   example `team`, with the same client ID, client secret and scope.
2. When rclone asks "Configure this as a Shared Drive (Team Drive)?",
   answer `y`.
3. Select the shared drive from the list.

rclone writes the ID of the shared drive to the `team_drive` key of the
remote. A folder then uses `"remote": "team:Projects"`.

To sync a shared drive without a second remote, give its ID in the remote
string. The ID is the last part of the URL of the shared drive in the
browser:

```json
"remote": "gdrive,team_drive=0ABCdefGHIjklUk9PVA:Projects"
```

## First sync

bisync compares each run with the listings of the previous run. A new
folder has no listings, so its first run must be a resync. A resync copies
the files that are missing on each side and deletes nothing.

```sh
mrdrived sync -resync -dry-run documents
mrdrived sync -resync documents
```

Do not run the first resync on two empty directories. bisync refuses to
sync after an empty resync.

If you change `exclude`, run a resync again. bisync stops with an error
until you do.

## Home Manager module

The flake exports `homeModules.default`. The module writes `config.json`
and runs `mrdrived watch` as a systemd user service.

```nix
{
  imports = [ mrdrive.homeModules.default ];
  services.mrdrive = {
    enable = true;
    target = "graphical-session.target";
    rcloneConfigSource = config.age.secrets.mrdrive-rclone.path;
    folders.documents = {
      local = "/home/me/Documents";
      remote = "gdrive:Documents";
      exclude = [ "*.swp" ];
    };
  };
}
```

The attribute name of a folder is its folder name. The options
`pollInterval`, `debounce`, `fullSyncInterval` and `retryDelay` match the
keys of the configuration file. `target` is the user target that starts and
stops the service, `default.target` by default. If `rclone.conf` does not
exist, the service copies `rcloneConfigSource` to it before it starts. The
copy stays writable, because rclone writes refreshed OAuth tokens to it.

## systemd user service

Without Home Manager, install this unit as
`~/.config/systemd/user/mrdrive.service`:

```ini
[Unit]
Description=mrdrive
After=network-online.target

[Service]
ExecStart=%h/.nix-profile/bin/mrdrived watch
Restart=on-failure
RestartSec=10
SuccessExitStatus=143

[Install]
WantedBy=default.target
```

On SIGTERM, mrdrived lets a running bisync finish its current transfer and
save its listings, then exits with status 0 or 143. The graceful stop takes
up to 90 seconds. A bisync that stops in the middle of a run without this
shutdown needs a resync.

## Files

| Path | Content |
| --- | --- |
| `~/.config/mrdrive/config.json` | Configuration |
| `~/.config/mrdrive/rclone.conf` | rclone remotes and OAuth tokens |
| `~/.local/state/mrdrive/status.json` | Folder states |
| `~/.local/state/mrdrive/bisync/<folder>/` | bisync listings and lock file |
| `~/.local/state/mrdrive/filters/<folder>.txt` | Filters generated from `exclude` |
| `$XDG_RUNTIME_DIR/mrdrive.sock` | Control socket of the daemon |

mrdrive follows `XDG_CONFIG_HOME`, `XDG_STATE_HOME` and `XDG_RUNTIME_DIR`.
