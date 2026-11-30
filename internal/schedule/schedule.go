// Package schedule decides when a folder syncs. It coalesces bursts of
// change events, retries failures, and runs a periodic full sync.
package schedule

import (
	"context"
	"errors"
	"time"
)

// maxDelayFactor caps how long a stream of changes can postpone a sync, as
// a multiple of [Loop.Debounce].
const maxDelayFactor = 12

// ErrSkipped is returned by [Loop.Sync] when it found nothing to sync and did
// not run. A skipped sync leaves the full sync and the retry where they were.
var ErrSkipped = errors.New("sync skipped, nothing changed")

// Cause tells why [Loop] runs a sync.
type Cause int

const (
	// Other is any cause that is not only remote changes: the first sync, a
	// local change, a request, a retry or a full sync.
	Other Cause = iota
	// RemoteOnly means that only remote change notifications are pending.
	RemoteOnly
)

// String returns the name of the cause.
func (c Cause) String() string {
	switch c {
	case Other:
		return "other"
	case RemoteOnly:
		return "remote only"
	}
	return "unknown cause"
}

// Triggers carries requests to sync into a running [Loop]. The zero value
// is not usable. Create it with [NewTriggers].
type Triggers struct {
	changed chan struct{}
	remote  chan struct{}
	now     chan struct{}
}

// NewTriggers returns an empty set of triggers.
func NewTriggers() *Triggers {
	return &Triggers{changed: make(chan struct{}, 1), remote: make(chan struct{}, 1), now: make(chan struct{}, 1)}
}

// Changed reports a local change. The loop syncs once the changes stop for
// the debounce period. It never blocks.
func (t *Triggers) Changed() { signal(t.changed) }

// RemoteChanged reports a remote change, with the same debounce as
// [Triggers.Changed]. A sync that only remote changes cause gets the cause
// [RemoteOnly]. It never blocks.
func (t *Triggers) RemoteChanged() { signal(t.remote) }

// Now asks for a sync without the debounce period. It never blocks.
func (t *Triggers) Now() { signal(t.now) }

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// Plan is when a [Loop] syncs next. A zero time means that nothing of that
// kind is planned.
type Plan struct {
	// PendingSince is the time of the first change that no sync has picked
	// up yet. The sync follows after the debounce period.
	PendingSince time.Time
	RetryAt      time.Time
	FullSyncAt   time.Time
}

// Loop runs Sync once at start and then on each trigger. Debounce,
// FullSyncInterval and RetryDelay must be positive.
type Loop struct {
	Debounce         time.Duration
	FullSyncInterval time.Duration
	RetryDelay       time.Duration
	// Sync runs one sync. It returns [ErrSkipped] when it did not run.
	Sync func(context.Context, Cause) error
	// Retryable reports whether a failed sync retries after RetryDelay. A
	// nil Retryable retries every failure.
	Retryable func(error) bool
	// Planned, when set, gets the plan after each sync and when the first
	// change after a sync arrives.
	Planned func(Plan)
}

// Run syncs until ctx is done and returns ctx.Err(). A change reported
// during a sync causes one more sync after it.
func (l Loop) Run(ctx context.Context, t *Triggers) error {
	full := time.NewTicker(l.FullSyncInterval)
	defer full.Stop()
	debounce := time.NewTimer(l.Debounce)
	debounce.Stop()
	defer debounce.Stop()

	var (
		retry <-chan time.Time
		plan  Plan
		due   = true
		other = true
	)
	for {
		if due {
			due = false
			debounce.Stop()
			cause := RemoteOnly
			if other {
				cause = Other
			}
			other = false
			err := l.Sync(ctx, cause)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, ErrSkipped) {
				plan.PendingSince = time.Time{}
			} else {
				retry = l.afterSync(err)
				full.Reset(l.FullSyncInterval)
				now := time.Now()
				plan = Plan{FullSyncAt: now.Add(l.FullSyncInterval)}
				if retry != nil {
					plan.RetryAt = now.Add(l.RetryDelay)
				}
			}
			l.notify(plan)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.changed:
			other = true
			l.pending(&plan, debounce)
		case <-t.remote:
			l.pending(&plan, debounce)
		case <-debounce.C:
			due = true
		case <-t.now:
			due, other = true, true
		case <-retry:
			due, other = true, true
		case <-full.C:
			due, other = true, true
		}
	}
}

// pending records a change and starts the debounce period, which a stream of
// changes extends up to maxDelayFactor periods after the first one.
func (l Loop) pending(plan *Plan, debounce *time.Timer) {
	now := time.Now()
	if plan.PendingSince.IsZero() {
		plan.PendingSince = now
		l.notify(*plan)
	}
	wait := min(l.Debounce, plan.PendingSince.Add(maxDelayFactor*l.Debounce).Sub(now))
	debounce.Reset(max(wait, 0))
}

func (l Loop) notify(p Plan) {
	if l.Planned != nil {
		l.Planned(p)
	}
}

func (l Loop) afterSync(err error) <-chan time.Time {
	switch {
	case err == nil:
		return nil
	case l.Retryable == nil, l.Retryable(err):
		return time.After(l.RetryDelay)
	default:
		return nil
	}
}
