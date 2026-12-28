package scheduler

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
)

// fakeClaimer returns the prepared batches, one per call.
type fakeClaimer struct {
	mu      sync.Mutex
	batches [][]model.Job
	errs    []error // errs[i], when non-nil, is returned by call i
	limits  []int
}

func (c *fakeClaimer) ClaimDueJobs(ctx context.Context, limit int) ([]model.Job, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	i := len(c.limits)
	c.limits = append(c.limits, limit)

	if i < len(c.errs) && c.errs[i] != nil {
		return nil, c.errs[i]
	}
	if i < len(c.batches) {
		return c.batches[i], nil
	}
	return nil, nil
}

func (c *fakeClaimer) Limits() []int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]int(nil), c.limits...)
}

func jobs(ids ...string) []model.Job {
	out := make([]model.Job, len(ids))
	for i, id := range ids {
		out[i] = model.Job{ID: id}
	}
	return out
}

// start runs the scheduler in a goroutine and returns a function that stops it
// and waits for Run to return.
func start(t *testing.T, c Claimer, out chan model.Job, cfg Config) (stop func()) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Run(ctx, c, out, cfg)
	}()

	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("Run did not return after the context was cancelled")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func receive(t *testing.T, out <-chan model.Job) model.Job {
	t.Helper()
	select {
	case j, ok := <-out:
		if !ok {
			t.Fatal("channel closed unexpectedly")
		}
		return j
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for a job")
		return model.Job{}
	}
}

func TestRunPollsImmediatelyAndDeliversJobs(t *testing.T) {
	c := &fakeClaimer{batches: [][]model.Job{jobs("a", "b")}}
	out := make(chan model.Job, 10)

	// A one hour interval proves the first poll does not wait for a tick.
	start(t, c, out, Config{Interval: time.Hour})

	if got := receive(t, out).ID; got != "a" {
		t.Errorf("first job = %q, want a", got)
	}
	if got := receive(t, out).ID; got != "b" {
		t.Errorf("second job = %q, want b", got)
	}
}

func TestRunKeepsPolling(t *testing.T) {
	c := &fakeClaimer{batches: [][]model.Job{jobs("a"), nil, jobs("b")}}
	out := make(chan model.Job, 10)

	start(t, c, out, Config{Interval: 10 * time.Millisecond})

	if got := receive(t, out).ID; got != "a" {
		t.Errorf("first job = %q, want a", got)
	}
	if got := receive(t, out).ID; got != "b" {
		t.Errorf("second job = %q, want b", got)
	}
}

func TestRunSurvivesClaimErrors(t *testing.T) {
	c := &fakeClaimer{
		errs:    []error{errors.New("database unavailable")},
		batches: [][]model.Job{nil, jobs("a")},
	}
	out := make(chan model.Job, 10)

	start(t, c, out, Config{Interval: 10 * time.Millisecond})

	if got := receive(t, out).ID; got != "a" {
		t.Errorf("job = %q, want a (polling should continue after an error)", got)
	}
}

func TestRunClosesChannelWhenStopped(t *testing.T) {
	out := make(chan model.Job, 1)
	stop := start(t, &fakeClaimer{}, out, Config{Interval: 10 * time.Millisecond})

	stop()

	select {
	case _, ok := <-out:
		if ok {
			t.Fatal("expected the channel to be closed, got a job")
		}
	case <-time.After(time.Second):
		t.Fatal("channel was not closed")
	}
}

func TestRunDoesNotBlockOnUnbufferedChannelWhenStopped(t *testing.T) {
	c := &fakeClaimer{batches: [][]model.Job{jobs("a", "b")}}
	out := make(chan model.Job) // nobody reads

	stop := start(t, c, out, Config{Interval: time.Hour})
	time.Sleep(30 * time.Millisecond) // let Run block on the send

	stop() // fails the test if Run is stuck sending
}

func TestRunClaimsOnlyWhatFitsInTheChannel(t *testing.T) {
	c := &fakeClaimer{batches: [][]model.Job{jobs("new")}}
	out := make(chan model.Job, 2)
	out <- model.Job{ID: "already-queued"}

	start(t, c, out, Config{Interval: 10 * time.Millisecond, BatchSize: 50})

	// Wait until the channel is full, then give the scheduler time to poll again.
	deadline := time.Now().Add(3 * time.Second)
	for len(out) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)

	limits := c.Limits()
	if len(limits) != 1 {
		t.Fatalf("a full channel must stop polling, claimer was called %d times (limits %v)", len(limits), limits)
	}
	if limits[0] != 1 {
		t.Errorf("limit = %d, want 1 (one free slot)", limits[0])
	}

	// Free a slot: polling resumes.
	<-out
	deadline = time.Now().Add(3 * time.Second)
	for len(c.Limits()) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if limits = c.Limits(); len(limits) < 2 || limits[1] != 1 {
		t.Errorf("polling should resume with limit 1, got %v", limits)
	}
}

func TestRunRespectsBatchSize(t *testing.T) {
	c := &fakeClaimer{}
	out := make(chan model.Job, 100)

	start(t, c, out, Config{Interval: time.Hour, BatchSize: 3})

	deadline := time.Now().Add(3 * time.Second)
	for len(c.Limits()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if limits := c.Limits(); len(limits) == 0 || limits[0] != 3 {
		t.Errorf("limit = %v, want 3", limits)
	}
}

func TestRunUsesDefaults(t *testing.T) {
	c := &fakeClaimer{}
	out := make(chan model.Job, 1000)

	start(t, c, out, Config{}) // zero config

	deadline := time.Now().Add(3 * time.Second)
	for len(c.Limits()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if limits := c.Limits(); len(limits) == 0 || limits[0] != defaultBatchSize {
		t.Errorf("limit = %v, want the default batch size %d", limits, defaultBatchSize)
	}
}
