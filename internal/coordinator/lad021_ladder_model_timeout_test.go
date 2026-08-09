package coordinator

import (
	"testing"
	"time"
)

func TestLAD021_LadderRequestBoundLeavesTimeToRecover(t *testing.T) {
	if ladderModelRequestTimeout != 90*time.Second {
		t.Fatalf("ladder request timeout = %s, want 90s", ladderModelRequestTimeout)
	}
	if ladderModelRequestTimeout >= 5*time.Minute {
		t.Fatalf("one ladder request may consume the whole latency target: %s",
			ladderModelRequestTimeout)
	}
}
