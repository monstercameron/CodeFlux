package coordinator

import (
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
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
	if got.MaximumWallClock != agentLoopWallClock() {
		t.Fatalf("attempt wall clock = %s, want 3m", got.MaximumWallClock)
	}
	settings := pipeline.DefaultSettings()
	convergingAllowance := settings.MaximumAttempts + settings.MaximumAttempts/2
	needed := got.MaximumWallClock*time.Duration(convergingAllowance) +
		finalisationReserve
	if needed >= defaultAgentRunTimeout {
		t.Fatalf("the converging allowance consumes task deadline: %s >= %s",
			needed, defaultAgentRunTimeout)
	}
}
