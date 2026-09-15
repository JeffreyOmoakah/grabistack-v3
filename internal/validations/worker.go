package validations

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// ErrQueueFull is returned by Enqueue when the bounded queue is full
// (audit H-3): the handler turns it into 429 so callers back off instead of
// the server ballooning memory on unbounded goroutines.
var ErrQueueFull = errors.New("validations: worker queue full")

// Worker runs pipeline jobs in-process (PRD v3.1 §5: Render free tier is a
// single web service; there is no background job runner). Jobs survive
// per-request cancellation: each run gets a context derived from the server
// lifecycle context, not from the HTTP request.
//
// Audit H-3 hardening: a fixed pool of workers drains a bounded channel —
// no goroutine-per-job. Enqueue returns ErrQueueFull when the queue is at
// capacity, and a panic in a job is recovered and persisted as a failed
// run instead of killing the whole process.
type Worker struct {
	svc    *Service
	base   context.Context
	jobs   chan Job
	queued atomic.Int64
	wg     sync.WaitGroup
	start  sync.Once
}

// NewWorker builds a fixed-size pool draining a bounded queue
// (capacity = 8 * concurrency).
func NewWorker(svc *Service, baseCtx context.Context, concurrency int) *Worker {
	if concurrency <= 0 {
		concurrency = 4
	}
	return &Worker{
		svc:  svc,
		base: baseCtx,
		jobs: make(chan Job, concurrency*8),
	}
}

// Start launches the worker goroutines. Safe to call once; subsequent calls
// are no-ops (Enqueue starts the pool lazily when Start was never called).
func (w *Worker) Start() {
	w.start.Do(w.startPool)
}

func (w *Worker) startPool() {
	concurrency := cap(w.jobs) / 8
	for i := 0; i < concurrency; i++ {
		w.wg.Add(1)
		go w.loop()
	}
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

// Enqueue schedules a run. It is non-blocking: when the bounded queue is
// full it returns ErrQueueFull and the caller responds 429 (audit H-3:
// backpressure instead of unbounded memory).
func (w *Worker) Enqueue(job Job) error {
	w.start.Do(w.startPool) // lazy start when Start was never called
	select {
	case w.jobs <- job:
		w.queued.Add(1)
		return nil
	default:
		return ErrQueueFull
	}
}

func (w *Worker) loop() {
	defer w.wg.Done()
	for job := range w.jobs {
		w.queued.Add(-1)
		w.run(job)
	}
}

func (w *Worker) run(job Job) {
	defer func() {
		// A panic in the pipeline must persist a failed run, not kill the
		// process (audit H-3). The recovery path is itself defensive: with a
		// nil store (unit-test edge) it must not panic again.
		if rec := recover(); rec != nil {
			log.Printf("worker: PANIC in validation %s: %v", job.ID, rec)
			if w.svc == nil || w.svc.store == nil {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := w.svc.fail(ctx, job.ID, "internal error while processing this validation"); err != nil {
				log.Printf("worker: validation %s panic-persist failed: %v", job.ID, err)
			}
		}
	}()

	ctx, cancel := context.WithTimeout(w.base, 5*time.Minute)
	defer cancel()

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
}

// QueueDepth reports jobs accepted but not yet started.
func (w *Worker) QueueDepth() int64 { return w.queued.Load() }

// Capacity reports how many jobs the queue can still accept.
func (w *Worker) Capacity() int { return cap(w.jobs) - len(w.jobs) }

// Drain closes the queue and waits for all in-flight and queued jobs (used
// at shutdown), logging the remaining queue depth first (design doc §7).
func (w *Worker) Drain(timeout time.Duration) {
	if depth := w.QueueDepth(); depth > 0 {
		log.Printf("worker: draining %d queued job(s)", depth)
	}
	close(w.jobs)
	done := make(chan struct{})
	go func() { w.wg.Wait(); close(done) }()
	select {
	case <-done:
		log.Println("worker: drained cleanly")
	case <-time.After(timeout):
		log.Printf("worker: DRAIN TIMEOUT after %s — jobs may be left incomplete", timeout)
	}
}
