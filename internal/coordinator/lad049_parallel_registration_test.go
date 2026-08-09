package coordinator

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestLAD049_RegistrationPreparationIsBoundedConcurrentAndOrdered(t *testing.T) {
	const candidatesCount = maximumRegistrationPreparationWorkers + 2
	candidates := make([]registrationCandidate, candidatesCount)
	releases := make(map[string]chan struct{}, candidatesCount)
	for index := range candidates {
		name := fmt.Sprintf("atom-%02d", index)
		candidates[index].function.Name = name
		releases[name] = make(chan struct{})
	}

	started := make(chan string, candidatesCount)
	var active atomic.Int32
	var maximum atomic.Int32
	done := make(chan []preparedRegistration, 1)
	go func() {
		done <- prepareRegistrationsConcurrently(context.Background(), candidates,
			func(_ context.Context, candidate registrationCandidate) preparedRegistration {
				now := active.Add(1)
				for previous := maximum.Load(); now > previous &&
					!maximum.CompareAndSwap(previous, now); previous = maximum.Load() {
				}
				name := candidate.function.Name
				started <- name
				<-releases[name]
				active.Add(-1)
				return preparedRegistration{record: registrationRecord{Name: name}}
			})
	}()

	firstWave := make([]string, 0, maximumRegistrationPreparationWorkers)
	for len(firstWave) < maximumRegistrationPreparationWorkers {
		select {
		case name := <-started:
			firstWave = append(firstWave, name)
		case <-time.After(time.Second):
			t.Fatal("registration preparations did not overlap")
		}
	}
	select {
	case name := <-started:
		t.Fatalf("preparation exceeded its %d-worker bound: %s also started",
			maximumRegistrationPreparationWorkers, name)
	case <-time.After(25 * time.Millisecond):
	}
	for index := len(firstWave) - 1; index >= 0; index-- {
		close(releases[firstWave[index]])
	}
	for remaining := 0; remaining < candidatesCount-len(firstWave); remaining++ {
		select {
		case name := <-started:
			close(releases[name])
		case <-time.After(time.Second):
			t.Fatal("a queued registration preparation never started")
		}
	}

	var results []preparedRegistration
	select {
	case results = <-done:
	case <-time.After(time.Second):
		t.Fatal("registration preparation did not finish")
	}
	if maximum.Load() < 2 {
		t.Fatalf("registration remained serial: maximum concurrency %d", maximum.Load())
	}
	if maximum.Load() > maximumRegistrationPreparationWorkers {
		t.Fatalf("registration used %d workers, bound is %d",
			maximum.Load(), maximumRegistrationPreparationWorkers)
	}
	for index, result := range results {
		want := candidates[index].function.Name
		if result.record.Name != want {
			t.Fatalf("result %d = %q after out-of-order completion, want %q",
				index, result.record.Name, want)
		}
	}
}
