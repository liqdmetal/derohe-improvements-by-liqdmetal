package lab

import (
	"fmt"
	"sync"
)

const (
	maxItems   = 1024
	maxWorkers = 32
)

type Result struct {
	Accepted bool
	Err      error
}

// Check evaluates a batch in input order, preserving each verifier outcome.
// Jobs must have independent mutable state, and verify must be safe to call
// concurrently when workers > 1. This research helper is not wired into DERO.
func Check[T any](jobs []T, workers int, verify func(T) (bool, error)) ([]Result, error) {
	if len(jobs) > maxItems || workers < 1 || workers > maxWorkers || verify == nil {
		return nil, fmt.Errorf("invalid lab batch: at most %d items and 1-%d workers", maxItems, maxWorkers)
	}
	out := make([]Result, len(jobs))
	run := func(i int) {
		ok, err := verify(jobs[i])
		out[i] = Result{Accepted: ok && err == nil, Err: err}
	}
	if len(jobs) < 2 || workers == 1 {
		for i := range jobs {
			run(i)
		}
		return out, nil
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}
	idx := make(chan int)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for j := range idx {
				run(j)
			}
		}()
	}
	for i := range jobs {
		idx <- i
	}
	close(idx)
	wg.Wait()
	return out, nil
}
