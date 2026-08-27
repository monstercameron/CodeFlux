package coordinator

import (
	"strings"
	"testing"
)

// PIPE-149aa. Essential-only refinement is off unless asked for, and it skips
// exactly the two measured code-shape categories -- nothing that establishes
// correctness.

func TestPIPE149aa_OffUnlessAskedFor(t *testing.T) {
	for _, raw := range []string{"", "full", "strict", "1", "true", "essentials"} {
		t.Setenv(refinementModeEnvironment, raw)
		if refinementEssentialOnly() {
			t.Fatalf("%q must keep the quality categories", raw)
		}
	}
	for _, raw := range []string{"essential", "ESSENTIAL", " essential "} {
		t.Setenv(refinementModeEnvironment, raw)
		if !refinementEssentialOnly() {
			t.Fatalf("%q must be honoured", raw)
		}
	}
}

// One early return covers the entire category inventory, so a new category
// cannot leak past the mode one discovery at a time.
func TestPIPE149aa_TheEarlyReturnCoversTheWholeInventory(t *testing.T) {
	source := readCoordinatorSource(t, "agent_outstanding.go")
	early := strings.Index(source, "if refinementEssentialOnly() && testsPassed {")
	if early < 0 {
		t.Fatal("the essential-mode early return is gone")
	}
	// The early return carries exactly one carve-out: the bounded
	// doc-comment ask (rung 1, 2026-08-24: a byte-exact program failed the
	// rung on main's absent comment because this return swallowed the ask
	// along with the fourteen expensive categories). Anything else here
	// would be a partial ask leaking past the mode.
	region := source[early:min(early+900, len(source))]
	if !strings.Contains(region, "return essentialDocumentationDebt(") {
		t.Fatal("essential mode must return only the bounded documentation debt, not a partial ask")
	}
	first := strings.Index(source, `categoryNames = append(categoryNames,`)
	if first >= 0 && first < early {
		t.Fatal("a category is collected before the early return, so it leaks past the mode")
	}
}
