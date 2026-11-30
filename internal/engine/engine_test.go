package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/rclone/rclone/backend/local"
	"github.com/rclone/rclone/fs/rc"

	dsconfig "github.com/mrrubinos/mrdrive/internal/config"
)

type pair struct {
	local, remote string
	folder        *Folder
}

func openPair(t *testing.T, exclude []string) pair {
	t.Helper()
	if err := Init(t.Context(), ""); err != nil {
		t.Fatalf("Init: %v", err)
	}
	base := t.TempDir()
	p := pair{local: filepath.Join(base, "local"), remote: filepath.Join(base, "remote")}
	paths := dsconfig.Paths{State: filepath.Join(base, "state")}
	for _, dir := range []string{p.local, p.remote} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := paths.EnsureState(); err != nil {
		t.Fatal(err)
	}
	cfg := dsconfig.Folder{Name: "test", Local: p.local, Remote: ":local:" + p.remote, Exclude: exclude}
	folder, err := Open(t.Context(), cfg, paths)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	p.folder = folder
	return p
}

func write(t *testing.T, path, content string, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestFirstSyncNeedsResync(t *testing.T) {
	p := openPair(t, nil)
	if _, err := p.folder.Sync(t.Context(), Options{}); !errors.Is(err, ErrNeedsResync) {
		t.Fatalf("Sync without listings = %v, want ErrNeedsResync", err)
	}
}

func TestTwoWaySync(t *testing.T) {
	p := openPair(t, []string{"*.tmp"})
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	write(t, filepath.Join(p.local, "a.txt"), "from local", past)
	write(t, filepath.Join(p.remote, "dir", "b.txt"), "from remote", past)

	if _, err := p.folder.Sync(t.Context(), Options{Resync: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}
	if got := read(t, filepath.Join(p.remote, "a.txt")); got != "from local" {
		t.Errorf("remote a.txt = %q", got)
	}
	if got := read(t, filepath.Join(p.local, "dir", "b.txt")); got != "from remote" {
		t.Errorf("local dir/b.txt = %q", got)
	}

	now := time.Now().Truncate(time.Second)
	write(t, filepath.Join(p.local, "a.txt"), "edited locally", now)
	write(t, filepath.Join(p.local, "skip.tmp"), "excluded", now)
	if err := os.Remove(filepath.Join(p.remote, "dir", "b.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.folder.Sync(t.Context(), Options{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := read(t, filepath.Join(p.remote, "a.txt")); got != "edited locally" {
		t.Errorf("remote a.txt = %q after a local edit", got)
	}
	if exists(filepath.Join(p.local, "dir", "b.txt")) {
		t.Error("local dir/b.txt survived a remote delete")
	}
	if exists(filepath.Join(p.remote, "skip.tmp")) {
		t.Error("excluded skip.tmp reached the remote")
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	p := openPair(t, nil)
	write(t, filepath.Join(p.local, "seed.txt"), "seed", time.Now().Add(-time.Hour))
	if _, err := p.folder.Sync(t.Context(), Options{Resync: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}
	write(t, filepath.Join(p.local, "new.txt"), "new", time.Now())
	if _, err := p.folder.Sync(t.Context(), Options{DryRun: true}); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if exists(filepath.Join(p.remote, "new.txt")) {
		t.Error("dry run copied new.txt to the remote")
	}
	if _, err := p.folder.Sync(t.Context(), Options{}); err != nil {
		t.Fatalf("sync after dry run: %v", err)
	}
	if !exists(filepath.Join(p.remote, "new.txt")) {
		t.Error("sync after dry run did not copy new.txt")
	}
}

func TestLocalRemoteHasNoChangeNotify(t *testing.T) {
	p := openPair(t, nil)
	if err := p.folder.WatchRemote(t.Context(), time.Second, func(string, bool) {}); !errors.Is(err, ErrNoChangeNotify) {
		t.Errorf("WatchRemote on a local remote = %v, want ErrNoChangeNotify", err)
	}
}

func TestRemotePath(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		cfg  dsconfig.Folder
		want string
	}{
		"skip docs":    {dsconfig.Folder{Remote: "gdrive:Docs/Work", SkipGoogleDocs: true}, "gdrive,skip_gdocs=true,skip_dangling_shortcuts=true:Docs/Work"},
		"root":         {dsconfig.Folder{Remote: "gdrive:", SkipGoogleDocs: true}, "gdrive,skip_gdocs=true,skip_dangling_shortcuts=true:"},
		"on the fly":   {dsconfig.Folder{Remote: ":drive:Docs", SkipGoogleDocs: true}, ":drive,skip_gdocs=true,skip_dangling_shortcuts=true:Docs"},
		"keep docs":    {dsconfig.Folder{Remote: "gdrive:Docs", SkipGoogleDocs: false}, "gdrive,skip_dangling_shortcuts=true:Docs"},
		"shared drive": {dsconfig.Folder{Remote: "work,team_drive=0AB:", SkipGoogleDocs: true}, "work,team_drive=0AB,skip_gdocs=true,skip_dangling_shortcuts=true:"},
		"own choice":   {dsconfig.Folder{Remote: "gdrive,skip_dangling_shortcuts=false:Docs", SkipGoogleDocs: false}, "gdrive,skip_dangling_shortcuts=false:Docs"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := remotePath(tc.cfg); got != tc.want {
				t.Errorf("remotePath = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWriteFilters(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "filters.txt")
	if err := writeFilters(path, []string{"*.tmp", ".git/**"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "- *.tmp\n- .git/**\n" {
		t.Errorf("filters = %q", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFilters(path, []string{"*.tmp", ".git/**"}); err != nil {
		t.Fatal(err)
	}
	again, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !again.ModTime().Equal(info.ModTime()) {
		t.Error("unchanged filters were rewritten")
	}
}

func TestExcludedAgreesWithBisync(t *testing.T) {
	p := openPair(t, []string{"*.swp", ".git/**", "build/"})
	mtime := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	files := []string{
		"a.txt",
		"notes/.a.txt.swp",
		".git/HEAD",
		".git/objects/ab/cd",
		"build/out.o",
		"deep/build/x.o",
		"src/main.go",
	}
	for _, rel := range files {
		write(t, filepath.Join(p.local, rel), rel, mtime)
	}
	if _, err := p.folder.Sync(t.Context(), Options{Resync: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}

	dirs := []string{"notes", ".git", ".git/objects", "build", "deep", "deep/build", "src"}
	for _, c := range []struct {
		paths []string
		dir   bool
	}{{files, false}, {dirs, true}} {
		for _, rel := range c.paths {
			synced := exists(filepath.Join(p.remote, rel))
			if excluded := p.folder.Excluded(t.Context(), rel, c.dir); excluded == synced {
				t.Errorf("Excluded(%q, dir=%v) = %v, but bisync synced it: %v", rel, c.dir, excluded, synced)
			}
		}
	}
}

func TestSyncReportsTransfers(t *testing.T) {
	p := openPair(t, nil)
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	write(t, filepath.Join(p.local, "keep.txt"), "keep", past)
	write(t, filepath.Join(p.local, "gone.txt"), "gone", past)
	if _, err := p.folder.Sync(t.Context(), Options{Resync: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}

	now := time.Now().Truncate(time.Second)
	write(t, filepath.Join(p.local, "up.txt"), "12345", now)
	write(t, filepath.Join(p.remote, "down.txt"), "1234567", now)
	if err := os.Remove(filepath.Join(p.local, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	res, err := p.folder.Sync(t.Context(), Options{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := Result{UploadedFiles: 1, UploadedBytes: 5, DownloadedFiles: 1, DownloadedBytes: 7, Deleted: 1}
	res.Duration = 0
	if res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}
	if !res.Changed() {
		t.Error("Changed = false for a sync that transferred files")
	}
	if got := res.String(); got != "1 up (5 B), 1 down (7 B), 1 deleted in 0s" {
		t.Errorf("String = %q", got)
	}

	res, err = p.folder.Sync(t.Context(), Options{})
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if res.Changed() {
		t.Errorf("second sync changed %+v, want nothing", res)
	}
	if groups := statsGroups(t); len(groups) != 0 {
		t.Errorf("stats groups after the syncs = %q, want none", groups)
	}
}

func statsGroups(t *testing.T) []string {
	t.Helper()
	out, err := rc.Calls.Get("core/group-list").Fn(t.Context(), rc.Params{})
	if err != nil {
		t.Fatal(err)
	}
	var groups []string
	for _, g := range out["groups"].([]string) {
		if strings.HasPrefix(g, "mrdrive-") {
			groups = append(groups, g)
		}
	}
	return groups
}

func TestFolderWithOnlyExcludedFilesSyncs(t *testing.T) {
	p := openPair(t, []string{"*.tmp"})
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	write(t, filepath.Join(p.local, "seed.txt"), "seed", past)
	write(t, filepath.Join(p.remote, "docs", "only.tmp"), "excluded", past)
	if _, err := p.folder.Sync(t.Context(), Options{Resync: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}
	for run := range 2 {
		if _, err := p.folder.Sync(t.Context(), Options{}); err != nil {
			t.Fatalf("sync %d: %v", run+1, err)
		}
	}
	if !exists(filepath.Join(p.remote, "docs", "only.tmp")) {
		t.Error("remote docs/only.tmp is gone")
	}
	if !exists(filepath.Join(p.local, "docs")) {
		t.Error("local docs directory is gone")
	}
}

func TestDeletedDirectoryReachesOtherSide(t *testing.T) {
	p := openPair(t, nil)
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		write(t, filepath.Join(p.local, name), name, past)
	}
	write(t, filepath.Join(p.local, "old", "deep", "x.txt"), "x", past)
	if _, err := p.folder.Sync(t.Context(), Options{Resync: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(p.local, "old")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.folder.Sync(t.Context(), Options{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if exists(filepath.Join(p.remote, "old")) {
		t.Error("remote old/ survived the local delete")
	}
}
