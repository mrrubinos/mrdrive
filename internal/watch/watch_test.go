//go:build linux

package watch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const eventTimeout = 5 * time.Second

type running struct {
	changes chan struct{}
	done    chan error
	cancel  context.CancelFunc
}

func start(t *testing.T, root string) *running {
	t.Helper()
	w, err := New(root, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	r := &running{changes: make(chan struct{}, 64), done: make(chan error, 1), cancel: cancel}
	go func() {
		r.done <- w.Run(ctx, func() {
			select {
			case r.changes <- struct{}{}:
			default:
			}
		})
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-r.done; !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v, want context.Canceled", err)
		}
	})
	return r
}

func (r *running) expectChange(t *testing.T, what string) {
	t.Helper()
	select {
	case <-r.changes:
	case <-time.After(eventTimeout):
		t.Fatalf("no change reported after %s", what)
	}
	for {
		select {
		case <-r.changes:
		default:
			return
		}
	}
}

func TestReportsChangesInNewSubdirectories(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := start(t, root)

	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.expectChange(t, "writing a file in the root")

	sub := filepath.Join(root, "sub", "deeper")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	r.expectChange(t, "creating nested directories")

	if err := os.WriteFile(filepath.Join(sub, "b.txt"), []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.expectChange(t, "writing a file in a new nested directory")

	if err := os.Remove(filepath.Join(sub, "b.txt")); err != nil {
		t.Fatal(err)
	}
	r.expectChange(t, "deleting a file")
}

func TestWatchesDirectoryMovedIn(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	root := t.TempDir()
	moved := filepath.Join(outside, "moved")
	if err := os.MkdirAll(filepath.Join(moved, "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := start(t, root)

	target := filepath.Join(root, "moved")
	if err := os.Rename(moved, target); err != nil {
		t.Fatal(err)
	}
	r.expectChange(t, "moving a directory in")

	if err := os.WriteFile(filepath.Join(target, "inner", "c.txt"), []byte("c"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.expectChange(t, "writing below a moved-in directory")
}

func TestStopsOnCancel(t *testing.T) {
	t.Parallel()
	w, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx, func() {}) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v, want context.Canceled", err)
		}
	case <-time.After(eventTimeout):
		t.Fatal("Run did not return after cancel")
	}
}

func TestReportsRootRemoved(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	w, err := New(root, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- w.Run(t.Context(), func() {}) }()
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrRootGone) {
			t.Errorf("Run = %v, want ErrRootGone", err)
		}
	case <-time.After(eventTimeout):
		t.Fatal("Run did not return after the root was removed")
	}
}

func TestNewFailsOnMissingRoot(t *testing.T) {
	t.Parallel()
	if _, err := New(filepath.Join(t.TempDir(), "missing"), nil); err == nil {
		t.Error("New on a missing directory succeeded, want an error")
	}
}

type eventLog struct {
	mu      sync.Mutex
	entries []string
}

func (l *eventLog) add(entry string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, entry)
}

func (l *eventLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.entries)
}

func TestExcludedEventsReportNoChange(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	var log eventLog
	w, err := New(root, func(rel string, _ bool) bool {
		log.add("check " + rel)
		return strings.HasSuffix(rel, ".swp") || rel == "skip" || strings.HasPrefix(rel, "skip/")
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())
	go func() { done <- w.Run(ctx, func() { log.add("changed") }) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("Run = %v, want context.Canceled", err)
		}
	})

	waitUntil := func(what string, cond func(entries []string) bool) {
		t.Helper()
		deadline := time.Now().Add(eventTimeout)
		for !cond(log.snapshot()) {
			if time.Now().After(deadline) {
				t.Fatalf("no %s in %q", what, log.snapshot())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitFor := func(entry string) {
		t.Helper()
		waitUntil(entry, func(entries []string) bool { return slices.Contains(entries, entry) })
	}

	if err := os.WriteFile(filepath.Join(root, ".a.txt.swp"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor("check .a.txt.swp")
	if err := os.MkdirAll(filepath.Join(root, "skip", "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	waitFor("check skip")
	if err := os.WriteFile(filepath.Join(root, "skip", "inner", "f.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor("check skip/inner/f.txt")
	if err := os.Mkdir(filepath.Join(root, "sentinel"), 0o700); err != nil {
		t.Fatal(err)
	}
	waitUntil("change after the sentinel", func(entries []string) bool {
		i := slices.Index(entries, "check sentinel")
		return i >= 0 && slices.Contains(entries[i:], "changed")
	})

	entries := log.snapshot()
	if slices.Contains(entries[:slices.Index(entries, "check sentinel")], "changed") {
		t.Errorf("change reported before the first included event: %q", entries)
	}
}
