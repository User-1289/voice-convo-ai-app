// Package worker runs background jobs (memory writes, logging) off the
// conversation path. Jobs outlive the session that queued them.
package worker

import (
	"context"
	"log"
	"sync"
	"time"
)

type Job func(ctx context.Context) error

type Pool struct {
	jobs chan namedJob
	wg   sync.WaitGroup
}

type namedJob struct {
	name string
	fn   Job
}

func New(workers, queue int) *Pool {
	p := &Pool{jobs: make(chan namedJob, queue)}
	for range workers {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for j := range p.jobs {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				if err := j.fn(ctx); err != nil {
					log.Printf("job %s failed: %v", j.name, err)
				}
				cancel()
			}
		}()
	}
	return p
}

// Submit queues a job without blocking. If the queue is full, the job is dropped.
func (p *Pool) Submit(name string, fn Job) {
	select {
	case p.jobs <- namedJob{name, fn}:
	default:
		log.Printf("job queue full, dropping %s", name)
	}
}

// Close stops accepting jobs and waits for queued ones, up to timeout.
func (p *Pool) Close(timeout time.Duration) {
	close(p.jobs)
	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
		log.Printf("worker pool: timed out waiting for jobs")
	}
}
