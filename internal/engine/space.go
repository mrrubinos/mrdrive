package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/rclone/rclone/fs"
)

// Usage is the space of one side of a folder in bytes. Used counts all that
// takes space, trash and other services of the account included. A zero
// Total means that the side reports no limit.
type Usage struct {
	Used  int64
	Free  int64
	Total int64
}

// ErrNoSpaceInfo is returned when a backend cannot report its space.
var ErrNoSpaceInfo = errors.New("backend does not report its space")

// LocalSpace reports the space of the file system that holds the local
// directory.
func (f *Folder) LocalSpace(ctx context.Context) (Usage, error) {
	return space(ctx, f.local)
}

// RemoteSpace reports the space of the remote. For Drive this is the quota
// of the account, which takes one API call.
func (f *Folder) RemoteSpace(ctx context.Context) (Usage, error) {
	return space(ctx, f.remote)
}

func space(ctx context.Context, f fs.Fs) (Usage, error) {
	about := f.Features().About
	if about == nil {
		return Usage{}, fmt.Errorf("space of %s: %w", fs.ConfigString(f), ErrNoSpaceInfo)
	}
	u, err := about(ctx)
	if err != nil {
		return Usage{}, fmt.Errorf("space of %s: %w", fs.ConfigString(f), err)
	}
	return Usage{Used: value(u.Used) + value(u.Trashed) + value(u.Other), Free: value(u.Free), Total: value(u.Total)}, nil
}

func value(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
