package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"backlot/internal/errs"
	"backlot/internal/pipeline"
)

func TestPlanJobsSortsAndNumbers(t *testing.T) {
	jobs := pipeline.PlanJobs("progress", []string{"Z-MIDEAST", "Z-DESERT", "Z-OLDPORT"})
	if len(jobs) != 3 {
		t.Fatalf("jobs = %d, want 3", len(jobs))
	}
	want := []struct{ id, target string }{
		{"progress-001", "Z-DESERT"},
		{"progress-002", "Z-MIDEAST"},
		{"progress-003", "Z-OLDPORT"},
	}
	for i, expected := range want {
		if jobs[i].ID != expected.id || jobs[i].Target != expected.target {
			t.Fatalf("job %d = %+v, want %+v", i, jobs[i], expected)
		}
		if jobs[i].Kind != "progress" {
			t.Fatalf("job %d kind = %q, want progress", i, jobs[i].Kind)
		}
	}
	if len(pipeline.PlanJobs("progress", nil)) != 0 {
		t.Fatal("planning without targets must produce no jobs")
	}
}

func TestRunWithoutJobsIsANoOp(t *testing.T) {
	runner := pipeline.New(pipeline.HandlerFunc(func(context.Context, pipeline.Job) error {
		t.Fatal("the handler must not be called")
		return nil
	}), pipeline.Config{})

	summary, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if summary.Total != 0 || summary.Executed != 0 {
		t.Fatalf("summary = %+v, want an empty batch", summary)
	}
}

func TestRunWithoutHandlerIsRejected(t *testing.T) {
	runner := pipeline.New(nil, pipeline.Config{})
	if _, err := runner.Run(context.Background(), batch("j1")); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("err = %v, want invalid", err)
	}
}

func TestPermanentFailuresAreNotRetried(t *testing.T) {
	attempts := 0
	runner := pipeline.New(pipeline.HandlerFunc(func(context.Context, pipeline.Job) error {
		attempts++
		return fmt.Errorf("zone is gone: %w", errs.ErrNotFound)
	}), pipeline.Config{Workers: 1, MaxAttempts: 5})

	summary, err := runner.Run(context.Background(), batch("j1"))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if attempts != 1 {
		t.Fatalf("handler attempts = %d, want 1", attempts)
	}
	if summary.Results[0].Outcome != pipeline.OutcomePermanent {
		t.Fatalf("outcome = %q, want permanent", summary.Results[0].Outcome)
	}
	if summary.Failed != 1 || summary.Succeeded != 0 {
		t.Fatalf("summary = %+v, want one failed job", summary)
	}
}

func TestRetryableFailuresAreRetriedUpToTheLimit(t *testing.T) {
	attempts := 0
	runner := pipeline.New(pipeline.HandlerFunc(func(context.Context, pipeline.Job) error {
		attempts++
		return errors.New("blueprint service unreachable")
	}), pipeline.Config{Workers: 1, MaxAttempts: 3})

	summary, err := runner.Run(context.Background(), batch("j1"))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if attempts != 3 {
		t.Fatalf("handler attempts = %d, want 3", attempts)
	}
	if summary.Results[0].Outcome != pipeline.OutcomeRetryExhausted {
		t.Fatalf("outcome = %q, want retry_exhausted", summary.Results[0].Outcome)
	}
	if summary.Results[0].Attempts != 3 {
		t.Fatalf("reported attempts = %d, want 3", summary.Results[0].Attempts)
	}
}

func TestRetryableFailureThatRecoversIsReportedAsDone(t *testing.T) {
	attempts := 0
	runner := pipeline.New(pipeline.HandlerFunc(func(context.Context, pipeline.Job) error {
		attempts++
		if attempts < 3 {
			return errors.New("temporary glitch")
		}
		return nil
	}), pipeline.Config{Workers: 1, MaxAttempts: 4})

	summary, err := runner.Run(context.Background(), batch("j1"))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if summary.Results[0].Outcome != pipeline.OutcomeDone {
		t.Fatalf("outcome = %q, want done", summary.Results[0].Outcome)
	}
	if summary.Results[0].Attempts != 3 || summary.Results[0].Err != "" {
		t.Fatalf("result = %+v, want three attempts and no error", summary.Results[0])
	}
}

func TestResultsAreSortedByJobID(t *testing.T) {
	runner := pipeline.New(pipeline.HandlerFunc(func(context.Context, pipeline.Job) error {
		return nil
	}), pipeline.Config{Workers: 4, MaxAttempts: 1})

	summary, err := runner.Run(context.Background(), batch("j9", "j1", "j5", "j3"))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	want := []string{"j1", "j3", "j5", "j9"}
	got := make([]string, 0, len(summary.Results))
	for _, res := range summary.Results {
		got = append(got, res.JobID)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
}

func TestParallelWorkersExecuteEveryJobExactlyOnce(t *testing.T) {
	handler := newRecorder()
	runner := pipeline.New(handler, pipeline.Config{Workers: 4, MaxAttempts: 1})

	jobs := batch("j1", "j2", "j3", "j4", "j5", "j6", "j7", "j8")
	summary, err := runner.Run(context.Background(), jobs)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if summary.Succeeded != len(jobs) {
		t.Fatalf("succeeded = %d, want %d", summary.Succeeded, len(jobs))
	}
	counts := map[string]int{}
	for _, id := range handler.executed() {
		counts[id]++
	}
	for _, job := range jobs {
		if counts[job.ID] != 1 {
			t.Fatalf("job %s executed %d times, want 1", job.ID, counts[job.ID])
		}
	}
}

func TestExpiredDeadlineStopsTheBatchBeforeItStarts(t *testing.T) {
	handler := newRecorder()
	runner := pipeline.New(handler, pipeline.Config{Workers: 2, MaxAttempts: 1, Budget: time.Minute})

	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	summary, err := runner.Run(ctx, batch("j1", "j2"))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if len(handler.executed()) != 0 {
		t.Fatalf("handler executed %v, want nothing", handler.executed())
	}
	if summary.Skipped != 2 || !summary.Aborted {
		t.Fatalf("summary = %+v, want two skipped jobs and an abort", summary)
	}
}

func TestHandlerSeesTheBatchContext(t *testing.T) {
	type key string
	var seen any
	runner := pipeline.New(pipeline.HandlerFunc(func(ctx context.Context, _ pipeline.Job) error {
		seen = ctx.Value(key("batch"))
		return nil
	}), pipeline.Config{Workers: 1, MaxAttempts: 1})

	ctx := context.WithValue(context.Background(), key("batch"), "b-77")
	if _, err := runner.Run(ctx, batch("j1")); err != nil {
		t.Fatalf("run: %v", err)
	}
	if seen != "b-77" {
		t.Fatalf("context value seen by the handler = %v, want b-77", seen)
	}
}
