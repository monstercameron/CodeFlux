package coordinator

import (
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// --- PIPE-151bp: definitional linkage is host-filled ---

func definitionalLinkageCatalog() map[string]planning.SemanticSource {
	return map[string]planning.SemanticSource{
		"source-acceptance": {Role: "acceptance", Text: "the transcript",
			RelatedIDs: []string{"source-out-1", "source-out-2", "source-out-3"}},
		"source-segment": {Role: "segment", Text: "a record",
			RelatedIDs: []string{"source-out-2"}},
		"source-out-1": {Role: "output", Text: "created line"},
	}
}

func TestPIPE151bp_DefinitionalKindsGetTheHostsList(t *testing.T) {
	catalog := definitionalLinkageCatalog()
	// The rung-157 shape: a plausible but wrong guess at the oracle's list.
	got := canonicalizeDefinitionalRelationSources(catalog,
		"acceptance-oracle", "source-acceptance",
		[]string{"source-out-3", "source-out-1"})
	want := []string{"source-out-1", "source-out-2", "source-out-3"}
	if len(got) != len(want) {
		t.Fatalf("acceptance-oracle sources = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("acceptance-oracle sources = %v, want %v (order matters)", got, want)
		}
	}
	if got := canonicalizeDefinitionalRelationSources(catalog,
		"coupled-record", "source-segment", nil); len(got) != 1 || got[0] != "source-out-2" {
		t.Fatalf("coupled-record sources = %v, want the segment's related ids", got)
	}
	if got := canonicalizeDefinitionalRelationSources(catalog,
		"output-binding", "source-out-1", []string{"source-out-2"}); len(got) != 0 {
		t.Fatalf("output-binding sources = %v, want empty by definition", got)
	}
}

func TestPIPE151bp_NonDefinitionalKindsKeepTheModelsChoice(t *testing.T) {
	catalog := definitionalLinkageCatalog()
	chosen := []string{"source-out-1", "source-out-3"}
	if got := canonicalizeDefinitionalRelationSources(catalog,
		"constraint", "source-acceptance", chosen); len(got) != 2 {
		t.Fatalf("a constraint's sources are the model's claim: %v", got)
	}
	// An unresolvable subject leaves the list for the validator to reject —
	// and its rejection now states the expected ids.
	if got := canonicalizeDefinitionalRelationSources(catalog,
		"acceptance-oracle", "source-unknown", chosen); len(got) != 2 {
		t.Fatalf("an unknown subject must not be silently repaired: %v", got)
	}
	// A role mismatch is a real modeling error, not linkage — left alone.
	if got := canonicalizeDefinitionalRelationSources(catalog,
		"acceptance-oracle", "source-segment", chosen); len(got) != 2 {
		t.Fatalf("a role-mismatched subject must not be silently repaired: %v", got)
	}
}

// TestPIPE151bp_BothApplySitesCanonicalize walks the source: the fresh
// apply and the repair apply must both run the canonicalization — the
// repair path is where run 4 actually died.
func TestPIPE151bp_BothApplySitesCanonicalize(t *testing.T) {
	source := readCoordinatorSource(t, "adaptive_planning.go")
	first := strings.Index(source, "canonicalizeDefinitionalRelationSources(catalog,")
	second := strings.Index(source, "canonicalizeDefinitionalRelationSources(repairCatalog,")
	if first < 0 || second < 0 {
		t.Fatal("a semantics apply site no longer canonicalizes definitional " +
			"linkage (PIPE-151bp); the guess-the-hosts-list loop is back")
	}
}

// --- PIPE-151g: the synthesis instruction carries the contracts ---

func TestPIPE151g_InstructionRendersContractsBounded(t *testing.T) {
	long := strings.Repeat("a very long requirement quotation ", 40)
	contracts := []planning.UnitContract{
		{UnitID: "unit-create-key", Class: "state-transition",
			Inputs: []string{"the presented API key"}, Outputs: []string{long},
			DependsOn: []string{"unit-store"}},
	}
	rendered := renderUnitContractInstruction(contracts)
	if !strings.Contains(rendered, "unit-create-key") ||
		!strings.Contains(rendered, "the presented API key") ||
		!strings.Contains(rendered, "unit-store") {
		t.Fatalf("the contract's content is missing: %s", rendered)
	}
	if strings.Contains(rendered, long) {
		t.Fatal("an unclipped quotation flooded the instruction")
	}
	if renderUnitContractInstruction(nil) != "" {
		t.Fatal("no contracts must render nothing")
	}
	var many []planning.UnitContract
	for index := 0; index < 200; index++ {
		many = append(many, planning.UnitContract{
			UnitID: fmt.Sprintf("unit-%03d", index), Inputs: []string{long}})
	}
	if flooded := renderUnitContractInstruction(many); len(flooded) > 6000 {
		t.Fatalf("the rendering is unbounded: %d bytes", len(flooded))
	}
}
