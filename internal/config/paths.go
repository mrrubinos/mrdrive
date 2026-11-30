package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Paths are the files and directories mrdrive uses, resolved from the XDG
// base directories.
type Paths struct {
	Config       string
	RcloneConfig string
	State        string
	Socket       string
}

// StatusFile is the JSON file that holds the state of every folder.
func (p Paths) StatusFile() string {
	return filepath.Join(p.State, "status.json")
}

// Workdir is the bisync working directory of one folder.
func (p Paths) Workdir(name FolderName) string {
	return filepath.Join(p.State, "bisync", string(name))
}

// FiltersFile is the rclone filters file generated for one folder.
func (p Paths) FiltersFile(name FolderName) string {
	return filepath.Join(p.State, "filters", string(name)+".txt")
}

// DefaultPaths resolves [Paths] from getenv, which is [os.Getenv] outside
// tests.
func DefaultPaths(getenv func(string) string) (Paths, error) {
	home := getenv("HOME")
	configHome := xdgDir(getenv, "XDG_CONFIG_HOME", home, ".config")
	stateHome := xdgDir(getenv, "XDG_STATE_HOME", home, filepath.Join(".local", "state"))
	if configHome == "" || stateHome == "" {
		return Paths{}, errors.New("neither HOME nor the XDG base directories are set")
	}
	runtime := getenv("XDG_RUNTIME_DIR")
	if runtime == "" {
		runtime = filepath.Join(stateHome, "mrdrive")
	}
	return Paths{
		Config:       filepath.Join(configHome, "mrdrive", "config.json"),
		RcloneConfig: filepath.Join(configHome, "mrdrive", "rclone.conf"),
		State:        filepath.Join(stateHome, "mrdrive"),
		Socket:       filepath.Join(runtime, "mrdrive.sock"),
	}, nil
}

// EnsureState creates the state directories with owner-only permissions.
func (p Paths) EnsureState() error {
	for _, dir := range []string{p.State, filepath.Join(p.State, "bisync"), filepath.Join(p.State, "filters")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create state directory: %w", err)
		}
	}
	return nil
}

func xdgDir(getenv func(string) string, variable, home, fallback string) string {
	if dir := getenv(variable); filepath.IsAbs(dir) {
		return dir
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, fallback)
}
