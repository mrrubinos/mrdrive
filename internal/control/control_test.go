package control

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func socketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ds")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return filepath.Join(dir, "s.sock")
}

func serve(t *testing.T, path string, handle Handler) {
	t.Helper()
	s, err := Listen(path)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, handle) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("Serve = %v, want context.Canceled", err)
		}
	})
}

func TestTriggerRoundTrip(t *testing.T) {
	t.Parallel()
	path := socketPath(t)
	var mu sync.Mutex
	var got [][]string
	serve(t, path, func(names []string) error {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, names)
		if slices.Contains(names, "bad") {
			return fmt.Errorf("unknown folder %q\nsecond line", "bad")
		}
		return nil
	})

	if err := Trigger(t.Context(), path, nil); err != nil {
		t.Fatalf("Trigger all: %v", err)
	}
	if err := Trigger(t.Context(), path, []string{"docs", "photos"}); err != nil {
		t.Fatalf("Trigger two: %v", err)
	}
	err := Trigger(t.Context(), path, []string{"bad"})
	if err == nil || err.Error() != `unknown folder "bad" second line` {
		t.Fatalf("Trigger bad = %v, want the handler error on one line", err)
	}

	mu.Lock()
	defer mu.Unlock()
	want := [][]string{{}, {"docs", "photos"}, {"bad"}}
	if len(got) != len(want) {
		t.Fatalf("handled %v, want %v", got, want)
	}
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("request %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestTriggerWithoutDaemon(t *testing.T) {
	t.Parallel()
	if err := Trigger(t.Context(), socketPath(t), nil); !errors.Is(err, ErrNotRunning) {
		t.Errorf("Trigger = %v, want ErrNotRunning", err)
	}
}

func TestListenRefusesSecondDaemon(t *testing.T) {
	t.Parallel()
	path := socketPath(t)
	serve(t, path, func([]string) error { return nil })
	if _, err := Listen(path); !errors.Is(err, ErrAlreadyRunning) {
		t.Errorf("second Listen = %v, want ErrAlreadyRunning", err)
	}
}

func TestRemove(t *testing.T) {
	t.Parallel()
	path := socketPath(t)
	s, err := Listen(path)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	if err := s.Remove(); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("socket still present after Remove: %v", err)
	}
	if err := s.Remove(); err != nil {
		t.Errorf("second Remove: %v", err)
	}
}

func TestListenReplacesStaleSocket(t *testing.T) {
	t.Parallel()
	path := socketPath(t)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	serve(t, path, func([]string) error { return nil })
	if err := Trigger(t.Context(), path, nil); err != nil {
		t.Errorf("Trigger after replacing a stale socket: %v", err)
	}
}

func TestCloseRemovesSocket(t *testing.T) {
	t.Parallel()
	path := socketPath(t)
	s, err := Listen(path)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("socket after Close: %v, want it removed", err)
	}
}
