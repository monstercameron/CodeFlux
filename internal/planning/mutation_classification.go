package planning

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// R38-TEST-001. Two properties, composed from the domain model rather than
// bolted onto the mutation runner after the fact:
//
//  1. Mutation operators are derived from the semantic relations actually
//     present in a program's SemanticRelation set (DeriveMutationOperators
//     below) -- a program with no arithmetic relation yields no arithmetic
//     operator, rather than a fixed operator table being applied uniformly
//     regardless of what the program actually contains.
//  2. Every mutant carries one of four classifications -- equivalent,
//     irrelevant, distinct, or unknown -- before any score is computed, and
//     that ordering is enforced structurally by MutationScoringLedger below,
//     not just documented. The failure mode this exists to close: a
//     survivor (a mutant the suite did not catch) gets quietly reclassified
//     as "equivalent" after scoring to rescue a score that would otherwise
//     fall below threshold. Classifying after scoring makes that
//     reclassification indistinguishable from an honest equivalence proof
//     made in advance; classifying before scoring, and refusing any
//     classification change once scoring has happened, closes the gap.
//
// Composition note (per the fan-out coordination for this rung): a sibling
// lane owns R36-SPINE-013, extending equivalent-mutant recognition only for
// proven pure min/max selection ties and retaining resource-limit mutations
// as hard obligations. ClassifyResourceLimitMutant below is the seam that
// meets that lane: it is the one place a resource-limit mutant (see
// resource_domain_obligations.go's ResourceLimitKind) is allowed to become
// Equivalent, and only when the caller supplies proof of a pure min/max tie.
// Every other resource-limit mutant defaults to Distinct -- a hard
// test/review obligation, never silently dropped.

// MutantClassification is one of the four dispositions R38-TEST-001 requires
// every mutant to carry before scoring.
type MutantClassification string

const (
	// ClassificationEquivalent means the mutant is mechanically proven to
	// produce no observable behavior difference from the original -- the
	// existing EquivalentReason discipline in agent_stage_mutation.go is
	// this classification's evidence.
	ClassificationEquivalent MutantClassification = "equivalent"
	// ClassificationIrrelevant means the mutant is behaviorally different
	// but outside what this run's tests are answerable for (for example,
	// outside the attributed change, or in code excluded from scoring by
	// policy) -- distinct from ClassificationEquivalent, whose claim is "no
	// difference," not "a difference nobody is scoring."
	ClassificationIrrelevant MutantClassification = "irrelevant"
	// ClassificationDistinct means the mutant is a genuine behavioral
	// obligation: caught mutants of this classification are the only ones
	// that can ever count toward a passing score.
	ClassificationDistinct MutantClassification = "distinct"
	// ClassificationUnknown means no classification decision was made. It is
	// a real classification a caller may assign explicitly, and it is also
	// what MutationScoringLedger.Score assigns to any mutant that reaches
	// scoring having never been classified at all -- see Score's doc
	// comment for why that default can only ever hurt a score, never help
	// it.
	ClassificationUnknown MutantClassification = "unknown"
)

var validMutantClassifications = []MutantClassification{
	ClassificationEquivalent, ClassificationIrrelevant,
	ClassificationDistinct, ClassificationUnknown,
}

// Valid reports whether classification is one of the four R38-TEST-001
// recognizes.
func (classification MutantClassification) Valid() bool {
	for _, candidate := range validMutantClassifications {
		if candidate == classification {
			return true
		}
	}
	return false
}

// MutantOutcome is what happened when one mutant was run against the suite.
type MutantOutcome string

const (
	MutantCaught   MutantOutcome = "caught"
	MutantSurvived MutantOutcome = "survived"
)

// Valid reports whether outcome is a recognized MutantOutcome.
func (outcome MutantOutcome) Valid() bool {
	return outcome == MutantCaught || outcome == MutantSurvived
}

// MutationScore is the tabulated result of MutationScoringLedger.Score.
//
// Percent is computed as DistinctCaught / (Distinct + Unknown) * 100.
// Equivalent and irrelevant mutants are excluded from both the numerator and
// the denominator entirely -- they answer no question this score is asking.
// Unknown mutants are held in the denominator (an unresolved mutant is not
// evidence the suite is adequate) but can never appear in the numerator
// regardless of their recorded MutantOutcome, so an unknown mutant can only
// ever lower Percent or leave it unchanged; it can never raise it.
type MutationScore struct {
	Equivalent     int
	Irrelevant     int
	Distinct       int
	DistinctCaught int
	Unknown        int
	Percent        float64
}

// MutationScoringLedger enforces classify-before-score ordering for one
// mutation run.
//
// The zero value is not usable; construct with NewMutationScoringLedger.
type MutationScoringLedger struct {
	classifications map[string]MutantClassification
	outcomes        map[string]MutantOutcome
	scored          bool
}

// NewMutationScoringLedger constructs an empty ledger.
func NewMutationScoringLedger() *MutationScoringLedger {
	return &MutationScoringLedger{
		classifications: make(map[string]MutantClassification),
		outcomes:        make(map[string]MutantOutcome),
	}
}

// Classify records mutantID's classification.
//
// Refused once the ledger has been scored (Score has been called): this is
// the structural half of the ordering property, closing exactly the failure
// mode this file exists to prevent -- a survivor reclassified as equivalent
// after the score that survivor would have failed has already been
// computed. The refusal is unconditional (it does not matter which
// classification is being changed to which), because any post-score
// reclassification -- not only the equivalent-rescue case -- would let a
// classification be chosen with knowledge of the score it produces, which is
// the same defect by a different door.
func (ledger *MutationScoringLedger) Classify(
	mutantID string, classification MutantClassification,
) error {
	if mutantID == "" {
		return errors.New("a mutant classification requires a mutant ID")
	}
	if !classification.Valid() {
		return fmt.Errorf("%q is not one of the four recognized mutant classifications", classification)
	}
	if ledger.scored {
		return fmt.Errorf(
			"ledger has already been scored; reclassifying mutant %q to %q "+
				"is refused", mutantID, classification)
	}
	ledger.classifications[mutantID] = classification
	return nil
}

// RecordOutcome records what happened when mutantID was run against the
// suite. Safe to call before or after Classify for the same mutant; Score is
// where classification completeness is actually enforced.
func (ledger *MutationScoringLedger) RecordOutcome(mutantID string, outcome MutantOutcome) error {
	if mutantID == "" {
		return errors.New("a mutant outcome requires a mutant ID")
	}
	if !outcome.Valid() {
		return fmt.Errorf("%q is not a recognized mutant outcome", outcome)
	}
	ledger.outcomes[mutantID] = outcome
	return nil
}

// Score tabulates every mutant with a recorded outcome into a MutationScore.
//
// This is the ordering assertion R38-TEST-001 requires made structural: any
// mutant that has a recorded outcome but was never classified is refused
// here, and Score returns an error naming it rather than silently
// classifying it. A caller that wants an unresolved mutant to count as
// unknown must say so explicitly by calling
// Classify(id, ClassificationUnknown) before Score -- exactly matching
// "every mutant carries one of the four classifications before any score is
// computed." Score can therefore never succeed on a mutant that was
// scored before it was classified: the call ordering is the safety
// property, not merely a convention.
//
// Once Score succeeds, the ledger is frozen: subsequent Classify calls are
// refused (see Classify's doc comment).
func (ledger *MutationScoringLedger) Score() (MutationScore, error) {
	if ledger.scored {
		return MutationScore{}, errors.New("ledger has already been scored")
	}
	ids := make([]string, 0, len(ledger.outcomes))
	for id := range ledger.outcomes {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var unclassified []string
	for _, id := range ids {
		if _, ok := ledger.classifications[id]; !ok {
			unclassified = append(unclassified, id)
		}
	}
	if len(unclassified) > 0 {
		return MutationScore{}, fmt.Errorf(
			"scoring was attempted before classification for %d mutant(s) "+
				"(%v); every mutant must carry a classification before a "+
				"score can be computed", len(unclassified), unclassified)
	}

	var score MutationScore
	for _, id := range ids {
		classification := ledger.classifications[id]
		outcome := ledger.outcomes[id]
		switch classification {
		case ClassificationEquivalent:
			score.Equivalent++
		case ClassificationIrrelevant:
			score.Irrelevant++
		case ClassificationDistinct:
			score.Distinct++
			if outcome == MutantCaught {
				score.DistinctCaught++
			}
		case ClassificationUnknown:
			score.Unknown++
			// An unknown mutant is never counted as caught for scoring
			// purposes, regardless of its actual recorded outcome: it holds
			// the denominator down (see the field doc comments on
			// MutationScore) but is structurally barred from the numerator,
			// so it can only ever lower Percent or leave it unchanged.
		}
	}
	denominator := score.Distinct + score.Unknown
	if denominator > 0 {
		score.Percent = float64(score.DistinctCaught) / float64(denominator) * 100
	} else {
		score.Percent = 100
	}
	ledger.scored = true
	return score, nil
}

// Classification returns the classification currently recorded for mutantID
// and whether one has been recorded at all. Exposed so a caller (or a test)
// can confirm a classification was left unchanged by a refused Classify
// call, without reaching into ledger internals.
func (ledger *MutationScoringLedger) Classification(mutantID string) (MutantClassification, bool) {
	classification, ok := ledger.classifications[mutantID]
	return classification, ok
}

// ClassifyResourceLimitMutant is the seam R36-SPINE-013 composes against
// (see this file's package doc comment above): it is the one path by which
// a mutation on a resource-domain limit (resource_domain_obligations.go's
// ResourceLimitKind) may be classified equivalent, and it requires the
// caller to supply mechanical proof of a pure min/max selection tie rather
// than accepting the classification on request.
//
// Any resource-limit mutant without that proof is classified Distinct: a
// hard test/review obligation, never silently dropped to equivalent or left
// unknown just because it concerns a resource limit rather than ordinary
// program logic.
func ClassifyResourceLimitMutant(kind ResourceLimitKind, provenPureMinMaxTie bool) (MutantClassification, error) {
	if !kind.Valid() {
		return "", fmt.Errorf(
			"%q is not one of the five resource-domain limit kinds", kind)
	}
	if provenPureMinMaxTie {
		return ClassificationEquivalent, nil
	}
	return ClassificationDistinct, nil
}

// DomainMutationOperator names a class of mutation the semantic relations
// actually present in a program license generating candidates for
// (R38-TEST-001). A program that never exercises a given relational shape
// yields no candidates of the matching operator class -- there is no fixed
// operator table applied uniformly regardless of what the program contains.
type DomainMutationOperator string

const (
	// MutationOperatorArithmetic covers relations describing numeric
	// computation: sums, counts, offsets, capacities.
	MutationOperatorArithmetic DomainMutationOperator = "arithmetic"
	// MutationOperatorComparison covers relations describing an ordering,
	// threshold, or boundary test.
	MutationOperatorComparison DomainMutationOperator = "comparison"
	// MutationOperatorBooleanControl covers relations describing a
	// conjunction, disjunction, or branch condition.
	MutationOperatorBooleanControl DomainMutationOperator = "boolean-control"
	// MutationOperatorEffect covers relations describing an externally
	// visible effect (a write, a call, a mutation of durable state).
	MutationOperatorEffect DomainMutationOperator = "effect"
	// MutationOperatorResourceBoundary covers relations describing a
	// cardinality, allocation, or capacity boundary -- the same domain
	// resource_domain_obligations.go's ResourceLimitKind names.
	MutationOperatorResourceBoundary DomainMutationOperator = "resource-boundary"
)

// relationOperatorKeywords maps a substring this function recognizes inside
// a SemanticRelation.Kind tag to the domain mutation operator its presence
// licenses. SemanticRelation.Kind is a free-form string in the planning
// graph (graph.go documents no closed set for it), so recognition is by
// keyword rather than exact match; the keyword list is deliberately narrow
// and documented here rather than left implicit, so a relation kind this
// function does not recognize contributes no operator rather than being
// guessed into one by accident.
var relationOperatorKeywords = map[string]DomainMutationOperator{
	"arithmetic":  MutationOperatorArithmetic,
	"numeric":     MutationOperatorArithmetic,
	"count":       MutationOperatorArithmetic,
	"comparison":  MutationOperatorComparison,
	"boundary":    MutationOperatorComparison,
	"threshold":   MutationOperatorComparison,
	"boolean":     MutationOperatorBooleanControl,
	"control":     MutationOperatorBooleanControl,
	"branch":      MutationOperatorBooleanControl,
	"effect":      MutationOperatorEffect,
	"resource":    MutationOperatorResourceBoundary,
	"limit":       MutationOperatorResourceBoundary,
	"cardinality": MutationOperatorResourceBoundary,
	"capacity":    MutationOperatorResourceBoundary,
}

// DeriveMutationOperators reports which domain mutation operators the
// supplied semantic relations and resource-domain obligations license.
//
// relations is scanned for SemanticRelation.Kind tags matching
// relationOperatorKeywords; resourceObligations, if non-empty, always adds
// MutationOperatorResourceBoundary, since a compiled resource-domain
// obligation is definitionally a resource boundary regardless of how the
// relation that produced it happened to be tagged.
//
// The result is sorted and deduplicated. A program with no arithmetic
// relation and no resource-domain obligation yields neither
// MutationOperatorArithmetic nor MutationOperatorResourceBoundary in the
// result -- there is nothing here mimicking a fixed operator table applied
// regardless of program content.
func DeriveMutationOperators(
	relations []SemanticRelation,
	resourceObligations []ResourceDomainObligation,
) []DomainMutationOperator {
	present := make(map[DomainMutationOperator]bool)
	for _, relation := range relations {
		lowered := strings.ToLower(relation.Kind)
		for keyword, operator := range relationOperatorKeywords {
			if strings.Contains(lowered, keyword) {
				present[operator] = true
			}
		}
	}
	if len(resourceObligations) > 0 {
		present[MutationOperatorResourceBoundary] = true
	}

	operators := make([]DomainMutationOperator, 0, len(present))
	for operator := range present {
		operators = append(operators, operator)
	}
	sort.Slice(operators, func(first, second int) bool {
		return operators[first] < operators[second]
	})
	return operators
}
