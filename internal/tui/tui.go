//go:build linux

// Package tui is the terminal dashboard of mrdrive. It shows the state of
// every folder live and triggers syncs from the keyboard.
package tui

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/mrrubinos/mrdrive/internal/status"
)

const (
	tick        = 100 * time.Millisecond
	aliveEvery  = 10
	followRetry = time.Second
)

// Options configure [Run].
type Options struct {
	StatusFile string
	// Trigger asks the daemon to sync the named folders, or every folder
	// when names is empty.
	Trigger func(ctx context.Context, names []string) error
}

type key int

const (
	keyUp key = iota
	keyDown
	keySync
	keySyncAll
	keyQuit
)

func parseKeys(b []byte) []key {
	var keys []key
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case c == 0x1b && i+2 < len(b) && (b[i+1] == '[' || b[i+1] == 'O'):
			switch b[i+2] {
			case 'A':
				keys = append(keys, keyUp)
			case 'B':
				keys = append(keys, keyDown)
			}
			i += 2
		case c == 0x1b && i+1 == len(b), c == 'q', c == 0x03:
			keys = append(keys, keyQuit)
		case c == 'k':
			keys = append(keys, keyUp)
		case c == 'j':
			keys = append(keys, keyDown)
		case c == 's', c == '\r', c == '\n':
			keys = append(keys, keySync)
		case c == 'a':
			keys = append(keys, keySyncAll)
		}
	}
	return keys
}

type model struct {
	snap      *status.Snapshot
	followErr string
	alive     bool
	selected  int
	notice    string
	noticeErr bool
	width     int
	height    int
	frame     int
	color     bool
}

func (m *model) setSnapshot(s status.Snapshot) {
	m.snap = &s
	m.followErr = ""
	m.selected = max(0, min(m.selected, len(s.Folders)-1))
}

// press applies k and returns the folders to sync: nil for none, an empty
// slice for every folder.
func (m *model) press(k key) []string {
	switch k {
	case keyUp:
		m.selected = max(0, m.selected-1)
	case keyDown:
		if m.snap != nil {
			m.selected = min(len(m.snap.Folders)-1, m.selected+1)
		}
	case keySync:
		if m.snap != nil && len(m.snap.Folders) > 0 {
			return []string{m.snap.Folders[m.selected].Name}
		}
	case keySyncAll:
		return []string{}
	case keyQuit:
	}
	return nil
}

func (m *model) triggered(names []string, err error) {
	target := "all folders"
	if len(names) > 0 {
		target = strings.Join(names, ", ")
	}
	if err != nil {
		m.notice, m.noticeErr = "sync "+target+": "+err.Error(), true
		return
	}
	m.notice, m.noticeErr = "sync requested: "+target, false
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

type followed struct {
	snap status.Snapshot
	err  error
}

type triggerResult struct {
	names []string
	err   error
}

// Run shows the dashboard on the controlling terminal until the user quits
// or ctx is done.
func Run(ctx context.Context, opt Options) (err error) {
	term, err := openTerminal()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, term.restore()) }()
	if err := term.write(enterScreen); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, term.write(leaveScreen)) }()

	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()

	snaps := make(chan followed, 1)
	wg.Go(func() { follow(ctx, opt.StatusFile, snaps) })
	keys := make(chan []key, 8)
	keysDone := make(chan error, 1)
	wg.Go(func() { keysDone <- term.readKeys(ctx, keys) })
	results := make(chan triggerResult, 4)
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	ticker := time.NewTicker(tick)
	defer ticker.Stop()

	m := model{color: os.Getenv("NO_COLOR") == ""}
	if m.width, m.height, err = term.size(); err != nil {
		return err
	}
	var last string
	for {
		if frame := m.render(time.Now()); frame != last {
			if err := term.write(frame); err != nil {
				return err
			}
			last = frame
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-keysDone:
			return err
		case f := <-snaps:
			if f.err != nil {
				m.followErr = f.err.Error()
				continue
			}
			m.setSnapshot(f.snap)
			m.alive = processAlive(f.snap.PID)
		case ks := <-keys:
			for _, k := range ks {
				if k == keyQuit {
					return nil
				}
				if names := m.press(k); names != nil {
					wg.Go(func() {
						r := triggerResult{names: names, err: opt.Trigger(ctx, names)}
						select {
						case results <- r:
						case <-ctx.Done():
						}
					})
				}
			}
		case r := <-results:
			m.triggered(r.names, r.err)
		case <-resized:
			if m.width, m.height, err = term.size(); err != nil {
				return err
			}
			last = ""
		case <-ticker.C:
			m.frame++
			if m.snap != nil && m.frame%aliveEvery == 0 {
				m.alive = processAlive(m.snap.PID)
			}
		}
	}
}

func follow(ctx context.Context, path string, out chan followed) {
	for {
		err := status.Follow(ctx, path, func(s status.Snapshot) error {
			sendLatest(ctx, out, followed{snap: s})
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		sendLatest(ctx, out, followed{err: err})
		select {
		case <-ctx.Done():
			return
		case <-time.After(followRetry):
		}
	}
}

func sendLatest(ctx context.Context, ch chan followed, v followed) {
	for {
		select {
		case ch <- v:
			return
		case <-ctx.Done():
			return
		default:
		}
		select {
		case <-ch:
		default:
		}
	}
}
