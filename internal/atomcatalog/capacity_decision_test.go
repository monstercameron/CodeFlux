package atomcatalog

import (
	"os"
	"strings"
	"testing"
)

// PIPE-148q. The decision was to accept per-project catalog duplication for the
// prototype's lifetime. A decision recorded only as prose is one a later change
// invalidates silently, so these tests hold the conditions it was made under.

// TestPIPE148q_TheCapacityDecisionStillHolds is the enforcement.
//
// The decision priced a small catalog duplicated across a small number of
// projects. If the catalog grows past what was priced, the arithmetic behind
// "negligible" no longer holds, and the right response is to make the decision
// again with real numbers rather than to inherit it.
func TestPIPE148q_TheCapacityDecisionStillHolds(t *testing.T) {
	entries := ControlFlowEntries()
	if len(entries) == 0 {
		t.Fatal("the catalog is empty, so this test measures nothing")
	}
	if len(entries) > CapacityDecisionEntryCeiling {
		t.Fatalf(
			"the control-flow catalog now holds %d entries, above the %d the PIPE-148q "+
				"capacity decision was priced against. At %d projects that is %d duplicated "+
				"rows per kind. Re-make the decision with current numbers -- either raise "+
				"the ceiling with the arithmetic that justifies it, or schedule the "+
				"universal/project/repository tiering FE-012 deferred.",
			len(entries), CapacityDecisionEntryCeiling,
			CapacityDecisionProjectsPriced,
			len(entries)*CapacityDecisionProjectsPriced,
		)
	}
}

// TestPIPE148q_TheDecisionIsRecordedAndLinked is the ticket's own verify
// clause: the recorded decision has to be findable from both FE-012 and this
// ticket, or the next person re-derives it from scratch.
func TestPIPE148q_TheDecisionIsRecordedAndLinked(t *testing.T) {
	source, err := os.ReadFile("capacity_decision.go")
	if err != nil {
		t.Fatalf("read the recorded decision: %v", err)
	}
	body := string(source)
	for _, required := range []struct{ fragment, why string }{
		{"PIPE-148q", "the decision is not attributable to the ticket that asked for it"},
		{"FE-012", "the ticket that deferred the tiering is not linked"},
		{"local-first", "the deployment assumption the decision rests on is not stated"},
		{"content_repository_id", "the structural blocker on cross-project promotion is not named"},
	} {
		if !strings.Contains(body, required.fragment) {
			t.Fatalf("the recorded decision omits %q: %s", required.fragment, required.why)
		}
	}
	// It has to say what would change the answer, or it is an assertion rather
	// than a decision.
	if !strings.Contains(body, "revisit") && !strings.Contains(body, "again") {
		t.Fatal("the decision does not say what would make it wrong")
	}
}

// TestPIPE148q_SeedingIsIdempotentPerProject. Whichever branch the ticket
// landed on, duplication is only acceptable if it is BOUNDED -- one copy per
// project, not one per seeding run. A re-seed that wrote again would turn a
// fixed cost into a growing one and invalidate the decision immediately.
func TestPIPE148q_SeedingIsIdempotentPerProject(t *testing.T) {
	entries := ControlFlowEntries()
	identities := map[string]bool{}
	for _, entry := range entries {
		if entry.Name == "" {
			t.Fatal("a catalog entry has no name, so re-seeding cannot recognise it")
		}
		if identities[entry.Name] {
			t.Fatalf("catalog entry %q is declared twice; every project would carry the "+
				"duplicate too", entry.Name)
		}
		identities[entry.Name] = true
	}
	// Identity is content-derived, which is what makes a second seeding run
	// recognise the first run's rows instead of writing new ones. A catalog
	// whose identities were random would duplicate per RUN rather than per
	// project, and the decision's arithmetic assumes per project.
	if CatalogSchemaVersion == 0 {
		t.Fatal("the catalog identity derivation is unversioned, so a change to it " +
			"would silently collide with rows derived the old way")
	}
}
