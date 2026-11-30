// Package config parses the mrdrive configuration file and resolves the
// directories that mrdrive reads and writes.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Default values for the optional settings.
const (
	DefaultPollInterval     = time.Minute
	DefaultDebounce         = 5 * time.Second
	DefaultFullSyncInterval = 30 * time.Minute
	DefaultRetryDelay       = time.Minute
)

// FolderName identifies one synced folder in commands, the status file and
// the bisync working directory.
type FolderName string

// Folder is one local directory kept in two-way sync with one remote path.
type Folder struct {
	Name           FolderName
	Local          string
	Remote         string
	Exclude        []string
	SkipGoogleDocs bool
}

// Config is a parsed and checked configuration. Build it with [Parse] or
// [Load].
type Config struct {
	RcloneConfig     string
	PollInterval     time.Duration
	Debounce         time.Duration
	FullSyncInterval time.Duration
	RetryDelay       time.Duration
	Folders          []Folder
}

// Folder returns the folder called name.
func (c Config) Folder(name FolderName) (Folder, bool) {
	for _, f := range c.Folders {
		if f.Name == name {
			return f, true
		}
	}
	return Folder{}, false
}

// Select returns the folders called names, in the order given. It returns
// every folder when names is empty.
func (c Config) Select(names []FolderName) ([]Folder, error) {
	if len(names) == 0 {
		return c.Folders, nil
	}
	selected := make([]Folder, 0, len(names))
	for _, n := range names {
		f, ok := c.Folder(n)
		if !ok {
			return nil, fmt.Errorf("unknown folder %q", n)
		}
		selected = append(selected, f)
	}
	return selected, nil
}

type rawFolder struct {
	Name           string   `json:"name"`
	Local          string   `json:"local"`
	Remote         string   `json:"remote"`
	Exclude        []string `json:"exclude"`
	SkipGoogleDocs *bool    `json:"skipGoogleDocs"`
}

type rawConfig struct {
	RcloneConfig     string      `json:"rcloneConfig"`
	PollInterval     string      `json:"pollInterval"`
	Debounce         string      `json:"debounce"`
	FullSyncInterval string      `json:"fullSyncInterval"`
	RetryDelay       string      `json:"retryDelay"`
	Folders          []rawFolder `json:"folders"`
}

var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Load reads and parses the configuration file at path, as [Parse] does.
func Load(path, defaultRclone string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	return Parse(data, defaultRclone)
}

// Parse parses a JSON configuration. defaultRclone is the rclone config
// path used when the file does not set one.
func Parse(data []byte, defaultRclone string) (Config, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var raw rawConfig
	if err := dec.Decode(&raw); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}

	cfg := Config{RcloneConfig: raw.RcloneConfig}
	if cfg.RcloneConfig == "" {
		cfg.RcloneConfig = defaultRclone
	}
	if !filepath.IsAbs(cfg.RcloneConfig) {
		return Config{}, fmt.Errorf("rcloneConfig %q is not an absolute path", cfg.RcloneConfig)
	}

	var errs []error
	cfg.PollInterval = parseDuration("pollInterval", raw.PollInterval, DefaultPollInterval, &errs)
	cfg.Debounce = parseDuration("debounce", raw.Debounce, DefaultDebounce, &errs)
	cfg.FullSyncInterval = parseDuration("fullSyncInterval", raw.FullSyncInterval, DefaultFullSyncInterval, &errs)
	cfg.RetryDelay = parseDuration("retryDelay", raw.RetryDelay, DefaultRetryDelay, &errs)

	if len(raw.Folders) == 0 {
		errs = append(errs, errors.New("no folders configured"))
	}
	seenNames := make(map[FolderName]bool, len(raw.Folders))
	seenLocal := make(map[string]FolderName, len(raw.Folders))
	for i, rf := range raw.Folders {
		f, err := parseFolder(rf)
		if err != nil {
			errs = append(errs, fmt.Errorf("folders[%d]: %w", i, err))
			continue
		}
		if seenNames[f.Name] {
			errs = append(errs, fmt.Errorf("folders[%d]: duplicate name %q", i, f.Name))
			continue
		}
		if other, ok := seenLocal[f.Local]; ok {
			errs = append(errs, fmt.Errorf("folders[%d]: local %q is already used by %q", i, f.Local, other))
			continue
		}
		seenNames[f.Name] = true
		seenLocal[f.Local] = f.Name
		cfg.Folders = append(cfg.Folders, f)
	}
	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func parseFolder(rf rawFolder) (Folder, error) {
	if !namePattern.MatchString(rf.Name) {
		return Folder{}, fmt.Errorf("name %q must match %s", rf.Name, namePattern)
	}
	if !filepath.IsAbs(rf.Local) {
		return Folder{}, fmt.Errorf("local %q is not an absolute path", rf.Local)
	}
	if _, name, _, ok := SplitRemote(rf.Remote); !ok || name == "" {
		return Folder{}, fmt.Errorf("remote %q must have the form <remote>:<path> or :<backend>:<path>", rf.Remote)
	}
	for _, pattern := range rf.Exclude {
		if strings.TrimSpace(pattern) == "" || strings.ContainsAny(pattern, "\r\n") {
			return Folder{}, fmt.Errorf("exclude pattern %q is empty or spans lines", pattern)
		}
	}
	skip := true
	if rf.SkipGoogleDocs != nil {
		skip = *rf.SkipGoogleDocs
	}
	return Folder{
		Name:           FolderName(rf.Name),
		Local:          filepath.Clean(rf.Local),
		Remote:         rf.Remote,
		Exclude:        rf.Exclude,
		SkipGoogleDocs: skip,
	}, nil
}

// SplitRemote splits an rclone remote into the leading colon of an on-the-fly
// backend, the remote or backend name, and the path. ok is false when there
// is no colon after the name.
func SplitRemote(remote string) (prefix, name, path string, ok bool) {
	rest := remote
	if strings.HasPrefix(rest, ":") {
		prefix, rest = ":", rest[1:]
	}
	name, path, ok = strings.Cut(rest, ":")
	return prefix, name, path, ok
}

func parseDuration(field, value string, fallback time.Duration, errs *[]error) time.Duration {
	if value == "" {
		return fallback
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", field, err))
		return 0
	}
	if d <= 0 {
		*errs = append(*errs, fmt.Errorf("%s: %s is not positive", field, value))
		return 0
	}
	return d
}
