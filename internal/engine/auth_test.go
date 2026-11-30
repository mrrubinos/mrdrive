package engine

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/rclone/rclone/backend/drive"
	"github.com/rclone/rclone/fs/config"

	dsconfig "github.com/mrrubinos/mrdrive/internal/config"
)

const expiredToken = `{"access_token":"old","token_type":"Bearer","refresh_token":"refresh","expiry":"2000-01-01T00:00:00Z"}`

func rejectingTokenServer(t *testing.T, code string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		if _, err := w.Write([]byte(`{"error":"` + code + `"}`)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func driveRemote(t *testing.T, name, tokenURL string, extra map[string]string) {
	t.Helper()
	values := map[string]string{
		"type":          "drive",
		"client_id":     "id",
		"client_secret": "secret",
		"scope":         "drive",
		"token":         expiredToken,
		"token_url":     tokenURL,
	}
	for k, v := range extra {
		values[k] = v
	}
	for k, v := range values {
		config.FileSetValue(name, k, v)
	}
	t.Cleanup(func() { config.Data().DeleteSection(name) })
}

func driveFolder(t *testing.T, remote string) (dsconfig.Folder, dsconfig.Paths) {
	t.Helper()
	if err := Init(t.Context(), ""); err != nil {
		t.Fatalf("Init: %v", err)
	}
	base := t.TempDir()
	paths := dsconfig.Paths{State: filepath.Join(base, "state")}
	if err := paths.EnsureState(); err != nil {
		t.Fatal(err)
	}
	return dsconfig.Folder{Name: "drive", Local: base, Remote: remote}, paths
}

func TestOpenRejectedLoginNeedsAuth(t *testing.T) {
	for _, code := range []string{"invalid_grant", "invalid_client"} {
		t.Run(code, func(t *testing.T) {
			cfg, paths := driveFolder(t, "rejected:")
			driveRemote(t, "rejected", rejectingTokenServer(t, code), nil)
			_, err := Open(t.Context(), cfg, paths)
			if !errors.Is(err, ErrNeedsAuth) {
				t.Fatalf("Open = %v, want ErrNeedsAuth", err)
			}
			if !strings.Contains(err.Error(), `mrdrived rclone config reconnect rejected:`) {
				t.Errorf("Open = %q, want the reconnect command", err)
			}
		})
	}
}

func TestSyncRejectedLoginNeedsAuth(t *testing.T) {
	cfg, paths := driveFolder(t, "revoked:")
	driveRemote(t, "revoked", rejectingTokenServer(t, "invalid_grant"), map[string]string{"root_folder_id": "root-id"})
	folder, err := Open(t.Context(), cfg, paths)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := os.MkdirAll(paths.Workdir(cfg.Name), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, side := range []string{"path1", "path2"} {
		if err := os.WriteFile(filepath.Join(paths.Workdir(cfg.Name), "listing."+side+".lst"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := folder.Sync(t.Context(), Options{}); !errors.Is(err, ErrNeedsAuth) {
		t.Fatalf("Sync = %v, want ErrNeedsAuth", err)
	}
}

func TestUnreachableTokenServerIsNotAuth(t *testing.T) {
	if needsAuth(errors.New(`couldn't fetch token: Post "http://127.0.0.1:1": dial tcp 127.0.0.1:1: connect: connection refused`)) {
		t.Error("a network failure counts as a rejected login")
	}
}
