//go:build linux

// Package watch reports changes anywhere below a local directory with
// inotify.
package watch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const eventMask = syscall.IN_CREATE | syscall.IN_DELETE | syscall.IN_CLOSE_WRITE |
	syscall.IN_MOVED_FROM | syscall.IN_MOVED_TO | syscall.IN_ATTRIB |
	syscall.IN_DELETE_SELF | syscall.IN_MOVE_SELF | syscall.IN_ONLYDIR

// ErrRootGone is returned by [Watcher.Run] when the watched directory is
// deleted or moved away.
var ErrRootGone = errors.New("watch: root directory deleted or moved")

// Watcher watches one directory tree. Create it with [New].
type Watcher struct {
	root     string
	excluded func(rel string, dir bool) bool
	file     *os.File
	fd       int

	mu   sync.Mutex
	dirs map[int32]string
}

// New starts watching every directory below root, root included. An event
// on a path for which excluded returns true reports no change. excluded gets
// the slash-separated path relative to root. A nil excluded excludes nothing.
func New(root string, excluded func(rel string, dir bool) bool) (*Watcher, error) {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("inotify init: %w", err)
	}
	w := &Watcher{
		root:     filepath.Clean(root),
		excluded: excluded,
		file:     os.NewFile(uintptr(fd), "inotify"),
		fd:       fd,
		dirs:     make(map[int32]string),
	}
	if err := w.file.SetReadDeadline(time.Time{}); err != nil {
		return nil, errors.Join(fmt.Errorf("inotify file is not pollable: %w", err), w.file.Close())
	}
	if err := w.addTree(w.root); err != nil {
		return nil, errors.Join(err, w.file.Close())
	}
	return w, nil
}

// Run calls changed after each batch of events that holds an event on a path
// that is not excluded, until ctx is done or the root goes away. It closes
// the watcher before it returns.
func (w *Watcher) Run(ctx context.Context, changed func()) error {
	interrupted := make(chan error, 1)
	stop := context.AfterFunc(ctx, func() {
		interrupted <- w.file.SetReadDeadline(time.Now())
	})
	defer stop()

	buf := make([]byte, 64*(syscall.SizeofInotifyEvent+syscall.NAME_MAX+1))
	for {
		n, err := w.file.Read(buf)
		if ctx.Err() != nil {
			var deadlineErr error
			if !stop() {
				deadlineErr = <-interrupted
			}
			return errors.Join(ctx.Err(), deadlineErr, w.file.Close())
		}
		if err != nil {
			return errors.Join(fmt.Errorf("inotify read: %w", err), w.file.Close())
		}
		relevant, gone, err := w.handle(buf[:n])
		if err != nil {
			return errors.Join(err, w.file.Close())
		}
		if relevant || gone {
			changed()
		}
		if gone {
			return errors.Join(ErrRootGone, w.file.Close())
		}
	}
}

func (w *Watcher) handle(buf []byte) (relevant, rootGone bool, err error) {
	for len(buf) >= syscall.SizeofInotifyEvent {
		ev := (*syscall.InotifyEvent)(unsafe.Pointer(&buf[0]))
		end := syscall.SizeofInotifyEvent + int(ev.Len)
		if end > len(buf) {
			return false, false, errors.New("inotify read: truncated event")
		}
		name := cString(buf[syscall.SizeofInotifyEvent:end])
		buf = buf[end:]

		if ev.Mask&syscall.IN_Q_OVERFLOW != 0 {
			relevant = true
			continue
		}
		w.mu.Lock()
		dir, known := w.dirs[ev.Wd]
		if ev.Mask&syscall.IN_IGNORED != 0 {
			delete(w.dirs, ev.Wd)
		}
		w.mu.Unlock()
		if !known {
			continue
		}
		if dir == w.root && ev.Mask&(syscall.IN_DELETE_SELF|syscall.IN_MOVE_SELF) != 0 {
			return true, true, nil
		}
		path := filepath.Join(dir, name)
		if ev.Mask&syscall.IN_ISDIR != 0 && ev.Mask&(syscall.IN_CREATE|syscall.IN_MOVED_TO) != 0 {
			if err := w.addTree(path); err != nil {
				return false, false, err
			}
		}
		if !relevant && !w.isExcluded(path, name == "" || ev.Mask&syscall.IN_ISDIR != 0) {
			relevant = true
		}
	}
	return relevant, false, nil
}

func (w *Watcher) isExcluded(path string, dir bool) bool {
	if w.excluded == nil {
		return false
	}
	rel, err := filepath.Rel(w.root, path)
	if err != nil || rel == "." {
		return false
	}
	return w.excluded(filepath.ToSlash(rel), dir)
}

func (w *Watcher) addTree(root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path != root && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("walk %s: %w", path, err)
		}
		if !d.IsDir() {
			return nil
		}
		wd, err := syscall.InotifyAddWatch(w.fd, path, eventMask)
		switch {
		case err == nil:
		case errors.Is(err, syscall.ENOENT), errors.Is(err, syscall.ENOTDIR):
			return fs.SkipDir
		case errors.Is(err, syscall.ENOSPC):
			return fmt.Errorf("watch %s: inotify watch limit reached, raise fs.inotify.max_user_watches: %w", path, err)
		default:
			return fmt.Errorf("watch %s: %w", path, err)
		}
		w.mu.Lock()
		w.dirs[int32(wd)] = path
		w.mu.Unlock()
		return nil
	})
}

func cString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}
