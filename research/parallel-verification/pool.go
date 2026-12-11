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
func Check(items, workers int, verify func(index int) (bool, error)) ([]Result, error) {
	if items < 0 || items > maxItems || workers < 1 || workers > maxWorkers || verify == nil {
		return nil, fmt.Errorf("invalid lab batch: at most %d items and 1-%d workers", maxItems, maxWorkers)
	}
	out := make([]Result, items)
	run := func(i int) {
		ok, err := verify(i)
		out[i] = Result{Accepted: ok && err == nil, Err: err}
	}
	if items < 2 || workers == 1 {
		for i := 0; i < items; i++ {
			run(i)
		}
		return out, nil
	}
	if workers > items {
		workers = items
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
	for i := 0; i < items; i++ {
		idx <- i
	}
	close(idx)
	wg.Wait()
	return out, nil
}
