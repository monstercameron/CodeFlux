package coordinator

import (
	"context"
	"testing"
	"time"
)

// TestAnAttemptCannotSpendTheTimeReservedForItselfAndFinalisation reproduces
// the Rung 31 cutoff: a three-minute attempt was allowed to start whenever at
// least one finalisation minute remained, so it could consume the deadline
// before the ledger and completion transition were written.
func TestAnAttemptCannotSpendTheTimeReservedForItselfAndFinalisation(t *testing.T) {
	tooShort, cancelTooShort := context.WithDeadline(
		context.Background(), time.Now().Add(attemptStartReserve()-time.Minute),
	)
	defer cancelTooShort()
	if short, _ := tooLateToStartAnAttempt(tooShort); !short {
		t.Fatal("an attempt started without enough time for its own bound and finalisation")
	}

	enough, cancelEnough := context.WithDeadline(
		context.Background(), time.Now().Add(attemptStartReserve()+time.Minute),
	)
	defer cancelEnough()
	if short, _ := tooLateToStartAnAttempt(enough); short {
		t.Fatal("an attempt with its full bound and finalisation reserve was refused")
	}
}
