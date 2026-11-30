// Package daemon runs watch mode: every configured folder syncs on local
// and remote changes, on a periodic full sync, and on request through the
// control socket.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/rclone/rclone/lib/atexit"

	"github.com/mrrubinos/mrdrive/internal/config"
	"github.com/mrrubinos/mrdrive/internal/control"
	"github.com/mrrubinos/mrdrive/internal/engine"
	"github.com/mrrubinos/mrdrive/internal/schedule"
	"github.com/mrrubinos/mrdrive/internal/status"
	"github.com/mrrubinos/mrdrive/internal/watch"
)

// Run syncs the folders of cfg until ctx is done. On exit, every folder moves
// to [status.Stopped]. It returns an error only when the daemon cannot start,
// the control socket fails, or the final status write fails. It logs to log,
// because rclone takes over the default logger of slog.
func Run(ctx context.Context, cfg config.Config, paths config.Paths, log *slog.Logger) error {
	if err := paths.EnsureState(); err != nil {
		return err
	}
	if err := engine.Init(ctx, cfg.RcloneConfig); err != nil {
		return err
	}
	names := make([]string, len(cfg.Folders))
	for i, f := range cfg.Folders {
		names[i] = string(f.Name)
	}
	server, err := control.Listen(paths.Socket)
	if err != nil {
		return err
	}
	store, err := status.NewStore(paths.StatusFile(), names, time.Now)
	if err != nil {
		return errors.Join(err, server.Close())
	}
	for _, f := range cfg.Folders {
		if err := store.Update(string(f.Name), func(sf *status.Folder) { sf.Local, sf.Remote = f.Local, f.Remote }); err != nil {
			return errors.Join(err, server.Close())
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var syncMu sync.Mutex
	var wg sync.WaitGroup
	triggers := make(map[config.FolderName]*schedule.Triggers, len(cfg.Folders))
	for _, f := range cfg.Folders {
		r := &runner{
			cfg:      f,
			paths:    paths,
			poll:     cfg.PollInterval,
			store:    store,
			syncMu:   &syncMu,
			triggers: schedule.NewTriggers(),
			wg:       &wg,
			log:      log.With("folder", f.Name),
		}
		triggers[f.Name] = r.triggers
		loop := schedule.Loop{
			Debounce:         cfg.Debounce,
			FullSyncInterval: cfg.FullSyncInterval,
			RetryDelay:       cfg.RetryDelay,
			Sync:             r.sync,
			Retryable:        retryable,
			Planned:          r.recordPlan,
		}
		wg.Go(func() { r.ended(loop.Run(ctx, r.triggers)) })
	}

	// rclone exits the process from its own SIGTERM handler once bisync has run.
	cleanup := atexit.Register(func() {
		if err := errors.Join(store.Stop(), server.Remove()); err != nil {
			log.Error("exit", "err", err)
		}
	})
	defer atexit.Unregister(cleanup)

	serveErr := server.Serve(ctx, func(requested []string) error {
		return requestSync(triggers, requested)
	})
	cancel()
	wg.Wait()
	stopErr := store.Stop()
	if errors.Is(serveErr, context.Canceled) {
		return stopErr
	}
	return errors.Join(fmt.Errorf("control socket: %w", serveErr), stopErr)
}

// retryable reports whether a failed sync retries after the retry delay. A
// rejected login and missing listings need the user, and retries only
// repeat the error.
func retryable(err error) bool {
	return !errors.Is(err, engine.ErrNeedsResync) && !errors.Is(err, engine.ErrNeedsAuth)
}

func failure(err error) status.State {
	switch {
	case errors.Is(err, engine.ErrNeedsAuth):
		return status.NeedsAuth
	case errors.Is(err, engine.ErrNeedsResync):
		return status.NeedsResync
	default:
		return status.Failed
	}
}

func requestSync(triggers map[config.FolderName]*schedule.Triggers, requested []string) error {
	if len(requested) == 0 {
		for _, t := range triggers {
			t.Now()
		}
		return nil
	}
	selected := make([]*schedule.Triggers, 0, len(requested))
	for _, name := range requested {
		t, ok := triggers[config.FolderName(name)]
		if !ok {
			return fmt.Errorf("unknown folder %q", name)
		}
		selected = append(selected, t)
	}
	for _, t := range selected {
		t.Now()
	}
	return nil
}

type runner struct {
	cfg      config.Folder
	paths    config.Paths
	poll     time.Duration
	store    *status.Store
	syncMu   *sync.Mutex
	triggers *schedule.Triggers
	wg       *sync.WaitGroup
	log      *slog.Logger
	folder   *engine.Folder
	remote   changedPaths
	// synced tells whether the last sync succeeded.
	synced bool
	// remoteSpaceAt is the time of the last quota request to the remote.
	remoteSpaceAt time.Time
}

// remoteSpaceInterval limits the quota requests, which cost one API call.
const remoteSpaceInterval = 10 * time.Minute

func (r *runner) sync(ctx context.Context, cause schedule.Cause) error {
	if r.folder == nil {
		folder, err := engine.Open(ctx, r.cfg, r.paths)
		if err != nil {
			r.set(failure(err), err)
			return err
		}
		r.folder = folder
		r.startWatchers(ctx)
	}

	r.syncMu.Lock()
	defer r.syncMu.Unlock()
	paths, complete := r.remote.take()
	if cause == schedule.RemoteOnly && complete && r.synced && r.remoteUnchanged(ctx, paths) {
		return schedule.ErrSkipped
	}
	r.set(status.Syncing, nil)
	started := time.Now()
	// Cancelling bisync midway forces a resync; rclone handles SIGTERM itself.
	res, err := r.folder.Sync(context.WithoutCancel(ctx), engine.Options{Progress: r.recordProgress})
	if res.Changed() {
		r.recordChange(res)
	}
	r.synced = err == nil
	if err != nil {
		r.set(failure(err), err)
	} else {
		r.log.Info("synced", "duration", time.Since(started).Round(time.Millisecond))
		r.recordInventory()
		r.set(status.Idle, nil)
	}
	r.recordSpace(ctx)
	return err
}

func (r *runner) startWatchers(ctx context.Context) {
	w, err := watch.New(r.cfg.Local, func(rel string, dir bool) bool { return r.folder.Excluded(ctx, rel, dir) })
	if err != nil {
		r.log.Warn("local changes are picked up by the full sync only", "err", err)
	} else {
		r.wg.Go(func() { r.watcherEnded("local", w.Run(ctx, r.triggers.Changed)) })
	}
	r.wg.Go(func() { r.watcherEnded("remote", r.folder.WatchRemote(ctx, r.poll, r.remoteChanged(ctx))) })
}

func (r *runner) watcherEnded(side string, err error) {
	switch {
	case errors.Is(err, context.Canceled):
	case errors.Is(err, engine.ErrNoChangeNotify), errors.Is(err, watch.ErrRootGone):
		r.log.Warn(side+" changes are picked up by the full sync only", "err", err)
	default:
		r.log.Error(side+" watcher stopped", "err", err)
	}
}

func (r *runner) ended(err error) {
	if !errors.Is(err, context.Canceled) {
		r.log.Error("sync loop stopped", "err", err)
	}
}

func (r *runner) recordChange(res engine.Result) {
	change := &status.Change{
		At:              time.Now(),
		Seconds:         res.Duration.Seconds(),
		UploadedFiles:   res.UploadedFiles,
		UploadedBytes:   res.UploadedBytes,
		DownloadedFiles: res.DownloadedFiles,
		DownloadedBytes: res.DownloadedBytes,
		Deleted:         res.Deleted,
	}
	r.update(func(f *status.Folder) { f.LastChange = change })
}

func (r *runner) recordProgress(p engine.Progress) {
	progress := &status.Progress{Bytes: p.Bytes, TotalBytes: p.TotalBytes, Speed: p.Speed, Transferring: p.Transferring}
	r.update(func(f *status.Folder) {
		if f.State == status.Syncing {
			f.Progress = progress
		}
	})
}

func (r *runner) recordSpace(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	local, localErr := r.folder.LocalSpace(ctx)
	if localErr != nil {
		r.log.Warn("read local space", "err", localErr)
	}
	var remote engine.Usage
	remoteRead := false
	if time.Since(r.remoteSpaceAt) >= remoteSpaceInterval {
		r.remoteSpaceAt = time.Now()
		var err error
		if remote, err = r.folder.RemoteSpace(ctx); err != nil {
			r.log.Warn("read remote space", "err", err)
		} else {
			remoteRead = true
		}
	}
	r.update(func(f *status.Folder) {
		if localErr == nil {
			f.LocalFree, f.LocalTotal = local.Free, local.Total
		}
		if remoteRead {
			f.RemoteUsed, f.RemoteTotal = remote.Used, remote.Total
		}
	})
}

func (r *runner) recordPlan(p schedule.Plan) {
	r.update(func(f *status.Folder) {
		f.PendingSince, f.RetryAt, f.FullSyncAt = p.PendingSince, p.RetryAt, p.FullSyncAt
	})
}

func (r *runner) recordInventory() {
	inv, err := r.folder.Inventory()
	if err != nil {
		r.log.Warn("read inventory", "err", err)
		return
	}
	r.update(func(f *status.Folder) { f.Files, f.Size, f.Conflicts = inv.Files, inv.Bytes, inv.Conflicts })
}

func (r *runner) update(change func(*status.Folder)) {
	switch err := r.store.Update(string(r.cfg.Name), change); {
	case err == nil, errors.Is(err, status.ErrStopped):
	default:
		r.log.Error("write status", "err", err)
	}
}

func (r *runner) set(state status.State, cause error) {
	message := ""
	if cause != nil {
		message = cause.Error()
		r.log.Warn(state.String(), "err", cause)
	}
	switch err := r.store.Set(string(r.cfg.Name), state, message); {
	case err == nil, errors.Is(err, status.ErrStopped):
	default:
		r.log.Error("write status", "err", err)
	}
}

// remoteChanged returns the callback for remote change notifications. It
// drops excluded paths and keeps the others for [runner.remoteUnchanged].
func (r *runner) remoteChanged(ctx context.Context) func(path string, dir bool) {
	return func(path string, dir bool) {
		if r.folder.Excluded(ctx, path, dir) {
			return
		}
		r.remote.add(path)
		r.triggers.RemoteChanged()
	}
}

// remoteUnchanged reports whether the remote changes in paths are the ones
// that the last sync made. A failed check counts as a change, so that the
// sync runs.
func (r *runner) remoteUnchanged(ctx context.Context, paths []string) bool {
	same, err := r.folder.RemoteUnchanged(ctx, paths)
	if err != nil {
		r.log.Warn("check remote changes", "err", err)
		return false
	}
	if same {
		r.log.Info("skipped, the remote changes are synced", "paths", len(paths))
	}
	return same
}

// maxChangedPaths limits the paths that [runner.remoteUnchanged] checks. More
// changes than this sync without a check.
const maxChangedPaths = 50

// changedPaths collects the paths of remote change notifications between two
// syncs. The zero value is empty.
type changedPaths struct {
	mu       sync.Mutex
	paths    map[string]bool
	overflow bool
}

func (c *changedPaths) add(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.overflow || c.paths[path] {
		return
	}
	if len(c.paths) == maxChangedPaths {
		c.overflow = true
		c.paths = nil
		return
	}
	if c.paths == nil {
		c.paths = make(map[string]bool)
	}
	c.paths[path] = true
}

// take empties the set and returns its paths. complete is false when more
// than maxChangedPaths paths arrived.
func (c *changedPaths) take() (paths []string, complete bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	paths = slices.Collect(maps.Keys(c.paths))
	complete = !c.overflow
	c.paths, c.overflow = nil, false
	return paths, complete
}
