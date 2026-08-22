package coordinator

import "testing"

// MEM-017: every send-back gate this project actually uses must classify to
// its own accurate, gate-specific label rather than collapsing into the
// single "work-this-attempt-must-do" name the ticket calls out as accurate
// for none of them (TODOS.md:7152, docs/memory-subsystem.md §4.20).

func TestMEM017_EveryKnownGateClassifiesToADistinctAccurateKind(t *testing.T) {
	// Every gate actually used by a literal sendBack("<gate>", ...) call or a
	// sharpLessons key in agent_execution.go / run_lessons.go must resolve to
	// something other than the unclassified fallback.
	knownGates := []string{
		"model-turn", "assembly", "implementation", "acceptance-overfit",
		"adversarial-review", "contracts", "acceptance", "integration-tests",
		"completeness", "atom-case-synthesis", "adversarial", "anti-patterns",
		"arithmetic-safety", "atom-documentation", "failure-handling",
		"path-coverage", "atom-mutation", "atom-property-tests", "atom-fuzz",
		"global-invariants", "atom-optimization", "atom-complexity",
	}
	seen := map[RepairEvidenceKind]string{}
	for _, gate := range knownGates {
		kind := ClassifyRepairEvidence(gate)
		if kind == RepairEvidenceUnclassified {
			t.Errorf("gate %q classified as unclassified, want a specific kind", gate)
		}
		// compiler errors, completeness gaps, acceptance failures, and
		// adversarial findings must be genuinely distinct labels, not merely
		// distinct strings that collapse to the same underlying kind.
		if owner, taken := seen[kind]; taken && !sameFamily(gate, owner) {
			t.Errorf("gate %q and gate %q share classification %q, want distinct kinds for distinct failure families",
				gate, owner, kind)
		}
		seen[kind] = gate
	}
}

// sameFamily allows the two gates this project deliberately treats as one
// underlying kind (adversarial and adversarial-review both name a hostile-
// input finding) without treating that as an accidental collision.
func sameFamily(a, b string) bool {
	adversarial := map[string]bool{"adversarial": true, "adversarial-review": true}
	return adversarial[a] && adversarial[b]
}

func TestMEM017_TheFourExamplesFromTheTicketAreDistinct(t *testing.T) {
	// TODOS.md:7152 names these four explicitly as what the old catch-all
	// conflated. Assert each maps to a distinct, accurately-named kind.
	compiler := ClassifyRepairEvidence("assembly")
	completeness := ClassifyRepairEvidence("completeness")
	acceptance := ClassifyRepairEvidence("acceptance")
	adversarial := ClassifyRepairEvidence("adversarial-review")

	if compiler != RepairEvidenceCompilerDiagnostic {
		t.Fatalf("assembly classified as %q, want compiler-diagnostic", compiler)
	}
	if completeness != RepairEvidenceCompletenessGap {
		t.Fatalf("completeness classified as %q, want completeness-gap", completeness)
	}
	if acceptance != RepairEvidenceAcceptanceMismatch {
		t.Fatalf("acceptance classified as %q, want acceptance-mismatch", acceptance)
	}
	if adversarial != RepairEvidenceAdversarialFinding {
		t.Fatalf("adversarial-review classified as %q, want adversarial-finding", adversarial)
	}
	all := []RepairEvidenceKind{compiler, completeness, acceptance, adversarial}
	for i := range all {
		for j := range all {
			if i != j && all[i] == all[j] {
				t.Fatalf("the four ticket examples are not pairwise distinct: %#v", all)
			}
		}
	}
}

func TestMEM017_AnUnrecognisedGateIsHonestlyUnclassifiedRatherThanGuessed(t *testing.T) {
	for _, gate := range []string{"", "not-a-real-gate", "COMPLETENESS", "  assembly  "} {
		kind := ClassifyRepairEvidence(gate)
		switch gate {
		case "  assembly  ":
			// Trimmed before lookup: surrounding whitespace must not defeat a
			// real match.
			if kind != RepairEvidenceCompilerDiagnostic {
				t.Errorf("gate %q (padded) classified as %q, want compiler-diagnostic after trimming", gate, kind)
			}
		default:
			if kind != RepairEvidenceUnclassified {
				t.Errorf("gate %q classified as %q, want the honest unclassified fallback", gate, kind)
			}
		}
	}
}

func TestMEM017_RepairContextItemCarriesTheAccurateLabelAndUnchangedContent(t *testing.T) {
	item := RepairContextItemForGate("assembly", "the package does not build: undefined foo")
	if item.Path != "work-this-attempt-must-do/compiler-diagnostic" {
		t.Fatalf("Path = %q, want the gate-specific label", item.Path)
	}
	if item.ContentRedacted != "the package does not build: undefined foo" {
		t.Fatalf("ContentRedacted changed: %q", item.ContentRedacted)
	}
	if item.ContentSHA256 == "" {
		t.Fatal("ContentSHA256 was not computed")
	}

	adversarialItem := RepairContextItemForGate("adversarial", "a panic was reached with hostile input")
	if adversarialItem.Path == item.Path {
		t.Fatalf("adversarial and compiler items share a Path: %q", adversarialItem.Path)
	}
	if adversarialItem.Path != "work-this-attempt-must-do/adversarial-finding" {
		t.Fatalf("adversarial Path = %q, want the adversarial-finding label", adversarialItem.Path)
	}
}

func TestMEM017_UnknownGateStillProducesAContextItemRatherThanBeingDropped(t *testing.T) {
	// A gap in the classification table must degrade to an honest generic
	// label, never to a dropped context item -- losing the instruction
	// entirely would be worse than mislabeling it.
	item := RepairContextItemForGate("a-future-gate-nobody-classified-yet", "do the new thing")
	if item.Path != "work-this-attempt-must-do/unclassified-repair-instruction" {
		t.Fatalf("Path = %q, want the honest fallback label", item.Path)
	}
	if item.ContentRedacted != "do the new thing" {
		t.Fatalf("ContentRedacted = %q, want the instruction preserved", item.ContentRedacted)
	}
}
