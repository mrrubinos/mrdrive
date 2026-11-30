package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	dsconfig "github.com/mrrubinos/mrdrive/internal/config"
)

// ErrNeedsAuth is returned by [Open] and [Folder.Sync] when the OAuth server
// rejects the token of the remote, for example after a revoke or the 7-day
// expiry of a testing app. A new login with
// `mrdrived rclone config reconnect` recovers, and the next sync reads the
// new token from rclone.conf without a restart.
var ErrNeedsAuth = errors.New("the remote rejected its login")

// rcloneAuthHints are the texts that rclone puts in a token refresh error that
// retries cannot fix. rclone formats the OAuth error as text, so its type is
// lost.
var rcloneAuthHints = []string{
	`rclone config reconnect`,
	`make sure they're properly set up`,
}

func needsAuth(err error) bool {
	msg := err.Error()
	for _, hint := range rcloneAuthHints {
		if strings.Contains(msg, hint) {
			return true
		}
	}
	return false
}

func authError(remote string, err error) error {
	prefix, name, _, _ := dsconfig.SplitRemote(remote)
	name, _, _ = strings.Cut(name, ",")
	if prefix != "" {
		return fmt.Errorf("%w: %w", ErrNeedsAuth, err)
	}
	return fmt.Errorf("%w, run \"mrdrived rclone config reconnect %s:\": %w", ErrNeedsAuth, name, err)
}

// checkAuth asks the remote for its quota, which refreshes the token. bisync
// logs the cause of an abort and returns only [bisync.ErrBisyncAborted], so
// a failed sync needs this extra call to find a rejected login.
func (f *Folder) checkAuth(ctx context.Context) error {
	about := f.remote.Features().About
	if about == nil {
		return nil
	}
	if _, err := about(ctx); err != nil && needsAuth(err) {
		return authError(f.cfg.Remote, err)
	}
	return nil
}
