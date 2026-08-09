package coordinator

import (
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/providers"
)

func TestLAD023_OneAttemptLeavesRoomForConvergence(t *testing.T) {
	limit, err := providers.NewExactAmount("USD", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	got := agentLoopLimits(limit)
	if got.MaximumRounds != 8 || got.MaximumToolCalls != 24 ||
		got.MaximumToolCallsPerRound != 4 {
		t.Fatalf("attempt limits = %d rounds, %d calls, %d calls/round",
			got.MaximumRounds, got.MaximumToolCalls,
			got.MaximumToolCallsPerRound)
	}
	if got.MaximumWallClock != 3*time.Minute {
		t.Fatalf("attempt wall clock = %s, want 3m", got.MaximumWallClock)
	}
	if got.MaximumWallClock*2 >= agentRunTimeout {
		t.Fatalf("two attempts consume task deadline: %s >= %s",
			got.MaximumWallClock*2, agentRunTimeout)
	}
}
