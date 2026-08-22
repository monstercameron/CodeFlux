package pipeline

import (
	"encoding/json"
	"errors"
	"testing"
)

// TestPIPE022_DataModelIsAStageOfTheFlow proves the vocabulary got wired
// everywhere a stage has to be: Flow, Checks, Requirements, ResourceClasses,
// and the capture index all agree it exists exactly once, which is what
// ValidateChecks/ValidateRequirements/ValidateResourceClasses (already
// exercised against the real tables elsewhere) would otherwise silently
// pass by never being asked about this stage at all.
//
// It asserts against the real stage table (StageByName / the numbered
// constant), not a bare literal, so the test still means what it says if a
// later wave renumbers the flow.
func TestPIPE022_DataModelIsAStageOfTheFlow(t *testing.T) {
	stage, found := StageByName("data-model")
	if !found {
		t.Fatal("no stage named data-model is in Flow")
	}
	if stage.Number != StageDataModel {
		t.Fatalf("data-model is stage %d, want %d", stage.Number, StageDataModel)
	}
	if StageDataModel != 44 {
		t.Fatalf("StageDataModel = %d, want 44 (assigned, not self-picked)", StageDataModel)
	}
	if stage.Gate == "" {
		t.Fatal("data-model states no gate")
	}

	if _, bound := CheckFor(StageDataModel); !bound {
		t.Fatal("data-model has no entry in Checks")
	}
	if _, bound := RequirementFor(StageDataModel); !bound {
		t.Fatal("data-model has no entry in Requirements")
	}
	if _, bound := ResourceClassFor(StageDataModel); !bound {
		t.Fatal("data-model has no entry in ResourceClasses")
	}
	if _, bound := CaptureClassFor(StageDataModel); !bound {
		t.Fatal("data-model has no entry in the capture index")
	}

	if findings := ValidateChecks(); len(findings) > 0 {
		t.Fatalf("ValidateChecks findings: %v", findings)
	}
	if findings := ValidateRequirements(); len(findings) > 0 {
		t.Fatalf("ValidateRequirements findings: %v", findings)
	}
	if findings := ValidateResourceClasses(); len(findings) > 0 {
		t.Fatalf("ValidateResourceClasses findings: %v", findings)
	}
}

// TestPIPE022_SitsAfterDecompositionCoverageAndBeforeContracts pins the
// position the ticket asks for against the two real tables whose meaning
// survives the append-only numbering this flow already established:
// Requirements (a real dependency edge, not a comment) and Phase (which
// movement of the flow's cost this stage's spend is attributed to).
//
// Unlike every sibling appended alongside it in this wave — difficulty-
// rating, specification-review, resource-and-effect-declaration, threat-
// model, concurrency-model, dependency-budget — whose conceptual position
// is AFTER contracts and which therefore each declare a single edge TO
// StageContracts, data-model's conceptual position is BEFORE contracts
// (docs/plan.md §33's refined flow: stage 6 data-model, stage 7 contracts,
// "written in the types of stage six"). So this stage's own edge names
// StageDecompositionCover, the same stage StageContracts' own Requirements
// entry names, and the "after contracts" half of the claim is proved the
// only way an appended stage's position can be proved at all: nothing
// numbered at or before contracts may point forward at this stage's
// number 44, checked directly below.
func TestPIPE022_SitsAfterDecompositionCoverageAndBeforeContracts(t *testing.T) {
	requirement, found := RequirementFor(StageDataModel)
	if !found {
		t.Fatal("data-model has no Requirements entry")
	}
	if len(requirement.Requires) != 1 || requirement.Requires[0] != StageDecompositionCover {
		t.Fatalf("data-model requires %v, want exactly [StageDecompositionCover]",
			requirement.Requires)
	}

	phase, found := PhaseOf(StageDataModel)
	if !found {
		t.Fatal("data-model has no phase")
	}
	if phase != PhaseSpecification {
		t.Fatalf("data-model files under phase %q, want %q (the reviewed, "+
			"pre-atom-work movement)", phase, PhaseSpecification)
	}

	if StageDataModel <= StageContracts {
		t.Fatalf("data-model is numbered %d, want it after contracts (%d) in "+
			"the real stage table", StageDataModel, StageContracts)
	}

	// Nothing numbered at or before contracts may depend on data-model: the
	// table's own append-only rule forbids a requirement from pointing at a
	// stage numbered the same or later, so this is the only direction the
	// dependency could ever be checked from while data-model is numbered 44.
	for _, other := range Requirements {
		for _, dependency := range other.Requires {
			if dependency == StageDataModel && other.Stage <= StageContracts {
				t.Fatalf("stage %d, numbered at or before contracts, wrongly "+
					"depends on the appended data-model stage", other.Stage)
			}
		}
	}
}

// TestPIPE022_TypesInvariantsAndUnrepresentableStatesRoundTrip proves the
// artifact itself carries all three kinds of claim without loss: through a
// direct read-back of a well-formed declaration, and through a JSON
// round trip, since a run's stage evidence is durable and reread as data
// rather than kept as a live Go value across a process boundary.
func TestPIPE022_TypesInvariantsAndUnrepresentableStatesRoundTrip(t *testing.T) {
	decl := DataModelDeclaration{
		Types: []DataModelType{
			{Name: "AccountID", Kind: "distinct-id"},
			{Name: "Balance", Kind: "struct"},
		},
		Invariants: []TypeInvariant{
			{Type: "Balance", Statement: "cents is never negative"},
		},
		UnrepresentableStates: []UnrepresentableState{
			{Type: "AccountID", Statement: "an AccountID mixed up with a " +
				"different domain's identifier, because it is a distinct " +
				"type rather than a bare string"},
		},
	}

	if err := ValidateDataModel(decl); err != nil {
		t.Fatalf("well-formed declaration refused: %v", err)
	}

	typ, ok := decl.DeclaresType("Balance")
	if !ok || typ.Kind != "struct" {
		t.Fatalf("DeclaresType(Balance) = %#v, %v, want the declared struct type", typ, ok)
	}
	if names := decl.TypeNames(); len(names) != 2 || names[0] != "AccountID" || names[1] != "Balance" {
		t.Fatalf("TypeNames() = %v, want [AccountID Balance] in declared order", names)
	}

	encoded, err := json.Marshal(decl)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var roundTripped DataModelDeclaration
	if err := json.Unmarshal(encoded, &roundTripped); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if len(roundTripped.Types) != 2 ||
		roundTripped.Types[0] != decl.Types[0] || roundTripped.Types[1] != decl.Types[1] {
		t.Fatalf("Types round-tripped as %#v, want %#v", roundTripped.Types, decl.Types)
	}
	if len(roundTripped.Invariants) != 1 || roundTripped.Invariants[0] != decl.Invariants[0] {
		t.Fatalf("Invariants round-tripped as %#v, want %#v",
			roundTripped.Invariants, decl.Invariants)
	}
	if len(roundTripped.UnrepresentableStates) != 1 ||
		roundTripped.UnrepresentableStates[0] != decl.UnrepresentableStates[0] {
		t.Fatalf("UnrepresentableStates round-tripped as %#v, want %#v",
			roundTripped.UnrepresentableStates, decl.UnrepresentableStates)
	}
}

// TestPIPE022_UnrepresentableStatesAreRecordedDistinctlyFromInvariants is
// the ticket's central design claim made a test: an invariant and an
// unrepresentable state are different claims, tracked in different fields,
// and one cannot substitute for the other in ValidateDataModel's own
// accounting. A declaration whose only claims are invariants — even
// invariants that cover every declared type — still names zero
// unrepresentable states and is refused on exactly that ground; adding an
// unrepresentable state (and nothing else) is what clears the refusal, not
// adding more invariants.
func TestPIPE022_UnrepresentableStatesAreRecordedDistinctlyFromInvariants(t *testing.T) {
	invariantsOnly := DataModelDeclaration{
		Types: []DataModelType{{Name: "Balance", Kind: "struct"}},
		Invariants: []TypeInvariant{
			{Type: "Balance", Statement: "cents is never negative"},
			{Type: "Balance", Statement: "currency is always ISO-4217"},
		},
	}
	err := ValidateDataModel(invariantsOnly)
	var noneNamed NoUnrepresentableStateError
	if !errors.As(err, &noneNamed) {
		t.Fatalf("ValidateDataModel with invariants but no unrepresentable "+
			"states = %v (%T), want NoUnrepresentableStateError -- two "+
			"invariants must not be counted as an unrepresentable state",
			err, err)
	}

	withUnrepresentableState := invariantsOnly
	withUnrepresentableState.UnrepresentableStates = []UnrepresentableState{
		{Type: "Balance", Statement: "a Balance with no currency set, " +
			"because the constructor requires one"},
	}
	if err := ValidateDataModel(withUnrepresentableState); err != nil {
		t.Fatalf("adding one unrepresentable state still refused: %v", err)
	}

	// The converse: unrepresentable states alone, with no invariants at
	// all, are sufficient -- invariants are not a precondition for the
	// unrepresentable-state claim either.
	statesOnly := DataModelDeclaration{
		Types: []DataModelType{{Name: "Balance", Kind: "struct"}},
		UnrepresentableStates: []UnrepresentableState{
			{Type: "Balance", Statement: "a Balance with no currency set"},
		},
	}
	if err := ValidateDataModel(statesOnly); err != nil {
		t.Fatalf("unrepresentable states with zero invariants refused: %v", err)
	}
}

// TestPIPE022_ZeroUnrepresentableStatesIsRefused pins the decision the
// ticket asks this stage to make and defend: a declaration that lists
// types but names no state their construction makes unrepresentable has
// not done the stage's work, and this is a REFUSAL -- a typed error
// ValidateDataModel returns -- not an honest advisory that lets a
// zero-unrepresentable-state declaration record satisfied with a warning
// attached. See NoUnrepresentableStateError's own doc comment in
// pipe022_data_model.go for why an advisory was rejected: StateSkipped
// already exists for "this stage does not apply", and letting an attempted
// declaration record satisfied with nothing named would reopen the same
// hole docs/plan.md's own critique of the unrefined flow describes
// elsewhere -- a gate satisfiable by the minimum its wording permits.
func TestPIPE022_ZeroUnrepresentableStatesIsRefused(t *testing.T) {
	decl := DataModelDeclaration{
		Types: []DataModelType{
			{Name: "OrderID", Kind: "distinct-id"},
			{Name: "UserID", Kind: "distinct-id"},
		},
	}
	err := ValidateDataModel(decl)
	if err == nil {
		t.Fatal("a declaration naming types but zero unrepresentable states " +
			"was accepted")
	}
	var refusal NoUnrepresentableStateError
	if !errors.As(err, &refusal) {
		t.Fatalf("refusal is %T, want NoUnrepresentableStateError", err)
	}
	if err.Error() == "" {
		t.Fatal("NoUnrepresentableStateError carries no message")
	}
}

// TestPIPE022_MalformedOrEmptyDeclarationIsRefused is table-driven over
// every distinct way a declaration can be malformed, and asserts each is
// refused with its own typed error rather than a bare string or a silent
// pass -- a model naming zero unrepresentable states is deliberately its
// own test above, not folded in here, because that refusal is about an
// otherwise well-formed declaration being incomplete, a different claim
// from these being internally inconsistent.
func TestPIPE022_MalformedOrEmptyDeclarationIsRefused(t *testing.T) {
	tests := []struct {
		name    string
		decl    DataModelDeclaration
		wantErr any // a pointer to the zero value of the wanted error type
	}{
		{
			name:    "nil declaration",
			decl:    DataModelDeclaration{},
			wantErr: &EmptyDataModelDeclarationError{},
		},
		{
			name: "type with no name",
			decl: DataModelDeclaration{
				Types: []DataModelType{{Name: "", Kind: "struct"}},
			},
			wantErr: &UnnamedDataModelTypeError{},
		},
		{
			name: "type with no kind",
			decl: DataModelDeclaration{
				Types: []DataModelType{{Name: "Balance", Kind: "   "}},
			},
			wantErr: &UnnamedDataModelTypeError{},
		},
		{
			name: "invariant with no statement",
			decl: DataModelDeclaration{
				Types:      []DataModelType{{Name: "Balance", Kind: "struct"}},
				Invariants: []TypeInvariant{{Type: "Balance", Statement: " "}},
			},
			wantErr: &UnstatedDataModelClaimError{},
		},
		{
			name: "invariant with no type",
			decl: DataModelDeclaration{
				Types:      []DataModelType{{Name: "Balance", Kind: "struct"}},
				Invariants: []TypeInvariant{{Type: "", Statement: "never negative"}},
			},
			wantErr: &UnstatedDataModelClaimError{},
		},
		{
			name: "invariant naming an undeclared type",
			decl: DataModelDeclaration{
				Types:      []DataModelType{{Name: "Balance", Kind: "struct"}},
				Invariants: []TypeInvariant{{Type: "Ledger", Statement: "never negative"}},
			},
			wantErr: &UndeclaredDataModelTypeError{},
		},
		{
			name: "unrepresentable state with no statement",
			decl: DataModelDeclaration{
				Types:                 []DataModelType{{Name: "Balance", Kind: "struct"}},
				UnrepresentableStates: []UnrepresentableState{{Type: "Balance", Statement: ""}},
			},
			wantErr: &UnstatedDataModelClaimError{},
		},
		{
			name: "unrepresentable state naming an undeclared type",
			decl: DataModelDeclaration{
				Types:                 []DataModelType{{Name: "Balance", Kind: "struct"}},
				UnrepresentableStates: []UnrepresentableState{{Type: "Ledger", Statement: "x"}},
			},
			wantErr: &UndeclaredDataModelTypeError{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateDataModel(tc.decl)
			if err == nil {
				t.Fatalf("%s: accepted, want a refusal", tc.name)
			}
			switch tc.wantErr.(type) {
			case *EmptyDataModelDeclarationError:
				var target EmptyDataModelDeclarationError
				if !errors.As(err, &target) {
					t.Fatalf("%s: error %T, want EmptyDataModelDeclarationError", tc.name, err)
				}
			case *UnnamedDataModelTypeError:
				var target UnnamedDataModelTypeError
				if !errors.As(err, &target) {
					t.Fatalf("%s: error %T, want UnnamedDataModelTypeError", tc.name, err)
				}
			case *UnstatedDataModelClaimError:
				var target UnstatedDataModelClaimError
				if !errors.As(err, &target) {
					t.Fatalf("%s: error %T, want UnstatedDataModelClaimError", tc.name, err)
				}
			case *UndeclaredDataModelTypeError:
				var target UndeclaredDataModelTypeError
				if !errors.As(err, &target) {
					t.Fatalf("%s: error %T, want UndeclaredDataModelTypeError", tc.name, err)
				}
			}
		})
	}
}

// TestPIPE022_ResolveContractTypesReferencesDeclaredTypesRatherThanRestating
// covers the ticket's second clause: "write the contracts stage in those
// types". ResolveContractTypes is the seam that lets a contract cite a
// type by name and get back stage 44's own declaration instead of a second,
// independently authored description of the same shape -- and it refuses,
// with a typed error naming the offending citation, a name the data model
// never declared.
func TestPIPE022_ResolveContractTypesReferencesDeclaredTypesRatherThanRestating(t *testing.T) {
	decl := DataModelDeclaration{
		Types: []DataModelType{
			{Name: "AccountID", Kind: "distinct-id"},
			{Name: "Balance", Kind: "struct"},
		},
		UnrepresentableStates: []UnrepresentableState{
			{Type: "AccountID", Statement: "an AccountID that is also a UserID"},
		},
	}

	resolved, err := decl.ResolveContractTypes([]string{"Balance", "AccountID"})
	if err != nil {
		t.Fatalf("ResolveContractTypes: unexpected error: %v", err)
	}
	if len(resolved) != 2 || resolved[0].Kind != "struct" || resolved[1].Kind != "distinct-id" {
		t.Fatalf("ResolveContractTypes returned %#v, want the two declared "+
			"types in the shape stage 44 recorded", resolved)
	}

	_, err = decl.ResolveContractTypes([]string{"Balance", "Ledger"})
	if err == nil {
		t.Fatal("a contract citing an undeclared type Ledger was accepted")
	}
	var refusal UnresolvedContractTypeError
	if !errors.As(err, &refusal) {
		t.Fatalf("refusal is %T, want UnresolvedContractTypeError", err)
	}
	if refusal.Type != "Ledger" {
		t.Fatalf("refusal names %q, want Ledger", refusal.Type)
	}
}
