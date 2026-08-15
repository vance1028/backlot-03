package pipeline_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"backlot/internal/pipeline"
)

// recorder records the jobs it is asked to execute, in order.
type recorder struct {
	mu   sync.Mutex
	seen []string
	fail map[string]error
}

func newRecorder() *recorder {
	return &recorder{fail: map[string]error{}}
}

func (r *recorder) Execute(_ context.Context, job pipeline.Job) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, job.ID)
	return r.fail[job.ID]
}

func (r *recorder) executed() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.seen))
	copy(out, r.seen)
	return out
}

func batch(ids ...string) []pipeline.Job {
	out := make([]pipeline.Job, 0, len(ids))
	for _, id := range ids {
		out = append(out, pipeline.Job{ID: id, Kind: "progress", Target: "Z-" + id})
	}
	return out
}

// TestRunnerRunsEveryBatchOfItsLifetime checks that one runner can be used for
// several batches in a row: a runner is a long lived component of the production
// office and every call to Run is an independent batch.
func TestRunnerRunsEveryBatchOfItsLifetime(t *testing.T) {
	handler := newRecorder()
	runner := pipeline.New(handler, pipeline.Config{
		Workers:     1,
		MaxAttempts: 1,
		Budget:      time.Minute,
	})

	batches := [][]pipeline.Job{
		batch("a1", "a2"),
		batch("b1", "b2"),
		batch("c1"),
	}
	for index, jobs := range batches {
		summary, err := runner.Run(context.Background(), jobs)
		if err != nil {
			t.Fatalf("batch %d: %v", index+1, err)
		}
		if summary.Total != len(jobs) {
			t.Fatalf("batch %d: total = %d, want %d", index+1, summary.Total, len(jobs))
		}
		if summary.Executed != len(jobs) || summary.Succeeded != len(jobs) {
			t.Fatalf("batch %d: summary = %+v, want every job executed", index+1, summary)
		}
		if summary.Skipped != 0 {
			t.Fatalf("batch %d: skipped = %d, want 0", index+1, summary.Skipped)
		}
		if summary.Aborted {
			t.Fatalf("batch %d: aborted = true, want false", index+1)
		}
	}

	want := []string{"a1", "a2", "b1", "b2", "c1"}
	if got := handler.executed(); !reflect.DeepEqual(got, want) {
		t.Fatalf("executed %v, want %v", got, want)
	}
}

// TestRunnerWithoutBudgetRunsEveryBatch is the same check for a runner that has
// no time budget of its own.
func TestRunnerWithoutBudgetRunsEveryBatch(t *testing.T) {
	handler := newRecorder()
	runner := pipeline.New(handler, pipeline.Config{Workers: 2, MaxAttempts: 1})

	for round := 1; round <= 3; round++ {
		summary, err := runner.Run(context.Background(), batch("j1", "j2"))
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if summary.Succeeded != 2 {
			t.Fatalf("round %d: succeeded = %d, want 2", round, summary.Succeeded)
		}
	}
	if got := len(handler.executed()); got != 6 {
		t.Fatalf("executed %d jobs in total, want 6", got)
	}
}

// TestCancelledBatchDoesNotPoisonTheNextOne checks that giving up on one batch
// leaves the runner usable for the next one.
func TestCancelledBatchDoesNotPoisonTheNextOne(t *testing.T) {
	handler := newRecorder()
	runner := pipeline.New(handler, pipeline.Config{
		Workers:     1,
		MaxAttempts: 1,
		Budget:      time.Minute,
	})

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	summary, err := runner.Run(cancelled, batch("x1", "x2"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled batch: err = %v, want context.Canceled", err)
	}
	if summary.Executed != 0 || !summary.Aborted {
		t.Fatalf("cancelled batch: summary = %+v, want nothing executed and aborted", summary)
	}
	if got := handler.executed(); len(got) != 0 {
		t.Fatalf("cancelled batch executed %v, want nothing", got)
	}

	summary, err = runner.Run(context.Background(), batch("y1", "y2"))
	if err != nil {
		t.Fatalf("batch after a cancelled one: %v", err)
	}
	if summary.Succeeded != 2 {
		t.Fatalf("batch after a cancelled one: summary = %+v, want two succeeded jobs", summary)
	}
	if want := []string{"y1", "y2"}; !reflect.DeepEqual(handler.executed(), want) {
		t.Fatalf("executed %v, want %v", handler.executed(), want)
	}
}

// TestEachBatchGetsItsOwnDeadline checks that the deadline of a batch is derived
// from the context of that call.
func TestEachBatchGetsItsOwnDeadline(t *testing.T) {
	deadlines := make([]time.Time, 0, 2)
	var mu sync.Mutex
	runner := pipeline.New(pipeline.HandlerFunc(func(ctx context.Context, _ pipeline.Job) error {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("the job context has no deadline, want the batch budget")
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		deadlines = append(deadlines, deadline)
		return nil
	}), pipeline.Config{Workers: 1, MaxAttempts: 1, Budget: time.Hour})

	if _, err := runner.Run(context.Background(), batch("first")); err != nil {
		t.Fatalf("first batch: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, err := runner.Run(context.Background(), batch("second")); err != nil {
		t.Fatalf("second batch: %v", err)
	}

	if len(deadlines) != 2 {
		t.Fatalf("recorded %d deadlines, want 2", len(deadlines))
	}
	if !deadlines[1].After(deadlines[0]) {
		t.Fatalf("the second batch reuses the deadline of the first: %s and %s",
			deadlines[0], deadlines[1])
	}
}

// TestBatchesKeepTheirOwnResults checks that the report of a batch only covers
// the jobs of that batch.
func TestBatchesKeepTheirOwnResults(t *testing.T) {
	handler := newRecorder()
	handler.fail["b2"] = errors.New("blueprint service unreachable")
	runner := pipeline.New(handler, pipeline.Config{Workers: 1, MaxAttempts: 1, Budget: time.Minute})

	first, err := runner.Run(context.Background(), batch("a1", "a2"))
	if err != nil {
		t.Fatalf("first batch: %v", err)
	}
	if len(first.Results) != 2 || first.Failed != 0 {
		t.Fatalf("first batch = %+v, want two clean results", first)
	}

	second, err := runner.Run(context.Background(), batch("b1", "b2"))
	if err != nil {
		t.Fatalf("second batch: %v", err)
	}
	if len(second.Results) != 2 {
		t.Fatalf("second batch results = %d, want 2", len(second.Results))
	}
	if second.Succeeded != 1 || second.Failed != 1 {
		t.Fatalf("second batch = %+v, want one success and one failure", second)
	}
	if second.Results[1].JobID != "b2" || second.Results[1].Outcome != pipeline.OutcomeRetryExhausted {
		t.Fatalf("second batch result = %+v, want b2 to have run out of attempts", second.Results[1])
	}
}
