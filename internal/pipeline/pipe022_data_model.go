package pipeline

import (
	"fmt"
	"strings"
)

// PIPE-022. Stage 44, data-model: the types a specification introduces, the
// invariants each one holds, and — the reason this stage is not folded into
// contracts — the states each type's own construction makes UNREPRESENTABLE,
// as distinct from a state that is merely unwanted.
//
// The distinction is the whole point, so it gets two different structs
// rather than one struct with a boolean flag on it. An invariant is a
// promise about which valid-LOOKING values will not occur at runtime — "the
// balance is never negative" on an int. An unrepresentable state is one the
// type system itself refuses to let anyone write down — "there is no
// negative" because the field is unsigned, or "there is no half-built
// order" because the only way to reach OrderPlaced is through a constructor
// that also sets the fields it requires. AGENTS.md's Go rules already ask
// for a distinct domain ID type over an interchangeable string and an
// explicit, validated state transition over a bare field mutation; this
// stage is where that design decision gets written down and made
// auditable, instead of living only in a reviewer's memory of having asked
// for it once.
//
// This file also carries as much of the ticket's second clause — "write the
// contracts stage in those types" — as is safe without rewriting the
// contracts stage (5, StageContracts) wholesale: ResolveContractTypes lets
// a contract cite a type by name and get back the declaration this stage
// already settled, instead of restating its shape a second time. What this
// file does NOT do is change describeContracts (internal/coordinator,
// agent_stage_delivery.go) to call it, or add a field to ContractProperties
// (pipe086_087_difficulty_rubric.go, PIPE-085/086/087's own artifact) to
// carry the resolved types through to the difficulty rubric. Both are real
// call sites and neither is this ticket's file to touch under the same
// append-only discipline the sibling append tickets already established;
// see this ticket's own report for the honestly-stated gap.

// TypeInvariant is one property a declared type holds for every value that
// type-checks — a claim about which VALID-LOOKING values will not occur.
type TypeInvariant struct {
	// Type is the name of the DataModelType this invariant is about. It must
	// name a type this declaration's own Types field declares.
	Type string
	// Statement is the invariant itself, in prose a reviewer can check
	// against the implementation — "never negative", "sorted ascending by
	// timestamp", "at most one of these two fields is set".
	Statement string
}

// UnrepresentableState is one state a type's own construction rules out
// entirely — distinct from an invariant. Where TypeInvariant says which
// values will not occur, UnrepresentableState says which values cannot be
// WRITTEN DOWN at all: there is no constructor, no literal, no reachable
// assignment that produces them, so nothing downstream has to check for
// them.
type UnrepresentableState struct {
	// Type is the name of the DataModelType this claim is about. It must
	// name a type this declaration's own Types field declares.
	Type string
	// Statement names the state and, implicitly, the design choice that
	// rules it out — "an OrderID mixed up with a UserID, because they are
	// distinct types rather than both being string", "a Session with a
	// token but no expiry, because NewSession requires both".
	Statement string
}

// DataModelType is one type the data model declares.
type DataModelType struct {
	// Name is the type's identifier, as it appears in source.
	Name string
	// Kind is what shape the type takes — "struct", "enum", "sum",
	// "distinct-id", or similar. Free text rather than a closed set: the
	// gate this stage states is that the design decision was made and
	// written down, not that it is drawn from a vocabulary this package
	// would otherwise have to keep in step with every language the
	// pipeline is ever pointed at.
	Kind string
}

// DataModelDeclaration is stage 44's own artifact: every type a
// specification introduces, what each one holds true, and what each one
// rules out.
type DataModelDeclaration struct {
	Types                 []DataModelType
	Invariants            []TypeInvariant
	UnrepresentableStates []UnrepresentableState
}

// DeclaresType reports whether name is one of the types this declaration
// names, returning the declaration itself so a caller — the contracts stage
// chief among them — can read a type back by reference instead of
// restating its shape.
func (decl DataModelDeclaration) DeclaresType(name string) (DataModelType, bool) {
	for _, candidate := range decl.Types {
		if candidate.Name == name {
			return candidate, true
		}
	}
	return DataModelType{}, false
}

// TypeNames returns every type this declaration names, in declared order.
func (decl DataModelDeclaration) TypeNames() []string {
	names := make([]string, len(decl.Types))
	for i, t := range decl.Types {
		names[i] = t.Name
	}
	return names
}

// EmptyDataModelDeclarationError is returned when a declaration names no
// types at all. A run with genuinely no data model to speak of records
// StateSkipped at the flow level — that is a decision about whether this
// stage applies, made before validation is ever called. A DataModelDeclaration
// that reaches ValidateDataModel and names nothing is a different fact: the
// stage was attempted and produced nothing to check.
type EmptyDataModelDeclarationError struct{}

func (EmptyDataModelDeclarationError) Error() string {
	return "data model declaration names no types"
}

// UnnamedDataModelTypeError is returned when a declared type carries no
// name, no kind, or both.
type UnnamedDataModelTypeError struct {
	Index int
}

func (err UnnamedDataModelTypeError) Error() string {
	return fmt.Sprintf(
		"data model type at index %d has no name or no kind", err.Index)
}

// UnstatedDataModelClaimError is returned when an invariant or an
// unrepresentable-state entry names a type but carries no statement, or
// carries a statement but names no type. Half a claim is not a claim: a
// type name with nothing said about it and a bare sentence attached to no
// type are both refused the same way, because both leave a reader unable to
// check anything against the implementation.
type UnstatedDataModelClaimError struct {
	// Kind is "invariant" or "unrepresentable state".
	Kind  string
	Index int
}

func (err UnstatedDataModelClaimError) Error() string {
	return fmt.Sprintf(
		"%s at index %d names no type or states no claim", err.Kind, err.Index)
}

// UndeclaredDataModelTypeError is returned when an invariant or
// unrepresentable-state entry names a type this declaration's own Types
// field never declared — a claim about a type nobody introduced.
type UndeclaredDataModelTypeError struct {
	Kind string
	Type string
}

func (err UndeclaredDataModelTypeError) Error() string {
	return fmt.Sprintf(
		"%s names type %q, which this declaration's Types does not declare",
		err.Kind, err.Type)
}

// NoUnrepresentableStateError is returned by ValidateDataModel when a
// declaration names at least one type but names zero unrepresentable
// states.
//
// This is a refusal, not an honest advisory, and the choice is deliberate
// rather than a default. docs/plan.md's own case for this ticket set is
// that every earlier stage in the flow "can therefore be satisfied against
// a confident misreading of the request" precisely because the flow lets a
// stage record satisfied for doing the minimum a gate's wording permits —
// StateSkipped already exists, and already has no auditor, for the case
// where a stage genuinely does not apply (see docs/plan.md's own remark
// that "skipped has no auditor" is what lets a trivially shaped program
// excuse itself from most of the flow). Letting a declaration that lists
// types and simply never gets to the hard part — naming what the design
// rules out — record satisfied would open exactly that hole one stage after
// it was closed elsewhere. A type list with zero unrepresentable states is
// not evidence the design makes nothing unrepresentable; it is evidence
// nobody was asked to look. Refusing it is what forces the honest answer
// into the open: either name at least one real one, or the flow needs a
// distinct, explicit "this design makes nothing unrepresentable" claim —
// which is not what an empty slice silently means today, and adding one is
// future work this ticket does not take, since it would be a new field
// with a very different validation shape (a stated, defended absence rather
// than an omission) and is exactly the kind of scope this file's own header
// says stays with the contracts-stage rewrite this ticket does not make.
type NoUnrepresentableStateError struct{}

func (NoUnrepresentableStateError) Error() string {
	return "data model declares types but names no state their construction " +
		"makes unrepresentable — listing types without saying what their " +
		"construction rules out has not done stage 44's work"
}

// ValidateDataModel refuses a malformed or empty DataModelDeclaration with a
// typed error, and otherwise reports it well-formed.
//
// Checks run in this order, each cheaper and more fundamental than the
// next: no types at all; a type with no name or kind; a claim (invariant or
// unrepresentable state) with half its content missing; a claim about a
// type this declaration never declared; and last, the load-bearing check —
// zero unrepresentable states named for a declaration that does name types.
// The last check runs last deliberately: every earlier refusal is about the
// declaration being malformed, and this one is about it being well-formed
// but incomplete, which is a different kind of failure and should not be
// reported before the data is even internally consistent.
func ValidateDataModel(decl DataModelDeclaration) error {
	if len(decl.Types) == 0 {
		return EmptyDataModelDeclarationError{}
	}

	declared := make(map[string]bool, len(decl.Types))
	for i, t := range decl.Types {
		if strings.TrimSpace(t.Name) == "" || strings.TrimSpace(t.Kind) == "" {
			return UnnamedDataModelTypeError{Index: i}
		}
		declared[t.Name] = true
	}

	for i, inv := range decl.Invariants {
		if strings.TrimSpace(inv.Type) == "" || strings.TrimSpace(inv.Statement) == "" {
			return UnstatedDataModelClaimError{Kind: "invariant", Index: i}
		}
		if !declared[inv.Type] {
			return UndeclaredDataModelTypeError{Kind: "invariant", Type: inv.Type}
		}
	}

	for i, state := range decl.UnrepresentableStates {
		if strings.TrimSpace(state.Type) == "" || strings.TrimSpace(state.Statement) == "" {
			return UnstatedDataModelClaimError{Kind: "unrepresentable state", Index: i}
		}
		if !declared[state.Type] {
			return UndeclaredDataModelTypeError{Kind: "unrepresentable state", Type: state.Type}
		}
	}

	if len(decl.UnrepresentableStates) == 0 {
		return NoUnrepresentableStateError{}
	}

	return nil
}

// UnresolvedContractTypeError is returned by ResolveContractTypes when a
// contract cites a type name this run's own data-model declaration does not
// declare — a typo, or a shape invented on the spot rather than one stage
// 44 already settled.
type UnresolvedContractTypeError struct {
	Type string
}

func (err UnresolvedContractTypeError) Error() string {
	return fmt.Sprintf(
		"contract cites type %q, which the data-model declaration (stage 44) "+
			"does not declare", err.Type)
}

// ResolveContractTypes looks up every type name a contract cites against
// this declaration, in order, so the contracts stage can be written IN the
// data model's own types (PIPE-022's second clause) rather than restating
// each one's shape again: a caller building a contract passes the type
// names it would otherwise have re-described and gets back the
// DataModelType stage 44 already recorded, or a typed refusal naming
// exactly which citation does not resolve.
//
// This is the seam, not the wiring: nothing in this package or in
// internal/coordinator calls it yet. describeContracts
// (internal/coordinator/agent_stage_delivery.go) still derives a contract's
// shape from parsed source rather than from a DataModelDeclaration, and
// ContractProperties (pipe086_087_difficulty_rubric.go) carries no
// reference to one. Both are real call sites this ticket deliberately does
// not touch — the first belongs to a stage-5 rewrite this ticket's own
// header says it will not make wholesale, and the second is PIPE-085/086/
// 087's own landed artifact.
func (decl DataModelDeclaration) ResolveContractTypes(typeNames []string) ([]DataModelType, error) {
	resolved := make([]DataModelType, 0, len(typeNames))
	for _, name := range typeNames {
		t, ok := decl.DeclaresType(name)
		if !ok {
			return nil, UnresolvedContractTypeError{Type: name}
		}
		resolved = append(resolved, t)
	}
	return resolved, nil
}
