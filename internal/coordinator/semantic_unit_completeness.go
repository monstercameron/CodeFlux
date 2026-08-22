package coordinator

import (
	"fmt"
	"sort"
)

// R38-DECOMP-002: measure obligation-generation completeness.
//
// Every semantic DEPENDENCY (one produced declaration calling another) and
// every semantic BOUNDARY (a declaration that takes a decision, so a later
// path can diverge) must be answered for by exactly one of three things:
//
//   - a composition obligation covering the dependency (a molecule unit in
//     the semantic-unit graph),
//   - a control obligation covering the boundary (a control unit in the
//     graph), or
//   - an EXPLICIT, MECHANICALLY JUSTIFIED exemption -- never silence.
//
// The defect this closes: silence has always read as completeness. A
// dependency or boundary this run never turned into an obligation and never
// exempted did not appear in any report at all, which is indistinguishable
// from "nothing was owed here". MeasureObligationCompleteness makes that
// third, previously invisible outcome ("owed and never answered") a named
// entry in Unmapped rather than an absence.
//
// "Mechanically justified" is enforced, not merely asked for: an exemption
// claim is checked against classifyDeclaration -- the same single
// atom/molecule/scope definition BuildSemanticUnitGraph already reads --
// and refused outright when the claim does not match what that function
// independently says. A caller cannot manufacture coverage by asserting a
// reason; it has to be true of the source.

// ObligationSubjectKind distinguishes the two things completeness measures.
type ObligationSubjectKind string

const (
	// SubjectDependency is one Calls edge from an in-scope declaration to
	// another produced declaration.
	SubjectDependency ObligationSubjectKind = "dependency"
	// SubjectBoundary is one in-scope declaration that takes at least one
	// decision (Branches > 0).
	SubjectBoundary ObligationSubjectKind = "boundary"
)

func (kind ObligationSubjectKind) Valid() bool {
	return kind == SubjectDependency || kind == SubjectBoundary
}

// ObligationSubject is one dependency or boundary the graph must account
// for. Name is "caller->callee" for a dependency and the declaration name
// for a boundary, so the string alone names what is missing without a
// reader having to cross-reference back into source.
type ObligationSubject struct {
	Kind ObligationSubjectKind
	Name string
}

func dependencySubject(caller, callee string) ObligationSubject {
	return ObligationSubject{Kind: SubjectDependency, Name: caller + "->" + callee}
}

func boundarySubject(name string) ObligationSubject {
	return ObligationSubject{Kind: SubjectBoundary, Name: name}
}

// ExemptionKind is the closed, mechanically checkable set of reasons a
// subject may be excused from needing an obligation. It is a kind rather
// than free text because a kind is something MeasureObligationCompleteness
// can independently verify; a sentence is only something it can echo.
type ExemptionKind string

// ExemptionOutOfScopeDeclaration is the only kind defined today: the
// declaration responsible for the subject is excluded from every notion of
// reusable work by classifyDeclaration itself (test scaffolding, main,
// init). Extending this set is a reviewed change to this file, exactly like
// UnitKind: a caller may not invent a new exemption kind by naming one.
const ExemptionOutOfScopeDeclaration ExemptionKind = "out-of-scope-declaration"

func (kind ExemptionKind) Valid() bool {
	return kind == ExemptionOutOfScopeDeclaration
}

// ExemptionClaim is one caller-submitted excuse for a subject that would
// otherwise need an obligation. Reason is retained for the evidence bundle
// a human reads; it is never what the refusal decision is made from.
type ExemptionClaim struct {
	Subject ObligationSubject
	Kind    ExemptionKind
	Reason  string
}

// CompletenessReport is R38-DECOMP-002's measurement: every dependency and
// boundary this run declared, sorted into exactly one of three buckets.
type CompletenessReport struct {
	Mapped   []ObligationSubject
	Exempted []ExemptionClaim
	Unmapped []ObligationSubject
}

// Total is every subject the measurement examined.
func (report CompletenessReport) Total() int {
	return len(report.Mapped) + len(report.Exempted) + len(report.Unmapped)
}

// Complete reports whether every subject was mapped or exempted -- the only
// condition under which Percent reads 100.
func (report CompletenessReport) Complete() bool {
	return len(report.Unmapped) == 0
}

// Percent is the completeness measurement as a percentage. A graph with no
// dependency and no boundary at all reports 100 honestly rather than
// dividing zero by zero -- the run genuinely owed nothing, which is a
// different, equally reportable fact from "it owed something and answered
// all of it", and both read as 100 because both are complete.
func (report CompletenessReport) Percent() float64 {
	total := report.Total()
	if total == 0 {
		return 100
	}
	return 100 * float64(len(report.Mapped)+len(report.Exempted)) / float64(total)
}

// MeasureObligationCompleteness walks every dependency and boundary this
// run's produced declarations declare and reports whether each is mapped to
// a composition/control obligation in graph, mechanically exempted, or
// unmapped.
//
// explicitExemptions lets a caller excuse a subject classifyDeclaration
// alone would not: every claim is independently re-verified against
// classifyDeclaration before being counted, and an unverifiable claim is
// refused with an error rather than silently accepted or silently dropped.
// The measurement is never partially returned alongside a refusal -- a
// refused exemption is a caller error, not a fact about the graph.
func MeasureObligationCompleteness(
	functions []producedFunction,
	graph SemanticUnitGraph,
	explicitExemptions []ExemptionClaim,
) (CompletenessReport, error) {
	byName := make(map[string]producedFunction, len(functions))
	for _, function := range functions {
		byName[function.Name] = function
	}

	compositionByCaller := map[string]bool{}
	controlByDeclaration := map[string]bool{}
	for _, unit := range graph.Units {
		switch unit.Kind {
		case UnitKindComposition:
			compositionByCaller[unit.Name] = true
		case UnitKindControl:
			controlByDeclaration[unit.Name] = true
		}
	}

	verifiedExemptions := make(map[ObligationSubject]ExemptionClaim, len(explicitExemptions))
	for _, claim := range explicitExemptions {
		verified, err := verifyExemptionClaim(claim, byName)
		if err != nil {
			return CompletenessReport{}, err
		}
		if _, duplicate := verifiedExemptions[verified.Subject]; duplicate {
			return CompletenessReport{}, fmt.Errorf(
				"obligation completeness: subject %+v is exempted more than once", verified.Subject)
		}
		verifiedExemptions[verified.Subject] = verified
	}

	var report CompletenessReport
	for _, name := range sortedFunctionNames(byName) {
		function := byName[name]
		responsibleRole := classifyDeclaration(function)

		for _, callee := range sortedUniqueStrings(function.Calls) {
			subject := dependencySubject(name, callee)
			resolveSubject(&report, subject, responsibleRole.InScope() && compositionByCaller[name],
				responsibleRole, verifiedExemptions)
		}

		if function.Branches > 0 {
			subject := boundarySubject(name)
			resolveSubject(&report, subject, responsibleRole.InScope() && controlByDeclaration[name],
				responsibleRole, verifiedExemptions)
		}
	}

	sort.Slice(report.Mapped, func(i, j int) bool { return report.Mapped[i].Name < report.Mapped[j].Name })
	sort.Slice(report.Unmapped, func(i, j int) bool { return report.Unmapped[i].Name < report.Unmapped[j].Name })
	sort.Slice(report.Exempted, func(i, j int) bool { return report.Exempted[i].Subject.Name < report.Exempted[j].Subject.Name })
	return report, nil
}

// resolveSubject sorts one subject into Mapped, Exempted, or Unmapped.
// mapped is true only when the responsible declaration is in scope and the
// graph already carries the covering obligation unit; an out-of-scope
// responsible declaration is auto-exempted from classifyDeclaration's own
// reason rather than counted as unmapped, because nothing this run does can
// make main or a test carry a composition or control unit and re-demanding
// one would be asking for work the flow itself refuses to require.
func resolveSubject(
	report *CompletenessReport,
	subject ObligationSubject,
	mapped bool,
	responsibleRole declarationRole,
	verifiedExemptions map[ObligationSubject]ExemptionClaim,
) {
	switch {
	case mapped:
		report.Mapped = append(report.Mapped, subject)
	case !responsibleRole.InScope():
		report.Exempted = append(report.Exempted, ExemptionClaim{
			Subject: subject, Kind: ExemptionOutOfScopeDeclaration, Reason: responsibleRole.Excluded,
		})
	default:
		if claim, ok := verifiedExemptions[subject]; ok {
			report.Exempted = append(report.Exempted, claim)
			return
		}
		report.Unmapped = append(report.Unmapped, subject)
	}
}

// verifyExemptionClaim independently checks one caller-submitted exemption
// against classifyDeclaration and refuses it -- returns an error, not a
// downgraded claim -- when the claim does not hold up.
func verifyExemptionClaim(
	claim ExemptionClaim, byName map[string]producedFunction,
) (ExemptionClaim, error) {
	if claim.Reason == "" {
		return ExemptionClaim{}, fmt.Errorf(
			"obligation completeness: exemption for %+v carries no reason", claim.Subject)
	}
	if !claim.Kind.Valid() {
		return ExemptionClaim{}, fmt.Errorf(
			"obligation completeness: exemption for %+v names an unrecognized kind %q",
			claim.Subject, claim.Kind)
	}
	if !claim.Subject.Kind.Valid() || claim.Subject.Name == "" {
		return ExemptionClaim{}, fmt.Errorf(
			"obligation completeness: exemption names an invalid subject %+v", claim.Subject)
	}

	responsible := responsibleDeclarationName(claim.Subject)
	function, found := byName[responsible]
	if !found {
		return ExemptionClaim{}, fmt.Errorf(
			"obligation completeness: exemption for %+v names a declaration %q this run did not produce",
			claim.Subject, responsible)
	}

	switch claim.Kind {
	case ExemptionOutOfScopeDeclaration:
		role := classifyDeclaration(function)
		if role.InScope() {
			return ExemptionClaim{}, fmt.Errorf(
				"obligation completeness: exemption for %+v claims %q is out of scope, "+
					"but classifyDeclaration says it is in scope -- refused, not counted",
				claim.Subject, responsible)
		}
		// The verified reason is classifyDeclaration's own, not the
		// caller's -- the claim's Reason is retained for readability but
		// the mechanical fact is re-derived, never trusted.
		return ExemptionClaim{Subject: claim.Subject, Kind: claim.Kind, Reason: role.Excluded}, nil
	default:
		return ExemptionClaim{}, fmt.Errorf(
			"obligation completeness: exemption kind %q has no verification rule", claim.Kind)
	}
}

// responsibleDeclarationName names the one declaration whose scope decides
// whether a subject may be mechanically exempted: the caller for a
// dependency, the declaration itself for a boundary.
func responsibleDeclarationName(subject ObligationSubject) string {
	if subject.Kind == SubjectDependency {
		for index := range subject.Name {
			if subject.Name[index] == '-' && index+1 < len(subject.Name) && subject.Name[index+1] == '>' {
				return subject.Name[:index]
			}
		}
	}
	return subject.Name
}
