package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRemoteUnchanged(t *testing.T) {
	p := openPair(t, nil)
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	write(t, filepath.Join(p.local, "a.txt"), "seed", past)
	write(t, filepath.Join(p.local, "dir", "b.txt"), "seed", past)
	if _, err := p.folder.Sync(t.Context(), Options{Resync: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}
	write(t, filepath.Join(p.local, "new.txt"), "uploaded", past)
	if err := os.Remove(filepath.Join(p.local, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.folder.Sync(t.Context(), Options{}); err != nil {
		t.Fatalf("sync: %v", err)
	}

	unchanged := func(paths ...string) bool {
		t.Helper()
		same, err := p.folder.RemoteUnchanged(t.Context(), paths)
		if err != nil {
			t.Fatalf("RemoteUnchanged(%q): %v", paths, err)
		}
		return same
	}
	if !unchanged("new.txt", "a.txt", "dir", "dir/b.txt", "missing/c.txt") {
		t.Error("the changes of the last sync count as remote changes")
	}
	if !unchanged() {
		t.Error("no paths count as a remote change")
	}

	write(t, filepath.Join(p.remote, "dir", "b.txt"), "edited", past.Add(time.Minute))
	write(t, filepath.Join(p.remote, "other.txt"), "added", past)
	if err := os.Remove(filepath.Join(p.remote, "new.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(p.remote, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"dir/b.txt", "other.txt", "new.txt", "empty"} {
		if unchanged("a.txt", path) {
			t.Errorf("remote change to %s is not reported", path)
		}
	}
}

func TestSameEntries(t *testing.T) {
	at := time.Date(2026, 11, 30, 6, 49, 4, 229_000_000, time.UTC)
	file := entry{size: 38, modTime: at}
	dir := entry{dir: true, modTime: at}
	tests := []struct {
		name           string
		prior, current *entry
		precision      time.Duration
		want           bool
	}{
		{"absent on both", nil, nil, time.Nanosecond, true},
		{"same file", &file, &file, time.Nanosecond, true},
		{"directory with a new time", &dir, &entry{dir: true, modTime: at.Add(time.Hour)}, time.Nanosecond, true},
		{"new file", nil, &file, time.Nanosecond, false},
		{"deleted file", &file, nil, time.Nanosecond, false},
		{"other size", &file, &entry{size: 39, modTime: at}, time.Nanosecond, false},
		{"other time", &file, &entry{size: 38, modTime: at.Add(time.Millisecond)}, time.Nanosecond, false},
		{"time within precision", &file, &entry{size: 38, modTime: at.Add(time.Millisecond / 2)}, time.Millisecond, true},
		{"file became directory", &file, &dir, time.Nanosecond, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sameEntry(tt.prior, tt.current, tt.precision); got != tt.want {
				t.Errorf("sameEntry = %v, want %v", got, tt.want)
			}
		})
	}
}
