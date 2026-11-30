package status

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func TestStoreTransitions(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	c := &clock{t: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	s, err := NewStore(path, []string{"docs", "photos"}, c.now)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	c.advance(time.Minute)
	mustSet(t, s, "docs", Syncing, "")
	c.advance(time.Minute)
	mustSet(t, s, "docs", Idle, "")
	syncedAt := c.t
	c.advance(time.Minute)
	mustSet(t, s, "photos", Failed, "offline")

	snap, err := Read(path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if snap.PID != os.Getpid() || len(snap.Folders) != 2 {
		t.Fatalf("snapshot = %+v", snap)
	}
	docs, photos := snap.Folders[0], snap.Folders[1]
	if docs.State != Idle || !docs.LastSync.Equal(syncedAt) || !docs.Since.Equal(syncedAt) {
		t.Errorf("docs = %+v, want idle since and synced at %v", docs, syncedAt)
	}
	if photos.State != Failed || photos.Message != "offline" || !photos.LastSync.IsZero() {
		t.Errorf("photos = %+v, want failed with a message and no last sync", photos)
	}

	if err := s.Set("missing", Idle, ""); err == nil {
		t.Error("Set on an unknown folder succeeded, want an error")
	}
}

func TestIdleWithoutSyncKeepsLastSync(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	c := &clock{t: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	s, err := NewStore(path, []string{"docs"}, c.now)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	mustSet(t, s, "docs", Idle, "")
	if got := s.Snapshot().Folders[0].LastSync; !got.IsZero() {
		t.Errorf("LastSync = %v after starting -> idle, want zero", got)
	}
}

func TestNewStoreCarriesLastSync(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	c := &clock{t: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	first, err := NewStore(path, []string{"docs"}, c.now)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	mustSet(t, first, "docs", Syncing, "")
	mustSet(t, first, "docs", Idle, "")
	syncedAt := c.t

	c.advance(time.Hour)
	second, err := NewStore(path, []string{"docs", "new"}, c.now)
	if err != nil {
		t.Fatalf("NewStore again: %v", err)
	}
	snap := second.Snapshot()
	if got := snap.Folders[0]; got.State != Starting || !got.LastSync.Equal(syncedAt) {
		t.Errorf("docs = %+v, want starting with last sync %v", got, syncedAt)
	}
	if got := snap.Folders[1]; !got.LastSync.IsZero() {
		t.Errorf("new = %+v, want no last sync", got)
	}
}

func TestNewStoreIgnoresCorruptFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path, []string{"docs"}, time.Now); err != nil {
		t.Fatalf("NewStore over a corrupt file: %v", err)
	}
	if _, err := Read(path); err != nil {
		t.Errorf("Read after rewrite: %v", err)
	}
}

func TestStateText(t *testing.T) {
	t.Parallel()
	for state, name := range stateNames {
		text, err := state.MarshalText()
		if err != nil || string(text) != name {
			t.Errorf("MarshalText(%v) = %q, %v", state, text, err)
		}
		var back State
		if err := back.UnmarshalText(text); err != nil || back != state {
			t.Errorf("UnmarshalText(%q) = %v, %v", text, back, err)
		}
	}
	var s State
	if err := s.UnmarshalText([]byte("bogus")); err == nil {
		t.Error("UnmarshalText(bogus) succeeded, want an error")
	}
	if _, err := State(99).MarshalText(); err == nil {
		t.Error("MarshalText(99) succeeded, want an error")
	}
}

func mustSet(t *testing.T, s *Store, name string, state State, message string) {
	t.Helper()
	if err := s.Set(name, state, message); err != nil {
		t.Fatalf("Set(%s, %v): %v", name, state, err)
	}
}

func TestStopMarksEveryFolderAndEndsUpdates(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	c := &clock{t: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	s, err := NewStore(path, []string{"docs", "photos"}, c.now)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	mustSet(t, s, "docs", Syncing, "")
	mustSet(t, s, "docs", Idle, "")
	syncedAt := c.t
	mustSet(t, s, "photos", Failed, "offline")

	c.advance(time.Minute)
	if err := s.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := s.Set("docs", Syncing, ""); !errors.Is(err, ErrStopped) {
		t.Errorf("Set after Stop = %v, want ErrStopped", err)
	}
	if err := s.Stop(); err != nil {
		t.Errorf("second Stop: %v", err)
	}

	snap, err := Read(path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	for _, f := range snap.Folders {
		if f.State != Stopped || !f.Since.Equal(c.t) || f.Message != "" {
			t.Errorf("%s = %+v, want stopped since %v without a message", f.Name, f, c.t)
		}
	}
	if got := snap.Folders[0].LastSync; !got.Equal(syncedAt) {
		t.Errorf("docs LastSync = %v, want %v", got, syncedAt)
	}
}

func TestStatusFileFormat(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	c := &clock{t: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	s, err := NewStore(path, []string{"docs", "photos"}, c.now)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	s.pid = 4242
	mustSet(t, s, "docs", Syncing, "")
	c.advance(time.Minute)
	mustSet(t, s, "docs", Idle, "")
	c.advance(time.Minute)
	mustSet(t, s, "photos", Failed, "offline")
	err = s.Update("docs", func(f *Folder) {
		f.Local, f.Remote = "/home/me/docs", "gdrive:docs"
		f.Files, f.Size, f.Conflicts = 2, 1200, []string{"a.txt.conflict1"}
		f.LastChange = &Change{At: c.t, Seconds: 1.5, UploadedFiles: 1, UploadedBytes: 300, Deleted: 2}
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{
  "schemaVersion": 1,
  "pid": 4242,
  "updated": "2026-01-01T10:02:00Z",
  "folders": [
    {
      "name": "docs",
      "local": "/home/me/docs",
      "remote": "gdrive:docs",
      "state": "idle",
      "since": "2026-01-01T10:01:00Z",
      "lastSync": "2026-01-01T10:01:00Z",
      "files": 2,
      "size": 1200,
      "conflicts": [
        "a.txt.conflict1"
      ],
      "lastChange": {
        "at": "2026-01-01T10:02:00Z",
        "seconds": 1.5,
        "uploadedFiles": 1,
        "uploadedBytes": 300,
        "downloadedFiles": 0,
        "downloadedBytes": 0,
        "deleted": 2
      }
    },
    {
      "name": "photos",
      "state": "failed",
      "since": "2026-01-01T10:02:00Z",
      "message": "offline"
    }
  ]
}
`
	if string(got) != want {
		t.Errorf("status file =\n%s\nwant\n%s", got, want)
	}
}

func TestFollowEmitsEachChange(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	snaps := make(chan Snapshot, 16)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Follow(ctx, path, func(s Snapshot) error {
			snaps <- s
			return nil
		})
	}()
	next := func(want State) {
		t.Helper()
		select {
		case s := <-snaps:
			if got := s.Folders[0].State; got != want {
				t.Fatalf("followed state = %v, want %v", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no snapshot with state %v", want)
		}
	}

	s, err := NewStore(path, []string{"docs"}, time.Now)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	next(Starting)
	mustSet(t, s, "docs", Syncing, "")
	next(Syncing)
	mustSet(t, s, "docs", Idle, "")
	next(Idle)

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Follow = %v, want context.Canceled", err)
	}
}

func TestFollowStopsOnEmitError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	if _, err := NewStore(path, []string{"docs"}, time.Now); err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	errBroken := errors.New("broken pipe")
	err := Follow(t.Context(), path, func(Snapshot) error { return errBroken })
	if !errors.Is(err, errBroken) {
		t.Errorf("Follow = %v, want the emit error", err)
	}
}

func TestFollowFailsWithoutStateDirectory(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "missing", "status.json")
	if err := Follow(t.Context(), path, func(Snapshot) error { return nil }); err == nil {
		t.Error("Follow without a state directory succeeded, want an error")
	}
}

func TestUpdateAndCarryOver(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	c := &clock{t: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	s, err := NewStore(path, []string{"docs"}, c.now)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	err = s.Update("docs", func(f *Folder) {
		f.Local, f.Remote = "/home/me/docs", "gdrive:docs"
		f.Files, f.Size, f.Conflicts = 3, 1200, []string{"a.txt.conflict1"}
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := s.Update("missing", func(*Folder) {}); err == nil {
		t.Error("Update of an unknown folder succeeded, want an error")
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := s.Update("docs", func(*Folder) {}); !errors.Is(err, ErrStopped) {
		t.Errorf("Update after Stop = %v, want ErrStopped", err)
	}

	next, err := NewStore(path, []string{"docs"}, c.now)
	if err != nil {
		t.Fatalf("NewStore again: %v", err)
	}
	got := next.Snapshot().Folders[0]
	if got.State != Starting || got.Files != 3 || got.Size != 1200 || !slices.Equal(got.Conflicts, []string{"a.txt.conflict1"}) {
		t.Errorf("carried folder = %+v, want starting with the inventory of the last run", got)
	}
}

func TestLeavingSyncingClearsProgress(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	s, err := NewStore(path, []string{"docs"}, time.Now)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	mustSet(t, s, "docs", Syncing, "")
	if err := s.Update("docs", func(f *Folder) { f.Progress = &Progress{Bytes: 10, TotalBytes: 20} }); err != nil {
		t.Fatal(err)
	}
	if s.Snapshot().Folders[0].Progress == nil {
		t.Fatal("progress missing while syncing")
	}
	mustSet(t, s, "docs", Idle, "")
	if p := s.Snapshot().Folders[0].Progress; p != nil {
		t.Errorf("progress after idle = %+v, want none", p)
	}
}

func TestProgressFormat(t *testing.T) {
	t.Parallel()
	got, err := json.Marshal(Progress{Bytes: 10, TotalBytes: 20, Speed: 1.5, Transferring: []string{"a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"bytes":10,"totalBytes":20,"speed":1.5,"transferring":["a.txt"]}`; string(got) != want {
		t.Errorf("progress = %s, want %s", got, want)
	}
}

func TestStopClearsSchedule(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "status.json")
	s, err := NewStore(path, []string{"docs"}, time.Now)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	at := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	if err := s.Update("docs", func(f *Folder) { f.PendingSince, f.RetryAt, f.FullSyncAt = at, at, at }); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	f := s.Snapshot().Folders[0]
	if !f.PendingSince.IsZero() || !f.RetryAt.IsZero() || !f.FullSyncAt.IsZero() {
		t.Errorf("schedule after Stop = %v, %v, %v, want none", f.PendingSince, f.RetryAt, f.FullSyncAt)
	}
}
