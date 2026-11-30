# Security policy

## Report a vulnerability

Do not open a public issue for a vulnerability. Report it in private:

1. Open the
   [Security tab](https://github.com/mrrubinos/mrdrive/security) of this
   repository.
2. Click "Report a vulnerability".
3. Describe the problem and the steps that show it.

You get an answer in the advisory.

## Supported versions

Only the latest release gets security fixes.

## Scope

mrdrive stores OAuth tokens in `~/.config/mrdrive/rclone.conf` and listens
on a Unix socket that only its owner can open. A problem that exposes the
tokens, the files of a synced folder, or the socket to another user is in
scope. A problem in rclone itself goes to the
[rclone project](https://github.com/rclone/rclone/security).
