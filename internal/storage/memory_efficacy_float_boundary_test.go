package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// PIPE-148k. The decision was that efficacy readings stay float64 because they
// are reported statistics rather than authoritative currency. A decision
// recorded only as a comment is a decision the next edit can contradict without
// noticing, so these tests make the boundary the comment describes enforceable.

// TestPIPE148k_TheDecisionIsRecordedBesideTheDerivation is the ticket's own
// verify clause: whichever way it landed, the derivation site has to state why
// floats are or are not permitted there.
func TestPIPE148k_TheDecisionIsRecordedBesideTheDerivation(t *testing.T) {
	source, err := os.ReadFile("memory_efficacy.go")
	if err != nil {
		t.Fatalf("read the efficacy derivation: %v", err)
	}
	body := string(source)
	for _, required := range []struct{ fragment, why string }{
		{"PIPE-148k", "the decision is not attributable to the ticket that made it"},
		{"non-authoritative", "the boundary is not stated in the words the rule uses"},
		{"ExactMinorCost", "the reader is not told where authoritative money actually lives"},
	} {
		if !strings.Contains(body, required.fragment) {
			t.Fatalf("the recorded decision omits %q: %s", required.fragment, required.why)
		}
	}
}

// TestPIPE148k_NoAuthoritativePathConsumesAnEfficacyReading is the part that
// makes the decision hold.
//
// The float is defensible only while nothing charges, reserves, or refuses
// against it. The moment a budget or authority path reads one, the value stops
// being a display statistic and becomes exactly the kind of money the no-float
// rule governs -- and the comment saying otherwise becomes false without
// anybody editing it.
func TestPIPE148k_NoAuthoritativePathConsumesAnEfficacyReading(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	// Files whose business is deciding about money or authority. A reading
	// reaching any of these is the boundary being crossed.
	authoritative := []string{
		filepath.Join(root, "internal", "storage", "budget_repository.go"),
		filepath.Join(root, "internal", "storage", "authority_repository.go"),
		filepath.Join(root, "internal", "storage", "preapproval_budget_repository.go"),
		filepath.Join(root, "internal", "coordinator", "provider_budget_execution.go"),
		filepath.Join(root, "internal", "coordinator", "task_budget.go"),
		filepath.Join(root, "internal", "coordinator", "agent_delivery_authority.go"),
		filepath.Join(root, "internal", "policy", "budget.go"),
	}
	for _, path := range authoritative {
		source, err := os.ReadFile(path)
		if err != nil {
			// A file that has moved is not a failure of this property; the
			// list is a sample of the authoritative surface, not a census.
			continue
		}
		body := string(source)
		for _, forbidden := range []string{
			"MemoryEfficacyReading", "CostMicrosDelta", "AttemptsToAcceptDelta",
		} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("%s reads %s; an efficacy reading is a display statistic and "+
					"nothing may charge, reserve, or refuse against it. Either the "+
					"consumer is wrong, or PIPE-148k's decision has to be revisited "+
					"and the mean moved to exact integer arithmetic",
					filepath.Base(path), forbidden)
			}
		}
	}
}

// TestPIPE148k_AnUnmeasuredReadingIsNotZero guards the property that makes the
// float safe to report at all. MEM-064's rule bites hardest here: a reading
// nobody measured, read as 0.0, reports a level that has never run as one that
// never helps.
func TestPIPE148k_AnUnmeasuredReadingIsNotZero(t *testing.T) {
	var unmeasured MemoryEfficacyReading
	if unmeasured.Measured {
		t.Fatal("the zero value claims to be measured")
	}
	if width := unmeasured.IntervalWidth(); width >= 0 {
		t.Fatalf("an unmeasured reading reports an interval width of %v, want a negative "+
			"sentinel: a zero width would read as perfect precision", width)
	}
}
