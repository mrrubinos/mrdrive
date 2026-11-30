package engine

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"time"

	"github.com/rclone/rclone/fs"
)

// RemoteUnchanged reports whether each of paths, relative to the remote, is
// still as the last sync left it: absent, a directory, or a file with the
// same size and modification time. Drive reports the changes that bisync
// makes, and this check tells them apart from changes by other clients. It
// lists the parent directory of each path once.
func (f *Folder) RemoteUnchanged(ctx context.Context, paths []string) (bool, error) {
	want := make(map[string]bool, len(paths))
	parents := make(map[string]bool)
	for _, p := range paths {
		want[p] = true
		parents[parentDir(p)] = true
	}
	prior, err := f.priorRemote(want)
	if err != nil {
		return false, err
	}
	current := make(map[string]entry, len(paths))
	for parent := range parents {
		if err := f.listRemote(ctx, parent, want, current); err != nil {
			return false, err
		}
	}
	precision := f.remote.Precision()
	for p := range want {
		if !sameEntry(lookup(prior, p), lookup(current, p), precision) {
			return false, nil
		}
	}
	return true, nil
}

func (f *Folder) priorRemote(want map[string]bool) (map[string]entry, error) {
	matches, err := filepath.Glob(filepath.Join(f.workdir, "*.path2.lst"))
	if err != nil {
		return nil, fmt.Errorf("find remote listing: %w", err)
	}
	if len(matches) == 0 {
		return nil, ErrNoListing
	}
	return readEntries(matches[0], want)
}

func (f *Folder) listRemote(ctx context.Context, dir string, want map[string]bool, into map[string]entry) error {
	entries, err := f.remote.List(ctx, dir)
	if errors.Is(err, fs.ErrorDirNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list remote %q: %w", dir, err)
	}
	for _, e := range entries {
		if !want[e.Remote()] {
			continue
		}
		switch e := e.(type) {
		case fs.Directory:
			into[e.Remote()] = entry{dir: true, size: -1, modTime: e.ModTime(ctx)}
		case fs.Object:
			into[e.Remote()] = entry{size: e.Size(), modTime: e.ModTime(ctx)}
		default:
			return fmt.Errorf("list remote %q: entry %q has the unknown type %T", dir, e.Remote(), e)
		}
	}
	return nil
}

func parentDir(p string) string {
	if dir := path.Dir(p); dir != "." {
		return dir
	}
	return ""
}

func lookup(entries map[string]entry, name string) *entry {
	if e, ok := entries[name]; ok {
		return &e
	}
	return nil
}

// sameEntry reports whether current is what bisync recorded as prior. A nil
// entry is absent. Directories match on existence only, because a change
// below a directory changes its time.
func sameEntry(prior, current *entry, precision time.Duration) bool {
	switch {
	case prior == nil || current == nil:
		return prior == nil && current == nil
	case prior.dir || current.dir:
		return prior.dir && current.dir
	default:
		return prior.size == current.size && current.modTime.Sub(prior.modTime).Abs() < max(precision, time.Nanosecond)
	}
}
