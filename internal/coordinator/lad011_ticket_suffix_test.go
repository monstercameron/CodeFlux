package coordinator

import "testing"

func TestLAD011_RerunSuffixProducesStableDistinctTickets(t *testing.T) {
	first, err := ladderTicket("rung-4", "coverage-fix-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := ladderTicket("rung-4", "coverage-fix-2")
	if err != nil {
		t.Fatal(err)
	}
	if first != "rung-4-coverage-fix-1" || second != "rung-4-coverage-fix-2" || first == second {
		t.Fatalf("rerun tickets = %q and %q", first, second)
	}
	plain, err := ladderTicket("rung-4", "")
	if err != nil || plain != "rung-4" {
		t.Fatalf("default ticket = %q, error=%v", plain, err)
	}
}

func TestLAD011_RerunSuffixRejectsUnboundedOrUnsafeText(t *testing.T) {
	for _, suffix := range []string{"line\nbreak", `..\escape`, "slash/path", string(make([]byte, 41))} {
		if _, err := ladderTicket("rung-4", suffix); err == nil {
			t.Errorf("unsafe suffix %q was accepted", suffix)
		}
	}
}
