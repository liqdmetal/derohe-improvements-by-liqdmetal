package lab

import (
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestMatchesSequentialAndKeepsErrors(t *testing.T) {
	jobs := []int{8, 2, 7, 3, 1, 0}
	noResult := errors.New("synthetic adapter error")
	test := func(x int) (bool, error) {
		if x == 3 {
			return true, noResult
		}
		return x%2 == 0, nil
	}
	a, err := Check(jobs, 1, test)
	if err != nil {
		t.Fatal(err)
	}
	for _, workers := range []int{2, 4, 32} {
		b, err := Check(jobs, workers, test)
		if err != nil || !reflect.DeepEqual(a, b) {
			t.Fatalf("workers=%d: sequential=%v parallel=%v err=%v", workers, a, b, err)
		}
	}
	if a[3].Accepted || !errors.Is(a[3].Err, noResult) {
		t.Fatal("adapter error did not fail closed")
	}
}

func TestEachItemExactlyOnce(t *testing.T) {
	jobs := make([]int, 80)
	seen := make([]int32, len(jobs))
	for i := range jobs {
		jobs[i] = i
	}
	_, err := Check(jobs, 8, func(i int) (bool, error) {
		atomic.AddInt32(&seen[i], 1)
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range seen {
		if n != 1 {
			t.Fatalf("item %d ran %d times", i, n)
		}
	}
}

func TestLimits(t *testing.T) {
	f := func(int) (bool, error) { t.Fatal("invalid batch invoked verifier"); return false, nil }
	if _, err := Check([]int{1}, 33, f); err == nil {
		t.Fatal("expected worker limit")
	}
	if _, err := Check(make([]int, 1025), 1, f); err == nil {
		t.Fatal("expected batch limit")
	}
	if _, err := Check([]int{1}, 1, nil); err == nil {
		t.Fatal("expected nil verifier error")
	}
	if got, err := Check([]int{}, 4, f); err != nil || len(got) != 0 {
		t.Fatal("empty batch failed")
	}
}
