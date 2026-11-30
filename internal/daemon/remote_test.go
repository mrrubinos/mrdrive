package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mrrubinos/mrdrive/internal/schedule"
	"github.com/mrrubinos/mrdrive/internal/status"
)

func TestChangedPaths(t *testing.T) {
	t.Parallel()
	var c changedPaths
	c.add("a")
	c.add("b")
	c.add("a")
	paths, complete := c.take()
	slices.Sort(paths)
	if !complete || !slices.Equal(paths, []string{"a", "b"}) {
		t.Errorf("take = %q, %v, want [a b], true", paths, complete)
	}
	if paths, complete := c.take(); !complete || len(paths) != 0 {
		t.Errorf("second take = %q, %v, want empty, true", paths, complete)
	}
	for i := range maxChangedPaths + 1 {
		c.add(fmt.Sprint(i))
	}
	if paths, complete := c.take(); complete || len(paths) != 0 {
		t.Errorf("take after overflow = %d paths, %v, want none, false", len(paths), complete)
	}
}

func TestRemoteEchoSkipsSync(t *testing.T) {
	fx := newFixture(t)
	store, err := status.NewStore(fx.paths.StatusFile(), []string{"test"}, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
	r := &runner{
		cfg: fx.cfg.Folders[0], paths: fx.paths, poll: time.Hour, store: store,
		syncMu: &sync.Mutex{}, triggers: schedule.NewTriggers(), wg: &wg, log: discard,
	}
	syncs := func(cause schedule.Cause, paths ...string) bool {
		t.Helper()
		for _, p := range paths {
			r.remote.add(p)
		}
		err := r.sync(ctx, cause)
		if err != nil && !errors.Is(err, schedule.ErrSkipped) {
			t.Fatalf("sync: %v", err)
		}
		return err == nil
	}

	if err := os.WriteFile(filepath.Join(fx.local, "new.txt"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !syncs(schedule.Other) {
		t.Fatal("first sync skipped")
	}
	if syncs(schedule.RemoteOnly, "new.txt", "seed.txt") {
		t.Error("the echo of an upload ran a sync")
	}
	if !syncs(schedule.Other, "new.txt") {
		t.Error("a sync with another cause skipped")
	}
	echoes := make([]string, maxChangedPaths+1)
	for i := range echoes {
		echoes[i] = fmt.Sprintf("echo%d.txt", i)
	}
	if !syncs(schedule.RemoteOnly, echoes...) {
		t.Error("more changes than the limit skipped the sync")
	}

	if err := os.WriteFile(filepath.Join(fx.remote, "other.txt"), []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !syncs(schedule.RemoteOnly, "other.txt") {
		t.Fatal("a remote change by another client skipped the sync")
	}
	if _, err := os.Stat(filepath.Join(fx.local, "other.txt")); err != nil {
		t.Errorf("remote change did not arrive: %v", err)
	}

	r.synced = false
	if !syncs(schedule.RemoteOnly, "new.txt") {
		t.Error("a sync after a failed one skipped")
	}
}
