package schedule

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	debounce   = 5 * time.Second
	fullSync   = 30 * time.Minute
	retryDelay = time.Minute
)

type recorder struct {
	mu     sync.Mutex
	start  time.Time
	runs   []time.Duration
	causes []Cause
	errs   []error
}

func (r *recorder) sync(_ context.Context, cause Cause) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs = append(r.runs, time.Since(r.start))
	r.causes = append(r.causes, cause)
	if len(r.errs) == 0 {
		return nil
	}
	err := r.errs[0]
	r.errs = r.errs[1:]
	return err
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.runs)
}

func (r *recorder) why() []Cause {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Cause(nil), r.causes...)
}

func (r *recorder) at() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]time.Duration(nil), r.runs...)
}

func run(t *testing.T, r *recorder, retryable func(error) bool) (*Triggers, context.CancelFunc, chan error) {
	t.Helper()
	r.start = time.Now()
	ctx, cancel := context.WithCancel(t.Context())
	triggers := NewTriggers()
	loop := Loop{
		Debounce: debounce, FullSyncInterval: fullSync, RetryDelay: retryDelay,
		Sync: r.sync, Retryable: retryable,
	}
	done := make(chan error, 1)
	go func() { done <- loop.Run(ctx, triggers) }()
	synctest.Wait()
	return triggers, cancel, done
}

func stop(t *testing.T, cancel context.CancelFunc, done chan error) {
	t.Helper()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want context.Canceled", err)
	}
}

func TestSyncsAtStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		_, cancel, done := run(t, r, nil)
		if r.count() != 1 {
			t.Errorf("runs = %d after start, want 1", r.count())
		}
		stop(t, cancel, done)
	})
}

func TestCoalescesBurstOfChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		triggers, cancel, done := run(t, r, nil)
		for range 10 {
			triggers.Changed()
			time.Sleep(time.Second)
			synctest.Wait()
		}
		if r.count() != 1 {
			t.Fatalf("runs = %d during the burst, want 1", r.count())
		}
		time.Sleep(debounce)
		synctest.Wait()
		runs := r.at()
		if len(runs) != 2 || runs[1] != 10*time.Second-time.Second+debounce {
			t.Errorf("runs at %v, want [0s 14s]", runs)
		}
		stop(t, cancel, done)
	})
}

func TestEndlessChangesStillSync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		triggers, cancel, done := run(t, r, nil)
		for range 2 * maxDelayFactor * 5 {
			triggers.Changed()
			time.Sleep(time.Second)
			synctest.Wait()
		}
		runs := r.at()
		if len(runs) < 2 || runs[1] != maxDelayFactor*debounce {
			t.Errorf("runs at %v, want the second run at %v", runs, maxDelayFactor*debounce)
		}
		stop(t, cancel, done)
	})
}

func TestNowSkipsDebounce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		triggers, cancel, done := run(t, r, nil)
		triggers.Changed()
		triggers.Now()
		synctest.Wait()
		if r.count() != 2 {
			t.Errorf("runs = %d after Now, want 2", r.count())
		}
		stop(t, cancel, done)
	})
}

func TestFullSyncInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{}
		_, cancel, done := run(t, r, nil)
		time.Sleep(2*fullSync + time.Second)
		synctest.Wait()
		runs := r.at()
		if len(runs) != 3 || runs[1] != fullSync || runs[2] != 2*fullSync {
			t.Errorf("runs at %v, want [0 30m 1h]", runs)
		}
		stop(t, cancel, done)
	})
}

func TestRetriesRetryableFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		offline := errors.New("offline")
		r := &recorder{errs: []error{offline, offline}}
		_, cancel, done := run(t, r, func(err error) bool { return errors.Is(err, offline) })
		time.Sleep(3 * retryDelay)
		synctest.Wait()
		runs := r.at()
		if len(runs) != 3 || runs[1] != retryDelay || runs[2] != 2*retryDelay {
			t.Errorf("runs at %v, want [0 1m 2m]", runs)
		}
		stop(t, cancel, done)
	})
}

func TestDoesNotRetryPermanentFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &recorder{errs: []error{errors.New("needs resync")}}
		triggers, cancel, done := run(t, r, func(error) bool { return false })
		time.Sleep(10 * retryDelay)
		synctest.Wait()
		if r.count() != 1 {
			t.Fatalf("runs = %d, want 1 without retries", r.count())
		}
		triggers.Now()
		synctest.Wait()
		if r.count() != 2 {
			t.Errorf("runs = %d after Now, want 2", r.count())
		}
		stop(t, cancel, done)
	})
}

func TestChangeDuringSyncRunsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var triggers *Triggers
		r := &recorder{}
		first := true
		sync := func(ctx context.Context, cause Cause) error {
			if first {
				first = false
				triggers.Changed()
			}
			return r.sync(ctx, cause)
		}
		r.start = time.Now()
		triggers = NewTriggers()
		ctx, cancel := context.WithCancel(t.Context())
		loop := Loop{Debounce: debounce, FullSyncInterval: fullSync, RetryDelay: retryDelay, Sync: sync}
		done := make(chan error, 1)
		go func() { done <- loop.Run(ctx, triggers) }()
		time.Sleep(debounce + time.Second)
		synctest.Wait()
		runs := r.at()
		if len(runs) != 2 || runs[1] != debounce {
			t.Errorf("runs at %v, want [0 5s]", runs)
		}
		stop(t, cancel, done)
	})
}

func TestPlanned(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		r := &recorder{start: start, errs: []error{nil, nil, errors.New("offline")}}
		var mu sync.Mutex
		var plans []Plan
		ctx, cancel := context.WithCancel(t.Context())
		triggers := NewTriggers()
		loop := Loop{
			Debounce: debounce, FullSyncInterval: fullSync, RetryDelay: retryDelay,
			Sync: r.sync,
			Planned: func(p Plan) {
				mu.Lock()
				defer mu.Unlock()
				plans = append(plans, p)
			},
		}
		done := make(chan error, 1)
		go func() { done <- loop.Run(ctx, triggers) }()
		synctest.Wait()

		time.Sleep(time.Second)
		triggers.Changed()
		synctest.Wait()
		changedAt := time.Now()
		time.Sleep(debounce)
		synctest.Wait()
		secondSync := time.Now()
		triggers.Now()
		synctest.Wait()
		failedAt := time.Now()

		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("Run = %v", err)
		}
		want := []Plan{
			{FullSyncAt: start.Add(fullSync)},
			{PendingSince: changedAt, FullSyncAt: start.Add(fullSync)},
			{FullSyncAt: secondSync.Add(fullSync)},
			{RetryAt: failedAt.Add(retryDelay), FullSyncAt: failedAt.Add(fullSync)},
		}
		mu.Lock()
		defer mu.Unlock()
		if len(plans) != len(want) {
			t.Fatalf("plans = %+v, want %+v", plans, want)
		}
		for i := range want {
			if !plans[i].PendingSince.Equal(want[i].PendingSince) || !plans[i].RetryAt.Equal(want[i].RetryAt) || !plans[i].FullSyncAt.Equal(want[i].FullSyncAt) {
				t.Errorf("plan %d = %+v, want %+v", i, plans[i], want[i])
			}
		}
	})
}

func TestCauseOfSync(t *testing.T) {
	tests := []struct {
		name    string
		trigger func(*Triggers)
		want    Cause
	}{
		{"remote change", func(tr *Triggers) { tr.RemoteChanged() }, RemoteOnly},
		{"local change", func(tr *Triggers) { tr.Changed() }, Other},
		{"local and remote change", func(tr *Triggers) { tr.RemoteChanged(); tr.Changed() }, Other},
		{"request", func(tr *Triggers) { tr.Now() }, Other},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &recorder{}
				triggers, cancel, done := run(t, r, nil)
				tt.trigger(triggers)
				synctest.Wait()
				time.Sleep(debounce)
				synctest.Wait()
				causes := r.why()
				if len(causes) != 2 || causes[0] != Other || causes[1] != tt.want {
					t.Errorf("causes = %v, want [other %v]", causes, tt.want)
				}
				stop(t, cancel, done)
			})
		})
	}
}

func TestSkippedSyncKeepsFullSyncAndClearsPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		r := &recorder{start: start, errs: []error{nil, ErrSkipped}}
		var mu sync.Mutex
		var plans []Plan
		ctx, cancel := context.WithCancel(t.Context())
		triggers := NewTriggers()
		loop := Loop{
			Debounce: debounce, FullSyncInterval: fullSync, RetryDelay: retryDelay,
			Sync: r.sync,
			Planned: func(p Plan) {
				mu.Lock()
				defer mu.Unlock()
				plans = append(plans, p)
			},
		}
		done := make(chan error, 1)
		go func() { done <- loop.Run(ctx, triggers) }()
		synctest.Wait()

		time.Sleep(time.Second)
		triggers.RemoteChanged()
		synctest.Wait()
		changedAt := time.Now()
		time.Sleep(fullSync - time.Second)
		synctest.Wait()

		runs := r.at()
		if len(runs) != 3 || runs[1] != time.Second+debounce || runs[2] != fullSync {
			t.Errorf("runs at %v, want [0s 6s 30m0s]", runs)
		}
		want := []Plan{
			{FullSyncAt: start.Add(fullSync)},
			{PendingSince: changedAt, FullSyncAt: start.Add(fullSync)},
			{FullSyncAt: start.Add(fullSync)},
		}
		mu.Lock()
		got := slices.Clone(plans[:min(len(plans), len(want))])
		mu.Unlock()
		if len(got) != len(want) {
			t.Fatalf("plans = %+v, want %+v first", got, want)
		}
		for i := range want {
			if !got[i].PendingSince.Equal(want[i].PendingSince) || !got[i].RetryAt.Equal(want[i].RetryAt) || !got[i].FullSyncAt.Equal(want[i].FullSyncAt) {
				t.Errorf("plan %d = %+v, want %+v", i, got[i], want[i])
			}
		}
		stop(t, cancel, done)
	})
}
