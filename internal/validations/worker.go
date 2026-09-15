package validations

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// Worker runs pipeline jobs in-process (PRD v3.1 §5: Render free tier is a
// single web service; there is no background job runner). Jobs survive
// per-request cancellation: each run gets a context derived from the server
// lifecycle context, not from the HTTP request.
type Worker struct {
	svc    *Service
	base   context.Context
	sem    chan struct{}
	queued atomic.Int64
	wg     sync.WaitGroup
}

// NewWorker builds a pool with the given concurrency (default 4).
func NewWorker(svc *Service, baseCtx context.Context, concurrency int) *Worker {
	if concurrency <= 0 {
		concurrency = 4
	}
	return &Worker{svc: svc, base: baseCtx, sem: make(chan struct{}, concurrency)}
}

// Job is one queued validation run. Revalidation, when set, routes the
// job to the re-validation path (parent queries, windowed fetch, delta).
type Job struct {
	ID           string
	Idea         string
	Context      string
	Depth        string
	Revalidation *RevalidationOpts
}

// Enqueue schedules a run. It never blocks on the job itself; the pool
// bounds parallelism, and queued jobs simply wait on the semaphore.
func (w *Worker) Enqueue(job Job) {
	w.queued.Add(1)
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		w.queued.Add(-1)

		ctx, cancel := context.WithTimeout(w.base, 5*time.Minute)
		defer cancel()

		w.sem <- struct{}{}
		defer func() { <-w.sem }()

		start := time.Now()
		var err error
		if job.Revalidation != nil {
			err = w.svc.revalidate(ctx, job.ID, job, *job.Revalidation)
		} else {
			err = w.svc.Run(ctx, job.ID, job.Idea, job.Context, job.Depth)
		}
		if err != nil {
			// Run already persisted the failure state (INV-7); log for ops.
			log.Printf("worker: validation %s failed after %s: %v", job.ID, time.Since(start).Round(time.Second), err)
			return
		}
		log.Printf("worker: validation %s completed in %s", job.ID, time.Since(start).Round(time.Second))
	}()
}

// QueueDepth reports jobs accepted but not yet started.
func (w *Worker) QueueDepth() int64 { return w.queued.Load() }

// Drain waits for all in-flight and queued jobs (used at shutdown), logging
// the remaining queue depth first (design doc §7: loud shutdown log).
func (w *Worker) Drain(timeout time.Duration) {
	if depth := w.QueueDepth(); depth > 0 {
		log.Printf("worker: draining %d queued job(s)", depth)
	}
	done := make(chan struct{})
	go func() { w.wg.Wait(); close(done) }()
	select {
	case <-done:
		log.Println("worker: drained cleanly")
	case <-time.After(timeout):
		log.Printf("worker: DRAIN TIMEOUT after %s — jobs may be left incomplete", timeout)
	}
}
