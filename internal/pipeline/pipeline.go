// Package pipeline runs the batch jobs of the production office: rendering call
// sheets, exporting blueprints and refreshing the box office wall.
//
// Every batch gets its own time budget, derived from the context the caller
// hands to Run.
package pipeline

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"backlot/internal/errs"
)

// Job is one unit of work in a batch.
type Job struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Target string `json:"target"`
}

// Handler executes a single job.
type Handler interface {
	Execute(ctx context.Context, job Job) error
}

// HandlerFunc adapts a function to Handler.
type HandlerFunc func(ctx context.Context, job Job) error

// Execute implements Handler.
func (f HandlerFunc) Execute(ctx context.Context, job Job) error { return f(ctx, job) }

// Outcome is the terminal state of a job inside one batch.
type Outcome string

// Job outcomes.
const (
	OutcomeDone           Outcome = "done"
	OutcomePermanent      Outcome = "permanent"
	OutcomeRetryExhausted Outcome = "retry_exhausted"
	OutcomeAborted        Outcome = "aborted"
	OutcomeSkipped        Outcome = "skipped"
)

// JobResult is the per job report of one batch.
type JobResult struct {
	JobID    string  `json:"job_id"`
	Outcome  Outcome `json:"outcome"`
	Attempts int     `json:"attempts"`
	Err      string  `json:"error,omitempty"`
}

// Summary is the batch level report of one Run.
type Summary struct {
	Total     int         `json:"total"`
	Executed  int         `json:"executed"`
	Succeeded int         `json:"succeeded"`
	Failed    int         `json:"failed"`
	Skipped   int         `json:"skipped"`
	Aborted   bool        `json:"aborted"`
	Results   []JobResult `json:"results"`
}

// Config configures a Runner.
type Config struct {
	// Workers is the maximum number of jobs executed at the same time.
	Workers int
	// MaxAttempts bounds how often a retryable failure is retried.
	MaxAttempts int
	// Backoff is the pause between two attempts of the same job.
	Backoff time.Duration
	// Budget bounds the wall clock time of one batch. A zero budget means the
	// batch is only bounded by the context of the caller.
	Budget time.Duration
}

// withDefaults fills in the shipped defaults.
func (c Config) withDefaults() Config {
	if c.Workers < 1 {
		c.Workers = 1
	}
	if c.MaxAttempts < 1 {
		c.MaxAttempts = 1
	}
	if c.Backoff < 0 {
		c.Backoff = 0
	}
	if c.Budget < 0 {
		c.Budget = 0
	}
	return c
}

// Runner executes batches of jobs.
//
// A Runner is reusable: every call to Run is an independent batch with its own
// time budget.
type Runner struct {
	handler Handler
	cfg     Config
	// ctx bounds the batches of this runner.
	ctx    context.Context
	cancel context.CancelFunc
}

// New builds a runner.
func New(handler Handler, cfg Config) *Runner {
	return &Runner{handler: handler, cfg: cfg.withDefaults()}
}

// batchContext returns the context that bounds a batch, deriving it from the
// context of the caller the first time it is needed.
func (r *Runner) batchContext(parent context.Context) (context.Context, context.CancelFunc) {
	if r.ctx == nil {
		if r.cfg.Budget <= 0 {
			r.ctx, r.cancel = context.WithCancel(parent)
		} else {
			r.ctx, r.cancel = context.WithTimeout(parent, r.cfg.Budget)
		}
	}
	return r.ctx, r.cancel
}

// Run executes every job of a batch and reports the outcome.
func (r *Runner) Run(parent context.Context, jobs []Job) (Summary, error) {
	summary := Summary{Total: len(jobs), Results: []JobResult{}}
	if r.handler == nil {
		return summary, fmt.Errorf("pipeline: no handler configured: %w", errs.ErrInvalid)
	}
	if len(jobs) == 0 {
		return summary, nil
	}
	if err := parent.Err(); err != nil {
		summary.Aborted = true
		summary.Skipped = summary.Total
		return summary, err
	}

	ctx, cancel := r.batchContext(parent)
	defer cancel()

	workers := r.cfg.Workers
	if workers > len(jobs) {
		workers = len(jobs)
	}

	queue := make(chan Job)
	results := make(chan JobResult, len(jobs))

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.work(ctx, queue, results)
		}()
	}

	go func() {
		defer close(queue)
		for _, job := range jobs {
			select {
			case <-ctx.Done():
				return
			case queue <- job:
			}
		}
	}()

	wg.Wait()
	close(results)

	for res := range results {
		summary.Results = append(summary.Results, res)
		switch res.Outcome {
		case OutcomeDone:
			summary.Executed++
			summary.Succeeded++
		case OutcomePermanent, OutcomeRetryExhausted, OutcomeAborted:
			summary.Executed++
			summary.Failed++
		}
	}
	summary.Skipped = summary.Total - summary.Executed
	sort.Slice(summary.Results, func(i, j int) bool {
		return summary.Results[i].JobID < summary.Results[j].JobID
	})

	if err := ctx.Err(); err != nil {
		summary.Aborted = true
		return summary, err
	}
	return summary, nil
}

// work pulls jobs off the queue until it is closed or the batch is stopped.
func (r *Runner) work(ctx context.Context, queue <-chan Job, results chan<- JobResult) {
	for job := range queue {
		if err := ctx.Err(); err != nil {
			results <- JobResult{JobID: job.ID, Outcome: OutcomeSkipped, Err: err.Error()}
			continue
		}
		results <- r.attempt(ctx, job)
	}
}

// attempt runs one job, retrying retryable failures up to MaxAttempts times.
func (r *Runner) attempt(ctx context.Context, job Job) JobResult {
	res := JobResult{JobID: job.ID}
	for attempt := 1; attempt <= r.cfg.MaxAttempts; attempt++ {
		res.Attempts = attempt
		err := r.handler.Execute(ctx, job)
		if err == nil {
			res.Outcome = OutcomeDone
			res.Err = ""
			return res
		}
		res.Err = err.Error()
		if errs.Permanent(err) {
			res.Outcome = OutcomePermanent
			return res
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			res.Outcome = OutcomeAborted
			return res
		}
		if attempt < r.cfg.MaxAttempts && r.cfg.Backoff > 0 {
			if !sleep(ctx, r.cfg.Backoff) {
				res.Outcome = OutcomeAborted
				return res
			}
		}
	}
	res.Outcome = OutcomeRetryExhausted
	return res
}

// sleep waits for d and reports whether the wait completed.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// PlanJobs builds one job of the given kind per target, ordered by target.
func PlanJobs(kind string, targets []string) []Job {
	ordered := make([]string, len(targets))
	copy(ordered, targets)
	sort.Strings(ordered)
	jobs := make([]Job, 0, len(ordered))
	for i, target := range ordered {
		jobs = append(jobs, Job{
			ID:     fmt.Sprintf("%s-%03d", kind, i+1),
			Kind:   kind,
			Target: target,
		})
	}
	return jobs
}
