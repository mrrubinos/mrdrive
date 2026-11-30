# Interface for status bars and panels

mrdrive exposes the state of the daemon in three ways:

- the status file `~/.local/state/mrdrive/status.json`,
- the stream of `mrdrive status -json -follow`,
- the control socket, which asks the daemon to sync.

## Status file

`mrdrive status` reads `~/.local/state/mrdrive/status.json`. The file
is the interface for status bars and panels. The daemon writes a new file
after each state change and renames it over the old one, so a reader never
sees a partial file.

`mrdrive status -json -follow` prints the file as one JSON line, then one
line after each change. A panel can read this stream instead of the file.

| Field | Meaning |
| --- | --- |
| `schemaVersion` | Version of this format. It increases when a field changes its meaning or goes away. A new field does not change it |
| `pid` | Process ID of the daemon |
| `updated` | Time of the last write |
| `folders[].name` | Folder name from the configuration |
| `folders[].local` | Local directory |
| `folders[].remote` | rclone remote and path |
| `folders[].state` | One of the states below |
| `folders[].since` | Time of the last change of state |
| `folders[].lastSync` | Time of the last successful sync. Absent before the first one |
| `folders[].message` | The error for `failed`, `needs-resync` and `needs-auth`. Absent otherwise |
| `folders[].files` | Number of files after the last successful sync |
| `folders[].size` | Total size in bytes after the last successful sync |
| `folders[].conflicts` | Paths of the conflict copies that bisync made (`*.conflictN`), relative to the folder. Absent when there is none |
| `folders[].lastChange` | The last sync that transferred or deleted a file. Absent before the first one |
| `folders[].lastChange.at` | Time when that sync ended |
| `folders[].lastChange.seconds` | Duration of that sync |
| `folders[].lastChange.uploadedFiles`, `uploadedBytes` | Files and bytes copied to the remote |
| `folders[].lastChange.downloadedFiles`, `downloadedBytes` | Files and bytes copied to the local directory |
| `folders[].lastChange.deleted` | Files deleted on either side |
| `folders[].progress` | Present only in the `syncing` state. Updated once a second |
| `folders[].progress.bytes` | Bytes transferred so far |
| `folders[].progress.totalBytes` | Bytes of the transfers that rclone knows about. It grows while the sync runs |
| `folders[].progress.speed` | Average transfer rate in bytes per second |
| `folders[].progress.transferring` | Paths of the files in transfer now |
| `folders[].pendingSince` | Time of the first local or remote change that no sync picked up yet. The sync follows after `debounce` |
| `folders[].retryAt` | Time of the next retry after a failed sync |
| `folders[].fullSyncAt` | Time of the next full sync |
| `folders[].localFree`, `localTotal` | Free and total bytes of the file system of the local directory. Read after each sync |
| `folders[].remoteUsed`, `remoteTotal` | Bytes that count against the quota of the remote, and the quota. For Drive, `remoteUsed` includes the trash and the other Google services of the account. Read at most every 10 minutes. Absent `remoteTotal` means no limit |

A restarted daemon keeps `lastSync`, `files`, `size`, `conflicts`,
`lastChange` and the space fields from the file of the previous daemon.

Times are RFC 3339. A folder is in one of these states:

| State | Meaning |
| --- | --- |
| `starting` | The daemon has not yet synced the folder |
| `idle` | The last sync was successful |
| `syncing` | A bisync runs now |
| `failed` | The last sync failed. mrdrive retries after `retryDelay` |
| `needs-resync` | bisync has no listings. Run `mrdrived sync -resync FOLDER` |
| `needs-auth` | Google rejected the login of the remote. Run the `mrdrived rclone config reconnect` command in `message`, then `mrdrive trigger FOLDER` |
| `stopped` | The daemon exited |

A daemon that crashed leaves its last state in the file. If the state is not
`stopped`, check that `pid` is a running process.

## Control socket

`mrdrive trigger` talks to the daemon through the Unix socket
`$XDG_RUNTIME_DIR/mrdrive.sock`. If `XDG_RUNTIME_DIR` is not set, the
socket is `~/.local/state/mrdrive/mrdrive.sock`. Only the owner can
open it. Each connection carries one request line and one reply line:

```text
sync [FOLDER...]
```

The daemon replies `ok`, or `error` followed by a space and a message on one
line. A request without folder names syncs every folder. The daemon closes a
connection that sends no request within 5 seconds. A request line is at most
4096 bytes.

