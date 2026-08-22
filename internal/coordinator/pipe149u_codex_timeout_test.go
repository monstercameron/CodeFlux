package coordinator

import (
	"testing"
	"time"
)

// PIPE-149u. The ladder's per-turn bound follows the configured transport.

func TestPIPE149u_TheApiTransportKeepsItsFiveMinuteBound(t *testing.T) {
	t.Setenv(ModelTransportEnvironment, "")
	if got := ladderRequestTimeout(); got != ladderModelRequestTimeout {
		t.Fatalf("the metered API transport must keep the product's own bound, got %s", got)
	}
	if ladderModelRequestTimeout != 5*time.Minute {
		t.Fatalf("the API bound is no longer the shipped five minutes, got %s", ladderModelRequestTimeout)
	}
}

func TestPIPE149u_TheCodexTransportGetsALongerBound(t *testing.T) {
	t.Setenv(ModelTransportEnvironment, "codex-exec")
	got := ladderRequestTimeout()
	if got != ladderCodexRequestTimeout {
		t.Fatalf("codex-exec must use its own bound, got %s", got)
	}
	if got <= ladderModelRequestTimeout {
		t.Fatal("a bound no longer than the API's would not fix the case it exists for: " +
			"rung 151 pass 15 lost a complete six-phase frontier to a 5m0s turn deadline")
	}
}

// A misspelled transport must fall back to the API bound rather than silently
// granting the longer one.
func TestPIPE149u_AnUnrecognisedTransportKeepsTheApiBound(t *testing.T) {
	for _, raw := range []string{"codex", "codexexec", "responses", "  "} {
		t.Setenv(ModelTransportEnvironment, raw)
		if got := ladderRequestTimeout(); got != ladderModelRequestTimeout {
			t.Fatalf("%q must not be read as codex-exec, got %s", raw, got)
		}
	}
}
