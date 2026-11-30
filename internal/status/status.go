// Package status keeps the state of every synced folder in a JSON file that
// the panel and `mrdrive status` read.
package status

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/mrrubinos/mrdrive/internal/watch"
)

// ErrStopped is returned by [Store.Set] after [Store.Stop].
var ErrStopped = errors.New("status: daemon stopped")

// State is what a folder is doing now.
type State int

// The states of a folder.
const (
	Starting State = iota
	Idle
	Syncing
	Failed
	NeedsResync
	NeedsAuth
	Stopped
)

var stateNames = map[State]string{
	Starting:    "starting",
	Idle:        "idle",
	Syncing:     "syncing",
	Failed:      "failed",
	NeedsResync: "needs-resync",
	NeedsAuth:   "needs-auth",
	Stopped:     "stopped",
}

// String returns the name used in the status file.
func (s State) String() string {
	if name, ok := stateNames[s]; ok {
		return name
	}
	return fmt.Sprintf("State(%d)", int(s))
}

// MarshalText encodes the state as its name.
func (s State) MarshalText() ([]byte, error) {
	name, ok := stateNames[s]
	if !ok {
		return nil, fmt.Errorf("unknown state %d", int(s))
	}
	return []byte(name), nil
}

// UnmarshalText decodes a state name.
func (s *State) UnmarshalText(text []byte) error {
	for state, name := range stateNames {
		if name == string(text) {
			*s = state
			return nil
		}
	}
	return fmt.Errorf("unknown state %q", text)
}

// Folder is the state of one folder. Message explains a [Failed],
// [NeedsResync] or [NeedsAuth] state and is empty otherwise. Files, Size
// and Conflicts describe the folder after its last successful sync.
type Folder struct {
	Name       string    `json:"name"`
	Local      string    `json:"local,omitempty"`
	Remote     string    `json:"remote,omitempty"`
	State      State     `json:"state"`
	Since      time.Time `json:"since"`
	LastSync   time.Time `json:"lastSync,omitzero"`
	Message    string    `json:"message,omitempty"`
	Files      int       `json:"files,omitzero"`
	Size       int64     `json:"size,omitzero"`
	Conflicts  []string  `json:"conflicts,omitempty"`
	LastChange *Change   `json:"lastChange,omitempty"`
	Progress   *Progress `json:"progress,omitempty"`
	// PendingSince, RetryAt and FullSyncAt are the plan of the daemon. A zero
	// time means that nothing of that kind is planned.
	PendingSince time.Time `json:"pendingSince,omitzero"`
	RetryAt      time.Time `json:"retryAt,omitzero"`
	FullSyncAt   time.Time `json:"fullSyncAt,omitzero"`
	// LocalFree and LocalTotal describe the file system of Local. RemoteUsed
	// and RemoteTotal describe the remote; a zero RemoteTotal means no limit.
	LocalFree   int64 `json:"localFree,omitzero"`
	LocalTotal  int64 `json:"localTotal,omitzero"`
	RemoteUsed  int64 `json:"remoteUsed,omitzero"`
	RemoteTotal int64 `json:"remoteTotal,omitzero"`
}

// Progress describes a running sync. It is present only in the [Syncing]
// state.
type Progress struct {
	Bytes        int64    `json:"bytes"`
	TotalBytes   int64    `json:"totalBytes"`
	Speed        float64  `json:"speed"`
	Transferring []string `json:"transferring,omitempty"`
}

// Change describes the last sync of a folder that transferred or deleted a
// file.
type Change struct {
	At              time.Time `json:"at"`
	Seconds         float64   `json:"seconds"`
	UploadedFiles   int       `json:"uploadedFiles"`
	UploadedBytes   int64     `json:"uploadedBytes"`
	DownloadedFiles int       `json:"downloadedFiles"`
	DownloadedBytes int64     `json:"downloadedBytes"`
	Deleted         int       `json:"deleted"`
}

// carried is the part of a folder that a new daemon keeps from the status
// file of the previous one.
func carried(prev Folder) Folder {
	return Folder{
		Name:        prev.Name,
		Local:       prev.Local,
		Remote:      prev.Remote,
		LastSync:    prev.LastSync,
		Files:       prev.Files,
		Size:        prev.Size,
		Conflicts:   prev.Conflicts,
		LastChange:  prev.LastChange,
		LocalFree:   prev.LocalFree,
		LocalTotal:  prev.LocalTotal,
		RemoteUsed:  prev.RemoteUsed,
		RemoteTotal: prev.RemoteTotal,
	}
}

// SchemaVersion is the version of the status file format. It increases when
// a field changes its meaning or goes away. A new field does not change it.
const SchemaVersion = 1

// Snapshot is the content of the status file.
type Snapshot struct {
	SchemaVersion int       `json:"schemaVersion"`
	PID           int       `json:"pid"`
	Updated       time.Time `json:"updated"`
	Folders       []Folder  `json:"folders"`
}

// Store holds the folder states of a running daemon and writes them to the
// status file after each change.
type Store struct {
	mu      sync.Mutex
	path    string
	pid     int
	now     func() time.Time
	folders []Folder
	stopped bool
}

// NewStore creates a store for the named folders, all in the [Starting]
// state, and writes the status file. The last sync, the paths and the
// inventory carry over from the file that a previous run left at path.
func NewStore(path string, names []string, now func() time.Time) (*Store, error) {
	previous, err := Read(path)
	if err != nil {
		// A missing or corrupt file only loses the last sync times.
		previous = Snapshot{}
	}
	s := &Store{path: path, pid: os.Getpid(), now: now}
	at := now()
	for _, name := range names {
		f := Folder{Name: name}
		if i := slices.IndexFunc(previous.Folders, func(p Folder) bool { return p.Name == name }); i >= 0 {
			f = carried(previous.Folders[i])
		}
		f.State, f.Since = Starting, at
		s.folders = append(s.folders, f)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s, s.writeLocked()
}

// Set moves the folder called name to state. A transition from [Syncing]
// to [Idle] records the time as the last successful sync.
func (s *Store) Set(name string, state State, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.folders, func(f Folder) bool { return f.Name == name })
	if i < 0 {
		return fmt.Errorf("unknown folder %q", name)
	}
	if s.stopped {
		return ErrStopped
	}
	f := &s.folders[i]
	at := s.now()
	if state == Idle && f.State == Syncing {
		f.LastSync = at
	}
	if f.State != state {
		f.Since = at
	}
	f.State = state
	f.Message = message
	if state != Syncing {
		f.Progress = nil
	}
	return s.writeLocked()
}

// Update applies change to the folder called name and writes the status
// file. Use [Store.Set] for a change of state.
func (s *Store) Update(name string, change func(*Folder)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.folders, func(f Folder) bool { return f.Name == name })
	if i < 0 {
		return fmt.Errorf("unknown folder %q", name)
	}
	if s.stopped {
		return ErrStopped
	}
	change(&s.folders[i])
	return s.writeLocked()
}

// Stop moves every folder to [Stopped] and writes the status file. Later
// calls to [Store.Set] return [ErrStopped], so that a sync that ends during
// shutdown does not overwrite the final state.
func (s *Store) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil
	}
	s.stopped = true
	at := s.now()
	for i := range s.folders {
		f := &s.folders[i]
		f.State, f.Since, f.Message, f.Progress = Stopped, at, "", nil
		f.PendingSince, f.RetryAt, f.FullSyncAt = time.Time{}, time.Time{}, time.Time{}
	}
	return s.writeLocked()
}

// Snapshot returns a copy of the current states.
func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Snapshot{SchemaVersion: SchemaVersion, PID: s.pid, Updated: s.now(), Folders: slices.Clone(s.folders)}
}

func (s *Store) writeLocked() error {
	data, err := json.MarshalIndent(Snapshot{SchemaVersion: SchemaVersion, PID: s.pid, Updated: s.now(), Folders: s.folders}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode status: %w", err)
	}
	return writeAtomic(s.path, append(data, '\n'))
}

// Read reads the status file at path.
func Read(path string) (Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("read status: %w", err)
	}
	return decode(data)
}

func decode(data []byte) (Snapshot, error) {
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, fmt.Errorf("decode status: %w", err)
	}
	return snap, nil
}

// Follow calls emit with the content of the status file at path, and again
// after each change to it, until ctx is done or emit returns an error. While
// the file does not exist, Follow waits for it. The directory of path must
// exist.
func Follow(ctx context.Context, path string, emit func(Snapshot) error) error {
	dir, name := filepath.Split(path)
	w, err := watch.New(dir, func(rel string, _ bool) bool { return rel != name })
	if err != nil {
		return fmt.Errorf("follow status: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	changes := make(chan struct{}, 1)
	watched := make(chan error, 1)
	go func() {
		watched <- w.Run(ctx, func() {
			select {
			case changes <- struct{}{}:
			default:
			}
		})
	}()
	stop := func(err error) error {
		cancel()
		if watchErr := <-watched; !errors.Is(watchErr, context.Canceled) {
			err = errors.Join(err, watchErr)
		}
		return err
	}

	var last []byte
	for {
		data, err := os.ReadFile(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return stop(fmt.Errorf("read status: %w", err))
		case !bytes.Equal(data, last):
			last = data
			snap, err := decode(data)
			if err != nil {
				return stop(err)
			}
			if err := emit(snap); err != nil {
				return stop(err)
			}
		}
		select {
		case <-changes:
		case err := <-watched:
			cancel()
			return fmt.Errorf("follow status: %w", err)
		}
	}
}

func writeAtomic(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".status-*.json")
	if err != nil {
		return fmt.Errorf("write status: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, removeIfPresent(tmp.Name()))
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(fmt.Errorf("write status: %w", err), tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write status: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write status: %w", err)
	}
	return nil
}

func removeIfPresent(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
