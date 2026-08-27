package pipeline

import (
	"fmt"
	"sort"
	"strings"
)

// PIPE-167a: the retry-bound registry.
//
// The operator's directive is that every retry bound in the harness be
// sensible and configured. This repository's doctrine reads "configured" as
// REGISTERED AND JUSTIFIED, not env-tunable, and the distinction is the whole
// design: a retry count here participates in gate behaviour. How many times a
// run is taught the case ladder decides whether atom-case-synthesis converges;
// how many times a model turn may be repaired decides whether an attempt ends
// in a verdict or in a repair loop. Those are SEMANTICS. An environment knob
// on a gate-adjacent bound is a configuration surface for gaming convergence --
// set the backstop to fifty and a run that never learns looks like a run that
// eventually did. The one member that is genuinely operational, the provider
// transport backoff ceiling, is marked RuntimeTunable and is the only one.
//
// The inventory this registers: ONE typed policy (providers.RetryPolicy) and
// sixteen bare constants scattered across five packages, none registered, none
// cross-checked, rationales living in comments where they lived at all -- and
// no coherence between, say, caseRoundBackstop=8 and propertyRoundBackstop=3
// beyond archaeology.
//
// REGISTRATION, NOT RELOCATION. This is the pipeline.Checks pattern applied to
// bounds instead of stages. The constants stay exactly where they are and keep
// governing their own call sites; this table mirrors them, and a source-scan
// conformance test asserts the mirror is faithful in BOTH directions -- every
// retry-shaped constant in the covered packages is registered, and every
// registered bound still matches the constant it names. Moving them here would
// make every call site import this package to read a number it already had,
// which is how a registry becomes a dependency instead of a record.
//
// The check is a SOURCE SCAN rather than a compile-time reference for a
// structural reason, not a stylistic one: internal/coordinator imports
// internal/pipeline, so this package cannot import it back, and every one of
// these constants is unexported anyway. A registry that could only mirror
// exported symbols in packages below it would cover almost none of them.

// RetryBoundKind is the closed set of reasons a bound exists. The kind is what
// makes two numbers comparable: two ask caps can sensibly be argued against
// each other, and an ask cap and a storage guard cannot.
type RetryBoundKind string

const (
	// RetryBoundModelTurnRepair bounds how many times ONE model turn may be
	// sent back for repair before the attempt gives up on it. These protect
	// the turn loop from a model that cannot produce a well-formed answer.
	RetryBoundModelTurnRepair RetryBoundKind = "model-turn-repair"
	// RetryBoundAskTeachingCap bounds how many times a RUN is taught one
	// category of work. The K7 family. See AskCapPattern: what happens PAST
	// the cap is the fact that separates a safe one from a K7-shaped bug.
	RetryBoundAskTeachingCap RetryBoundKind = "ask-teaching-cap"
	// RetryBoundHarnessRestart bounds restarts or re-derivations the harness
	// itself performs, where the thing retried is the harness's own action
	// rather than the model's.
	RetryBoundHarnessRestart RetryBoundKind = "harness-restart-bound"
	// RetryBoundProviderAttempt bounds physical provider requests and the wait
	// between them -- the transport layer, where a retry costs money and
	// latency and nothing else.
	RetryBoundProviderAttempt RetryBoundKind = "provider-attempt"
	// RetryBoundStorageGuard bounds work inside a repository call, protecting
	// a query or an in-memory pass from an input-sized blowup.
	RetryBoundStorageGuard RetryBoundKind = "storage-guard"
	// RetryBoundPlanningRetry bounds how many times a planning artifact may be
	// revised or re-proposed before the planner stops.
	RetryBoundPlanningRetry RetryBoundKind = "planning-retry"
)

// RetryBoundKinds returns the closed set, sorted.
func RetryBoundKinds() []RetryBoundKind {
	return []RetryBoundKind{
		RetryBoundAskTeachingCap, RetryBoundHarnessRestart,
		RetryBoundModelTurnRepair, RetryBoundPlanningRetry,
		RetryBoundProviderAttempt, RetryBoundStorageGuard,
	}
}

// Valid reports whether kind is one of the six.
func (kind RetryBoundKind) Valid() bool {
	for _, known := range RetryBoundKinds() {
		if kind == known {
			return true
		}
	}
	return false
}

// AskCapPattern records what happens to the work PAST an ask cap, which is the
// only thing separating a safe bound from the defect K7 named.
//
// A TEACHING-CAP bounds the teaching and not the debt: past the cap the run
// stops being taught the category and keeps being told the gate is still
// unsatisfied. The convergence tracker keeps seeing it, and nobody pays for
// the instruction again.
//
// A DEBT-CAP bounds both: past the cap the ask disappears AND the gate stops
// being mentioned. That is the bounded-ask/unbounded-gate defect --
// outstandingWork returns early on an empty part list, so the run declares
// itself finished with the stage still failing, which is the ledger and the
// run disagreeing about one fact. decideCaseRefinement's own comment records
// that rung-2 failure as the wrong answer.
//
// Recording the pattern per entry is the point: the next K7-shaped bug shows
// up as a registry inconsistency -- an ask cap whose pattern says debt-cap
// sitting beside the ones that say teaching-cap -- instead of as another run
// that finished green with a failing gate.
type AskCapPattern string

const (
	// AskCapNotApplicable is the value for every kind that is not an ask cap.
	AskCapNotApplicable AskCapPattern = ""
	// AskCapTeaching bounds the teaching; the gate is still named past the cap.
	AskCapTeaching AskCapPattern = "teaching-cap"
	// AskCapDebt bounds the teaching AND the debt; past the cap the category
	// goes unmentioned. Registered honestly where it is still the behaviour,
	// because hiding it is how it survives.
	AskCapDebt AskCapPattern = "debt-cap"
)

// RetryBoundUnit says how to read Value.
type RetryBoundUnit string

const (
	// RetryUnitRounds counts sendback rounds within one run.
	RetryUnitRounds RetryBoundUnit = "rounds"
	// RetryUnitAttempts counts physical or logical attempts.
	RetryUnitAttempts RetryBoundUnit = "attempts"
	// RetryUnitRestarts counts relaunches of a produced program.
	RetryUnitRestarts RetryBoundUnit = "restarts"
	// RetryUnitRevisions counts revisions of one artifact.
	RetryUnitRevisions RetryBoundUnit = "revisions"
	// RetryUnitItems bounds an in-memory pass by element count.
	RetryUnitItems RetryBoundUnit = "items"
	// RetryUnitBytes carries a size bound in whole bytes.
	//
	// Added by PIPE-171 for the resource bounds in resource_bounds.go.
	// The UNIT vocabulary is deliberately shared between the two tables
	// while the KIND vocabularies are not: a count of milliseconds means
	// the same thing whether it bounds a retry or a flush interval, and
	// two parallel unit types would be one fact under two names, which is
	// the drift CheckVocabulary exists to refuse.
	RetryUnitBytes RetryBoundUnit = "bytes"
	// RetryUnitMilliseconds carries a duration bound; Value is the whole number of
	// milliseconds, so one integer field serves every entry and a reader never
	// has to ask which of two fields is populated.
	RetryUnitMilliseconds RetryBoundUnit = "milliseconds"
)

// RetryBoundUnits returns the closed set, sorted.
func RetryBoundUnits() []RetryBoundUnit {
	return []RetryBoundUnit{
		RetryUnitAttempts, RetryUnitBytes, RetryUnitItems,
		RetryUnitMilliseconds, RetryUnitRestarts, RetryUnitRevisions,
		RetryUnitRounds,
	}
}

// Valid reports whether unit is one of the declared units.
func (unit RetryBoundUnit) Valid() bool {
	for _, known := range RetryBoundUnits() {
		if unit == known {
			return true
		}
	}
	return false
}

// RetryBound is one registered bound, mirroring a constant that stays put.
type RetryBound struct {
	// Name is the source constant's own identifier, which is also the key the
	// source scan matches on. It is not a prettier display name: a registry
	// whose names do not correspond to real identifiers is a registry nothing
	// can check.
	Name string
	// Value is the bound, read according to Unit. Zero is legal ONLY with
	// ZeroByDesign set.
	Value int64
	Kind  RetryBoundKind
	Unit  RetryBoundUnit
	// Pattern is required for RetryBoundAskTeachingCap and must be empty for
	// every other kind.
	Pattern AskCapPattern
	// ZeroByDesign marks a bound whose zero means "declines the authority
	// entirely", never "unbounded".
	//
	// The distinction is why this is a field and not a comment. The codex
	// adapter returns RetryPolicy(0, 0) because CodeFlux's own RetryExecutor
	// is the one accountant for provider attempts, and a second retrier
	// underneath it would spend budget nothing recorded. A reader who cannot
	// tell that zero from a zero meaning "no limit" cannot tell a deliberate
	// subordination from an unbounded loop.
	ZeroByDesign bool
	// RuntimeTunable marks the one class of bound an operator may change at
	// run time. Retry COUNTS are gate semantics and are never tunable; a
	// transport backoff ceiling is an operational latency decision and is.
	RuntimeTunable bool
	// Rationale is one sentence saying why THIS number. An entry whose
	// rationale begins with "ARBITRARY" is a bound nobody has justified yet,
	// recorded as such rather than dressed up -- the audit's finding carried
	// in the table instead of in a document that will drift from it.
	Rationale string
	// Source is "<path>:<const>" so a reader goes from a row to the code.
	Source string
}

// SourcePath is the file half of Source.
func (bound RetryBound) SourcePath() string {
	path, _, _ := strings.Cut(bound.Source, ":")
	return path
}

// Justified reports whether this bound's value has a recovered rationale, as
// opposed to being recorded as arbitrary pending an operator decision.
func (bound RetryBound) Justified() bool {
	// Case-insensitive on purpose. The marker was matched exactly, so
	// "Arbitrary:" and "arbitrary:" -- the two spellings a person types
	// without thinking -- counted as justified. The distinction this registry
	// exists to make is between "8 because the rung-floor formula needs
	// eight" and "8 because 8 was typed", and a marker that depends on the
	// shift key lets the second wear the first's clothes.
	return !strings.HasPrefix(
		strings.ToUpper(strings.TrimSpace(bound.Rationale)), "ARBITRARY")
}

// Validate reports every structural problem with one entry, as data.
//
// THE BOUNDEDNESS INVARIANT lives here: a bound must be finite and positive,
// or explicitly zero-by-design. AGENTS.md's "avoid unbounded goroutines,
// queues, output buffers, retries" is prose until something can check it, and
// this is the checkable form for the retry half of that sentence. A negative
// value is a loop that never runs; a bare zero is indistinguishable from a
// loop with no ceiling, which is the shape the rule forbids.
func (bound RetryBound) Validate() []string {
	var problems []string
	if strings.TrimSpace(bound.Name) == "" {
		problems = append(problems,
			"a bound with no name cannot be matched to a source constant")
	}
	if !bound.Kind.Valid() {
		problems = append(problems, fmt.Sprintf(
			"kind %q is none of the six declared kinds", bound.Kind))
	}
	if !bound.Unit.Valid() {
		problems = append(problems, fmt.Sprintf(
			"unit %q is none of the declared units, so Value cannot be read",
			bound.Unit))
	}
	switch {
	case bound.Value < 0:
		problems = append(problems, fmt.Sprintf(
			"value %d is negative, which is a loop that never runs", bound.Value))
	case bound.Value == 0 && !bound.ZeroByDesign:
		problems = append(problems, "value 0 without ZeroByDesign is "+
			"indistinguishable from an unbounded retry, which AGENTS.md forbids")
	case bound.Value == 0 && !bound.Justified():
		// ZeroByDesign is the ONE field that switches this invariant off, and
		// the only thing standing behind it is the rationale. A zero whose
		// rationale is recorded ARBITRARY asserts that zero declines the
		// authority while admitting nobody knows why -- which is the bare zero
		// the case above refuses, with a boolean in front of it.
		problems = append(problems, "value 0 is ZeroByDesign and its "+
			"rationale is recorded ARBITRARY; ZeroByDesign claims the zero "+
			"declines the authority rather than removing the ceiling, and an "+
			"unjustified claim of that is a bare zero with a flag on it")
	case bound.Value > 0 && bound.ZeroByDesign:
		problems = append(problems, fmt.Sprintf(
			"ZeroByDesign is set on a non-zero value (%d)", bound.Value))
	}
	if bound.Kind == RetryBoundAskTeachingCap {
		if bound.Pattern != AskCapTeaching && bound.Pattern != AskCapDebt {
			problems = append(problems, "an ask cap must declare whether it "+
				"is a teaching-cap or a debt-cap; that is the K7 distinction")
		}
	} else if bound.Pattern != AskCapNotApplicable {
		problems = append(problems, fmt.Sprintf(
			"pattern %q is set on kind %q, which is not an ask cap",
			bound.Pattern, bound.Kind))
	}
	if bound.RuntimeTunable && bound.Kind != RetryBoundProviderAttempt {
		problems = append(problems, fmt.Sprintf(
			"kind %q is marked runtime-tunable; retry counts are gate "+
				"semantics and only the provider transport layer is operational",
			bound.Kind))
	}
	if strings.TrimSpace(bound.Rationale) == "" {
		problems = append(problems, "a bound with no rationale is the state "+
			"this registry exists to end; record ARBITRARY explicitly instead")
	}
	path, constant, found := strings.Cut(bound.Source, ":")
	switch {
	case !found || strings.TrimSpace(path) == "" || strings.TrimSpace(constant) == "":
		problems = append(problems, fmt.Sprintf(
			"source %q is not <path>:<const>", bound.Source))
	case constant != bound.Name:
		problems = append(problems, fmt.Sprintf(
			"source names constant %q but the entry is named %q",
			constant, bound.Name))
	}
	return problems
}

// ValidateRetryBounds checks every entry and the table as a whole.
func ValidateRetryBounds(bounds []RetryBound) []string {
	var problems []string
	seen := map[string]string{}
	for _, bound := range bounds {
		for _, problem := range bound.Validate() {
			problems = append(problems, bound.Name+": "+problem)
		}
		if previous, duplicate := seen[bound.Name]; duplicate {
			problems = append(problems, fmt.Sprintf(
				"%s: registered twice (%s and %s)",
				bound.Name, previous, bound.Source))
		}
		seen[bound.Name] = bound.Source
	}
	sort.Strings(problems)
	return problems
}

// RetryBoundsOfKind groups the registry, which is how a reader compares two
// numbers that are actually comparable.
func RetryBoundsOfKind(kind RetryBoundKind) []RetryBound {
	var matching []RetryBound
	for _, bound := range RetryBounds {
		if bound.Kind == kind {
			matching = append(matching, bound)
		}
	}
	return matching
}

// RetryBoundNamed returns one bound by its constant name.
func RetryBoundNamed(name string) (RetryBound, bool) {
	for _, bound := range RetryBounds {
		if bound.Name == name {
			return bound, true
		}
	}
	return RetryBound{}, false
}
