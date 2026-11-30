package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestReadInventory(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "x.path1.lst")
	listing := `# bisync listing v1 from 2026-11-29T08:16:39.476372399+0000
-       27 - - 2026-11-29T07:57:01.006000000+0000 "a.txt"
-       27 md5:9f9f - 2026-11-29T07:56:58.004109608+0000 "a.txt.conflict1"
- 100000000 - - 2026-11-29T07:56:24.021203487+0000 "big.bin"
d       -1 - - 2026-11-29T07:54:09.500286407+0000 "sub dir"
-        5 - - 2026-11-29T07:53:55.066000000+0000 "sub dir/say \"hi\".txt"
-        3 - - 2026-11-29T07:53:55.066000000+0000 "sub dir/notes.md.conflict12"
`
	if err := os.WriteFile(path, []byte(listing), 0o600); err != nil {
		t.Fatal(err)
	}
	inv, err := readInventory(path)
	if err != nil {
		t.Fatalf("readInventory: %v", err)
	}
	if inv.Files != 5 || inv.Bytes != 100000062 {
		t.Errorf("inventory = %d files, %d bytes, want 5 files, 100000062 bytes", inv.Files, inv.Bytes)
	}
	want := []string{"a.txt.conflict1", "sub dir/notes.md.conflict12"}
	if !slices.Equal(inv.Conflicts, want) {
		t.Errorf("conflicts = %q, want %q", inv.Conflicts, want)
	}
}

func TestReadInventoryRejectsUnknownLines(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "x.path1.lst")
	if err := os.WriteFile(path, []byte("-  12 \"no time field\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readInventory(path); err == nil {
		t.Error("readInventory of a malformed line succeeded, want an error")
	}
}

func TestInventoryAfterSync(t *testing.T) {
	p := openPair(t, nil)
	mtime := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	write(t, filepath.Join(p.local, "a.txt"), "alpha", mtime)
	write(t, filepath.Join(p.remote, "sub", "b.txt"), "beta!", mtime)
	write(t, filepath.Join(p.remote, "sub", "c.txt.conflict1"), "old", mtime)
	if _, err := p.folder.Inventory(); err == nil {
		t.Error("Inventory before the first sync succeeded, want an error")
	}
	if _, err := p.folder.Sync(t.Context(), Options{Resync: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}
	inv, err := p.folder.Inventory()
	if err != nil {
		t.Fatalf("Inventory: %v", err)
	}
	if inv.Files != 3 || inv.Bytes != 13 || !slices.Equal(inv.Conflicts, []string{"sub/c.txt.conflict1"}) {
		t.Errorf("inventory = %+v, want 3 files, 13 bytes, one conflict", inv)
	}
}

func TestReadEntries(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "x.path2.lst")
	listing := `# bisync listing v1 from 2026-11-29T08:16:39.476372399+0000
-       27 - - 2026-11-29T07:57:01.006000000+0000 "a.txt"
d       -1 - - 2026-11-29T07:54:09.500286407+0000 "sub dir"
-        5 - - 2026-11-29T07:53:55.066000000+0000 "sub dir/say \"hi\".txt"
`
	if err := os.WriteFile(path, []byte(listing), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readEntries(path, map[string]bool{"a.txt": true, "sub dir": true, "missing": true})
	if err != nil {
		t.Fatalf("readEntries: %v", err)
	}
	want := map[string]entry{
		"a.txt":   {size: 27, modTime: time.Date(2026, 11, 29, 7, 57, 1, 6_000_000, time.UTC)},
		"sub dir": {dir: true, size: -1, modTime: time.Date(2026, 11, 29, 7, 54, 9, 500_286_407, time.UTC)},
	}
	if len(got) != len(want) {
		t.Fatalf("entries = %+v, want %+v", got, want)
	}
	for name, w := range want {
		g, ok := got[name]
		if !ok || g.dir != w.dir || g.size != w.size || !g.modTime.Equal(w.modTime) {
			t.Errorf("entry %q = %+v, want %+v", name, g, w)
		}
	}
}
