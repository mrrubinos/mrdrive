package daemon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/rclone/rclone/backend/drive"
	_ "github.com/rclone/rclone/backend/local"
	rcloneconfig "github.com/rclone/rclone/fs/config"

	"github.com/mrrubinos/mrdrive/internal/config"
	"github.com/mrrubinos/mrdrive/internal/control"
	"github.com/mrrubinos/mrdrive/internal/engine"
	"github.com/mrrubinos/mrdrive/internal/status"
)

const waitTimeout = 20 * time.Second

var discard = slog.New(slog.DiscardHandler)

// syncBuffer is a log destination that the daemon writes while the test reads.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func folderState(path, name string) status.State {
	snap, err := status.Read(path)
	if err != nil {
		return status.Starting
	}
	for _, f := range snap.Folders {
		if f.Name == name {
			return f.State
		}
	}
	return status.Starting
}

type fixture struct {
	local, remote string
	paths         config.Paths
	cfg           config.Config
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	base := t.TempDir()
	local := filepath.Join(base, "local")
	remote := filepath.Join(base, "remote")
	for _, dir := range []string{local, remote} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	runtimeDir, err := os.MkdirTemp("", "ds")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(runtimeDir); err != nil {
			t.Error(err)
		}
	})
	paths := config.Paths{State: filepath.Join(base, "state"), Socket: filepath.Join(runtimeDir, "s.sock")}
	folder := config.Folder{Name: "test", Local: local, Remote: ":local:" + remote}
	cfg := config.Config{
		RcloneConfig:     "",
		PollInterval:     time.Hour,
		Debounce:         200 * time.Millisecond,
		FullSyncInterval: time.Hour,
		RetryDelay:       time.Hour,
		Folders:          []config.Folder{folder},
	}

	if err := os.WriteFile(filepath.Join(local, "seed.txt"), []byte("seed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := paths.EnsureState(); err != nil {
		t.Fatal(err)
	}
	if err := engine.Init(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	f, err := engine.Open(t.Context(), folder, paths)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Sync(t.Context(), engine.Options{Resync: true}); err != nil {
		t.Fatalf("resync: %v", err)
	}
	return fixture{local: local, remote: remote, paths: paths, cfg: cfg}
}

func (fx fixture) start(t *testing.T) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, fx.cfg, fx.paths, discard) }()
	stop = sync.OnceValue(func() error {
		cancel()
		return <-done
	})
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("Run = %v, want nil after cancel", err)
		}
	})
	eventually(t, "the first sync", func() bool { return folderState(fx.paths.StatusFile(), "test") == status.Idle })
	return stop
}

func TestWatchModeSyncsLocalChangesAndTriggers(t *testing.T) {
	fx := newFixture(t)
	fx.start(t)

	if err := os.WriteFile(filepath.Join(fx.local, "new.txt"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a local change to reach the remote", func() bool {
		_, err := os.Stat(filepath.Join(fx.remote, "new.txt"))
		return err == nil
	})

	if err := os.WriteFile(filepath.Join(fx.remote, "from-remote.txt"), []byte("r"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := control.Trigger(t.Context(), fx.paths.Socket, []string{"test"}); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	eventually(t, "a triggered sync to bring the remote change", func() bool {
		_, err := os.Stat(filepath.Join(fx.local, "from-remote.txt"))
		return err == nil
	})

	if err := control.Trigger(t.Context(), fx.paths.Socket, []string{"missing"}); err == nil {
		t.Error("Trigger of an unknown folder succeeded, want an error")
	}
}

func TestSecondDaemonKeepsStatusOfFirst(t *testing.T) {
	fx := newFixture(t)
	fx.start(t)

	if err := Run(t.Context(), fx.cfg, fx.paths, discard); !errors.Is(err, control.ErrAlreadyRunning) {
		t.Fatalf("second Run = %v, want ErrAlreadyRunning", err)
	}
	if got := folderState(fx.paths.StatusFile(), "test"); got != status.Idle {
		t.Errorf("state after a second Run = %v, want idle", got)
	}
}

func TestCleanExitWritesStopped(t *testing.T) {
	fx := newFixture(t)
	stop := fx.start(t)

	if err := stop(); err != nil {
		t.Fatalf("Run = %v, want nil after cancel", err)
	}
	if got := folderState(fx.paths.StatusFile(), "test"); got != status.Stopped {
		t.Errorf("state after a clean exit = %v, want stopped", got)
	}
}

func TestStatusDescribesFolder(t *testing.T) {
	fx := newFixture(t)
	fx.start(t)

	snap, err := status.Read(fx.paths.StatusFile())
	if err != nil {
		t.Fatal(err)
	}
	f := snap.Folders[0]
	if f.Local != fx.local || f.Remote != ":local:"+fx.remote {
		t.Errorf("paths = %q, %q, want %q, %q", f.Local, f.Remote, fx.local, ":local:"+fx.remote)
	}
	if f.Files != 1 || f.Size != int64(len("seed")) {
		t.Errorf("inventory = %d files, %d bytes, want 1 file, %d bytes", f.Files, f.Size, len("seed"))
	}
}

func TestStatusRecordsLastChange(t *testing.T) {
	fx := newFixture(t)
	fx.start(t)

	if err := os.WriteFile(filepath.Join(fx.local, "new.txt"), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	var change *status.Change
	eventually(t, "a recorded change", func() bool {
		snap, err := status.Read(fx.paths.StatusFile())
		if err != nil {
			return false
		}
		change = snap.Folders[0].LastChange
		return change != nil
	})
	if change.UploadedFiles != 1 || change.UploadedBytes != 5 || change.DownloadedFiles != 0 || change.At.IsZero() {
		t.Errorf("last change = %+v, want one upload of 5 bytes", change)
	}
}

func TestStatusShowsSchedule(t *testing.T) {
	fx := newFixture(t)
	before := time.Now()
	fx.start(t)

	var f status.Folder
	eventually(t, "a planned full sync", func() bool {
		snap, err := status.Read(fx.paths.StatusFile())
		if err != nil {
			return false
		}
		f = snap.Folders[0]
		return !f.FullSyncAt.IsZero()
	})
	if f.FullSyncAt.Before(before.Add(fx.cfg.FullSyncInterval)) || !f.RetryAt.IsZero() || !f.PendingSince.IsZero() {
		t.Errorf("schedule = pending %v, retry %v, full %v, want only a full sync after %v",
			f.PendingSince, f.RetryAt, f.FullSyncAt, before.Add(fx.cfg.FullSyncInterval))
	}
}

func TestStatusShowsSpace(t *testing.T) {
	fx := newFixture(t)
	fx.start(t)

	var f status.Folder
	eventually(t, "space in the status", func() bool {
		snap, err := status.Read(fx.paths.StatusFile())
		if err != nil {
			return false
		}
		f = snap.Folders[0]
		return f.LocalTotal > 0 && f.RemoteTotal > 0
	})
	if f.LocalFree <= 0 || f.LocalFree > f.LocalTotal || f.RemoteUsed <= 0 {
		t.Errorf("space = local %d free of %d, remote %d used of %d", f.LocalFree, f.LocalTotal, f.RemoteUsed, f.RemoteTotal)
	}
}

func TestRejectedLoginNeedsAuthWithoutRetry(t *testing.T) {
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		if _, err := w.Write([]byte(`{"error":"invalid_grant"}`)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(tokens.Close)
	if err := engine.Init(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"type":          "drive",
		"client_id":     "id",
		"client_secret": "secret",
		"token":         `{"access_token":"old","token_type":"Bearer","refresh_token":"refresh","expiry":"2000-01-01T00:00:00Z"}`,
		"token_url":     tokens.URL,
	} {
		rcloneconfig.FileSetValue("expired", k, v)
	}
	t.Cleanup(func() { rcloneconfig.Data().DeleteSection("expired") })

	fx := newFixture(t)
	fx.cfg.RetryDelay = time.Millisecond
	fx.cfg.Folders[0].Remote = "expired:"
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	var journal syncBuffer
	go func() { done <- Run(ctx, fx.cfg, fx.paths, slog.New(slog.NewTextHandler(&journal, nil))) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run = %v, want nil after cancel", err)
		}
	})

	var f status.Folder
	eventually(t, "the needs-auth state", func() bool {
		snap, err := status.Read(fx.paths.StatusFile())
		if err != nil {
			return false
		}
		f = snap.Folders[0]
		return f.State == status.NeedsAuth && !f.FullSyncAt.IsZero()
	})
	if !f.RetryAt.IsZero() {
		t.Errorf("retry planned at %v, want none", f.RetryAt)
	}
	if !strings.Contains(f.Message, "mrdrived rclone config reconnect expired:") {
		t.Errorf("message = %q, want the reconnect command", f.Message)
	}
	if log := journal.String(); !strings.Contains(log, "msg=needs-auth folder=test err=") || !strings.Contains(log, "reconnect expired:") {
		t.Errorf("log = %q, want the folder and the error", log)
	}
}
