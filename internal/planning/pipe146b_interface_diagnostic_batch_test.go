package planning

import (
	"strings"
	"testing"
)

// PIPE-146b: the post-refusal interface diagnostic must name every violated
// invariant validInterfaceSpecification enforces, not only the first one it
// happens to trip. THE BOOL STAYS THE SOLE ADMISSION AUTHORITY throughout --
// these tests only exercise the diagnostic that explains an existing refusal.

// threeSimultaneousInterfaceViolations mutates a known-valid stdin inventory
// specification (validStdinInventory, graph_test.go) to break three
// independent, previously-unnamed invariant categories at once:
// scoped-evidence (an evidence record scoped to a surface that does not
// exist), deferred-semantic (an empty statement), and raw-input/binding (an
// acceptance-vector raw-input record naming a segment that does not exist).
func threeSimultaneousInterfaceViolations() InterfaceSpecification {
	spec := validStdinInventory()
	spec.EvidenceRecords[0].ScopeID = "surface-that-does-not-exist"
	spec.DeferredSemantics = []InterfaceDeferredSemantic{
		{ID: "deferred-empty-statement", Statement: "", EvidenceIDs: []string{"e-1"}},
	}
	spec.AcceptanceVectors[0].RawInput.Records[1].SegmentID = "segment-that-does-not-exist"
	return spec
}

func TestPIPE146b_DiagnosticNamesAllSimultaneousViolations(t *testing.T) {
	spec := threeSimultaneousInterfaceViolations()
	if validInterfaceSpecification(spec) {
		t.Fatal("candidate violating three invariants was accepted")
	}

	defects := interfaceSpecificationDefects(spec)
	if len(defects) < 3 {
		t.Fatalf("expected at least 3 named defects for 3 simultaneous violations, got %d: %v", len(defects), defects)
	}

	wantSubstrings := []string{
		`scope_id "surface-that-does-not-exist"`,                              // scoped-evidence
		`deferred semantic "deferred-empty-statement" has an empty statement`, // deferred-semantic
		`unknown segment "segment-that-does-not-exist"`,                       // raw-input/binding
	}
	joined := strings.Join(defects, " | ")
	for _, want := range wantSubstrings {
		if !strings.Contains(joined, want) {
			t.Fatalf("diagnostic omitted expected defect %q; got: %v", want, defects)
		}
	}

	// The joined single-string form (interfaceSpecificationDefect, kept for
	// backward compatibility) must also carry every named defect, not just
	// the first -- this is the concrete fix for the churn PIPE-146 names:
	// one repair turn can now see everything wrong in one response.
	single := interfaceSpecificationDefect(spec)
	for _, want := range wantSubstrings {
		if !strings.Contains(single, want) {
			t.Fatalf("single-string diagnostic omitted expected defect %q; got: %s", want, single)
		}
	}
	if strings.Contains(single, "does not yet name") {
		t.Fatalf("a candidate with 3 named defects fell back to the unnamed fallback message: %s", single)
	}
}

func TestPIPE146b_DiagnosticOrderingIsDeterministic(t *testing.T) {
	spec := threeSimultaneousInterfaceViolations()
	first := interfaceSpecificationDefects(spec)
	for attempt := 0; attempt < 25; attempt++ {
		next := interfaceSpecificationDefects(spec)
		if len(next) != len(first) {
			t.Fatalf("attempt %d: defect count changed: %d vs %d", attempt, len(next), len(first))
		}
		for index := range first {
			if next[index] != first[index] {
				t.Fatalf("attempt %d: defect ordering changed at index %d: %q vs %q",
					attempt, index, next[index], first[index])
			}
		}
	}
}

func TestPIPE146b_ValidSpecificationProducesNoDiagnostic(t *testing.T) {
	spec := validStdinInventory()
	if !validInterfaceSpecification(spec) {
		t.Fatal("known-valid stdin inventory specification was rejected")
	}

	graph := validPlanningGraph()
	graph.Nodes[1].Interface = &spec
	if err := graph.Validate(); err != nil {
		t.Fatalf("valid interface specification produced a diagnostic/error: %v", err)
	}
}

// A gate that is genuinely semantic -- an ungrounded literal, which cannot be
// mechanically inferred from the model's own words -- must still refuse. Only
// PIPE-146b's naming changed; validInterfaceSpecification's admission
// decision did not.
func TestPIPE146b_SemanticBlockViolationStillRefuses(t *testing.T) {
	spec := validStdinInventory()
	spec.Surfaces[0].Inputs[0].Literal = "an-ungrounded-literal-token"
	if validInterfaceSpecification(spec) {
		t.Fatal("an ungrounded literal was accepted; literal grounding must remain a semantic block")
	}
	graph := validPlanningGraph()
	graph.Nodes[1].Interface = &spec
	err := graph.Validate()
	if err == nil {
		t.Fatal("graph accepted an interface specification with an ungrounded literal")
	}
	if !strings.Contains(err.Error(), "declares literal") || !strings.Contains(err.Error(), "none of its evidence records ground") {
		t.Fatalf("refusal did not name the ungrounded literal: %v", err)
	}
}

func TestPIPE146b_ScopedEvidenceInvariantNamedAlone(t *testing.T) {
	spec := validStdinInventory()
	spec.EvidenceRecords[0].ScopeID = "no-such-surface"
	if validInterfaceSpecification(spec) {
		t.Fatal("evidence record scoped to an undeclared surface was accepted")
	}
	defect := interfaceSpecificationDefect(spec)
	if !strings.Contains(defect, `scope_id "no-such-surface"`) || strings.Contains(defect, "does not yet name") {
		t.Fatalf("scoped-evidence invariant not named by the diagnostic: %s", defect)
	}
}

func TestPIPE146b_DeferredSemanticInvariantNamedAlone(t *testing.T) {
	for _, test := range []struct {
		name string
		want string
		spec func() InterfaceSpecification
	}{
		{"empty statement", "has an empty statement", func() InterfaceSpecification {
			spec := validStdinInventory()
			spec.DeferredSemantics = []InterfaceDeferredSemantic{{ID: "d-1", Statement: "", EvidenceIDs: []string{"e-1"}}}
			return spec
		}},
		{"no evidence", "has no evidence", func() InterfaceSpecification {
			spec := validStdinInventory()
			spec.DeferredSemantics = []InterfaceDeferredSemantic{{ID: "d-1", Statement: "a rule", EvidenceIDs: nil}}
			return spec
		}},
		{"duplicate id", "is declared twice", func() InterfaceSpecification {
			spec := validStdinInventory()
			spec.DeferredSemantics = []InterfaceDeferredSemantic{
				{ID: "d-1", Statement: "a rule", EvidenceIDs: []string{"e-1"}},
				{ID: "d-1", Statement: "another rule", EvidenceIDs: []string{"e-1"}},
			}
			return spec
		}},
		{"unknown scope", "names no declared surface", func() InterfaceSpecification {
			spec := validStdinInventory()
			spec.DeferredSemantics = []InterfaceDeferredSemantic{{ID: "d-1", ScopeID: "no-such-surface", Statement: "a rule", EvidenceIDs: []string{"e-1"}}}
			return spec
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := test.spec()
			if validInterfaceSpecification(spec) {
				t.Fatal("invalid deferred semantic accepted")
			}
			defect := interfaceSpecificationDefect(spec)
			if !strings.Contains(defect, test.want) || strings.Contains(defect, "does not yet name") {
				t.Fatalf("deferred-semantic invariant not named by the diagnostic: %s", defect)
			}
		})
	}
}

func TestPIPE146b_RawInputAndBindingInvariantsNamedAlone(t *testing.T) {
	for _, test := range []struct {
		name   string
		want   string
		mutate func(*InterfaceSpecification)
	}{
		{"unknown segment", "unknown segment", func(spec *InterfaceSpecification) {
			spec.AcceptanceVectors[0].RawInput.Records[0].SegmentID = "no-such-segment"
		}},
		{"negative record index", "negative record_index", func(spec *InterfaceSpecification) {
			spec.AcceptanceVectors[0].RawInput.Records[0].RecordIndex = -1
		}},
		{"field count mismatch", "field(s), and the segment declares", func(spec *InterfaceSpecification) {
			spec.AcceptanceVectors[0].RawInput.Records[0].Fields = spec.AcceptanceVectors[0].RawInput.Records[0].Fields[:0]
		}},
		{"unbound output value", "output binding", func(spec *InterfaceSpecification) {
			spec.AcceptanceVectors[0].OutputBindings[0].Value = ""
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := validStdinInventory()
			test.mutate(&spec)
			if validInterfaceSpecification(spec) {
				t.Fatal("invalid raw-input/binding candidate accepted")
			}
			defect := interfaceSpecificationDefect(spec)
			if !strings.Contains(defect, test.want) || strings.Contains(defect, "does not yet name") {
				t.Fatalf("raw-input/binding invariant not named by the diagnostic: %s", defect)
			}
		})
	}
}
