package coordinator

import (
	"testing"
	"time"
)

func TestLAD021_LadderRequestBoundLeavesTimeToRecover(t *testing.T) {
	// 90 seconds was the API-transport sizing. Codex-exec turns measure
	// 60-116s routinely (each spawns a fresh CLI process), so a 90s bound
	// killed real, converging turns; providers.DefaultRequestTimeout was
	// deliberately raised to five minutes for that transport era. What
	// LAD-021 still owes is the ceiling: one request must not be able to
	// consume more than a single stage's five-minute wall
	// (agentLoopWallClock), so recovery always has a bound to recover
	// inside.
	if ladderModelRequestTimeout != 5*time.Minute {
		t.Fatalf("ladder request timeout = %s, want the codex-era 5m bound",
			ladderModelRequestTimeout)
	}
	if ladderModelRequestTimeout > 5*time.Minute {
		t.Fatalf("one ladder request may consume more than a stage wall: %s",
			ladderModelRequestTimeout)
	}
}
