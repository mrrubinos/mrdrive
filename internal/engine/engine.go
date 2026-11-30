// Package engine runs rclone bisync between a local directory and a Google
// Drive path, and subscribes to change notifications from Drive.
package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rclone/rclone/cmd/bisync"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/config"
	"github.com/rclone/rclone/fs/config/configfile"
	"github.com/rclone/rclone/fs/filter"
	"github.com/rclone/rclone/fs/log"
	"github.com/rclone/rclone/fs/rc"

	dsconfig "github.com/mrrubinos/mrdrive/internal/config"
)

// ErrNeedsResync is returned by [Folder.Sync] when bisync has no usable
// listings for the folder. Only a run with [Options.Resync] recovers.
var ErrNeedsResync = errors.New("no prior bisync listings, run mrdrived sync -resync")

// ErrNoChangeNotify is returned by [Folder.WatchRemote] when the remote
// backend cannot report changes.
var ErrNoChangeNotify = errors.New("remote does not support change notification")

var initOnce sync.Once

// Init configures rclone to read rcloneConfig. Call it once before
// [Open].
func Init(ctx context.Context, rcloneConfig string) error {
	var err error
	initOnce.Do(func() {
		if err = config.SetConfigPath(rcloneConfig); err != nil {
			err = fmt.Errorf("set rclone config path: %w", err)
			return
		}
		log.InitLogging()
		configfile.Install()
		accounting.Start(ctx)
	})
	return err
}

// Options changes one sync run.
type Options struct {
	Resync bool
	DryRun bool
	// Progress, when set, is called every second while bisync runs.
	Progress func(Progress)
}

// Folder is an opened pair of local and remote file systems. Create it with
// [Open].
type Folder struct {
	cfg         dsconfig.Folder
	local       fs.Fs
	remote      fs.Fs
	workdir     string
	filtersFile string
	filter      *filter.Filter
}

// Open connects to both sides of cfg and writes its filters file. It needs
// the network, because the Drive backend resolves the remote path.
func Open(ctx context.Context, cfg dsconfig.Folder, paths dsconfig.Paths) (*Folder, error) {
	info, err := os.Stat(cfg.Local)
	if err != nil {
		return nil, fmt.Errorf("open local %s: %w", cfg.Local, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("open local %s: not a directory", cfg.Local)
	}
	local, err := fs.NewFs(ctx, cfg.Local)
	if err != nil {
		return nil, fmt.Errorf("open local %s: %w", cfg.Local, err)
	}
	remote, err := fs.NewFs(ctx, remotePath(cfg))
	if err != nil {
		if needsAuth(err) {
			return nil, fmt.Errorf("open remote %s: %w", cfg.Remote, authError(cfg.Remote, err))
		}
		return nil, fmt.Errorf("open remote %s: %w", cfg.Remote, err)
	}
	f := &Folder{
		cfg:         cfg,
		local:       local,
		remote:      remote,
		workdir:     paths.Workdir(cfg.Name),
		filtersFile: paths.FiltersFile(cfg.Name),
	}
	if err := writeFilters(f.filtersFile, cfg.Exclude); err != nil {
		return nil, err
	}
	if f.filter, err = newFilter(ctx, f.filtersFile); err != nil {
		return nil, err
	}
	return f, nil
}

func newFilter(ctx context.Context, filtersFile string) (*filter.Filter, error) {
	opt := filter.GetConfig(ctx).Opt
	opt.FilterFrom = append([]string{filtersFile}, opt.FilterFrom...)
	fi, err := filter.NewFilter(&opt)
	if err != nil {
		return nil, fmt.Errorf("read filters: %w", err)
	}
	return fi, nil
}

// Excluded reports whether bisync skips rel, a slash-separated path relative
// to the local directory. dir tells whether rel is a directory. A path below
// an excluded directory is excluded too. A failed check counts as not
// excluded, so that the change still syncs.
func (f *Folder) Excluded(ctx context.Context, rel string, dir bool) bool {
	parent := rel
	if !dir {
		if !f.filter.IncludeRemote(rel) {
			return true
		}
		parent = path.Dir(rel)
	}
	includeDir := f.filter.IncludeDirectory(ctx, f.local)
	for d := parent; d != "." && d != "/"; d = path.Dir(d) {
		include, err := includeDir(d)
		if err != nil {
			return false
		}
		if !include {
			return true
		}
	}
	return false
}

// remotePath adds the Drive options that mrdrive needs to the remote of
// cfg. Dangling shortcuts point to files that the account cannot read, and
// one of them aborts a whole bisync run, so they are skipped unless the
// remote sets skip_dangling_shortcuts itself.
func remotePath(cfg dsconfig.Folder) string {
	prefix, name, path, _ := dsconfig.SplitRemote(cfg.Remote)
	var opts []string
	if cfg.SkipGoogleDocs {
		opts = append(opts, "skip_gdocs=true")
	}
	if !strings.Contains(name, "skip_dangling_shortcuts") {
		opts = append(opts, "skip_dangling_shortcuts=true")
	}
	if len(opts) == 0 {
		return cfg.Remote
	}
	return prefix + name + "," + strings.Join(opts, ",") + ":" + path
}

func writeFilters(path string, exclude []string) error {
	var b bytes.Buffer
	for _, pattern := range exclude {
		fmt.Fprintf(&b, "- %s\n", pattern)
	}
	current, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(current, b.Bytes()):
		return nil
	case err == nil, errors.Is(err, os.ErrNotExist):
	default:
		return fmt.Errorf("read filters: %w", err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		return fmt.Errorf("write filters: %w", err)
	}
	return nil
}

// Result counts what one sync changed.
type Result struct {
	Duration        time.Duration
	UploadedFiles   int
	UploadedBytes   int64
	DownloadedFiles int
	DownloadedBytes int64
	Deleted         int
}

// String describes the result on one line, for example
// "3 up (1.205 KiB), 0 down (0 B), 1 deleted in 2s".
func (r Result) String() string {
	return fmt.Sprintf("%d up (%s), %d down (%s), %d deleted in %s",
		r.UploadedFiles, fs.SizeSuffix(r.UploadedBytes).ByteUnit(),
		r.DownloadedFiles, fs.SizeSuffix(r.DownloadedBytes).ByteUnit(),
		r.Deleted, r.Duration.Round(time.Millisecond))
}

// Changed reports whether the sync transferred or deleted a file.
func (r Result) Changed() bool {
	return r.UploadedFiles+r.DownloadedFiles+r.Deleted > 0
}

var syncCount atomic.Int64

// Sync runs one bisync and reports what it changed, also when it fails.
// Cancelling ctx stops it at once, and bisync then needs a resync, so callers
// pass a context that outlives shutdown. rclone stops a running bisync
// gracefully on SIGINT and SIGTERM by itself.
func (f *Folder) Sync(ctx context.Context, o Options) (Result, error) {
	if !o.Resync {
		has, err := f.hasListings()
		if err != nil {
			return Result{}, err
		}
		if !has {
			return Result{}, ErrNeedsResync
		}
	}
	group := fmt.Sprintf("mrdrive-%s-%d", f.cfg.Name, syncCount.Add(1))
	ctx = accounting.WithStatsGroup(ctx, group)
	defer deleteStats(ctx, group)
	if o.Progress != nil {
		stop := make(chan struct{})
		var reporter sync.WaitGroup
		reporter.Go(func() { reportProgress(accounting.StatsGroup(ctx, group), o.Progress, stop) })
		defer func() {
			close(stop)
			reporter.Wait()
		}()
	}
	if o.DryRun {
		var ci *fs.ConfigInfo
		ctx, ci = fs.AddConfig(ctx)
		ci.DryRun = true
	}
	opt := &bisync.Options{
		Resync:             o.Resync,
		Workdir:            f.workdir,
		FiltersFile:        f.filtersFile,
		CreateEmptySrcDirs: true,
		Resilient:          true,
		Recover:            true,
		MaxLock:            fs.Duration(2 * time.Minute),
		ConflictResolve:    bisync.PreferNewer,
	}
	started := time.Now()
	err := bisync.Bisync(ctx, f.local, f.remote, opt)
	res := f.result(accounting.StatsGroup(ctx, group), time.Since(started))
	if err == nil {
		return res, nil
	}
	if authErr := f.checkAuth(ctx); authErr != nil {
		return res, fmt.Errorf("bisync %s: %w", f.cfg.Name, authErr)
	}
	if !o.DryRun {
		if has, listErr := f.hasListings(); listErr == nil && !has {
			return res, fmt.Errorf("%w: %w", ErrNeedsResync, err)
		}
	}
	return res, fmt.Errorf("bisync %s: %w", f.cfg.Name, err)
}

func (f *Folder) result(stats *accounting.StatsInfo, d time.Duration) Result {
	local, remote := fs.ConfigString(f.local), fs.ConfigString(f.remote)
	res := Result{Duration: d, Deleted: int(stats.GetDeletes())}
	for _, t := range stats.Transferred() {
		if t.Checked || t.Error != nil {
			continue
		}
		switch t.DstFs {
		case remote:
			res.UploadedFiles++
			res.UploadedBytes += t.Bytes
		case local:
			res.DownloadedFiles++
			res.DownloadedBytes += t.Bytes
		}
	}
	return res
}

func deleteStats(ctx context.Context, group string) {
	call := rc.Calls.Get("core/stats-delete")
	if call == nil {
		fs.Errorf(nil, "mrdrive: rclone has no core/stats-delete, stats group %s stays in memory", group)
		return
	}
	if _, err := call.Fn(ctx, rc.Params{"group": group}); err != nil {
		fs.Errorf(nil, "mrdrive: delete stats group %s: %v", group, err)
	}
}

func (f *Folder) hasListings() (bool, error) {
	matches, err := filepath.Glob(filepath.Join(f.workdir, "*.path1.lst"))
	if err != nil {
		return false, fmt.Errorf("find listings: %w", err)
	}
	return len(matches) > 0, nil
}

// WatchRemote polls Drive for changes every interval and calls changed with
// the path of each changed item, relative to the remote, until ctx is done.
// Changes that bisync itself makes are reported too.
// [Folder.RemoteUnchanged] tells them apart.
func (f *Folder) WatchRemote(ctx context.Context, interval time.Duration, changed func(path string, dir bool)) error {
	notify := f.remote.Features().ChangeNotify
	if notify == nil {
		return fmt.Errorf("watch %s: %w", f.cfg.Remote, ErrNoChangeNotify)
	}
	intervals := make(chan time.Duration, 1)
	intervals <- interval
	notify(ctx, func(p string, t fs.EntryType) { changed(p, t == fs.EntryDirectory) }, intervals)
	<-ctx.Done()
	close(intervals)
	return ctx.Err()
}
