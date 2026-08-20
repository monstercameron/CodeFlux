// Package domain: the three tiers §31 names and M21 never gave a payload
// (MEM-051, docs/memory-subsystem.md §4.5).
//
// memory_candidacy_funnel.go could classify an observation into these three
// tiers and then had nowhere to put it, which is why the funnel had no
// production caller: a classifier whose verdict cannot be stored refuses
// nothing in fact. These are the payloads.
package domain

import (
	"encoding/json"
	"strings"
)

// MechanicalRuleMode says whether a mechanical rule is measuring itself or
// deciding.
type MechanicalRuleMode string

const (
	// MechanicalRuleModeWarn records what the rule would have said and changes
	// nothing. Every rule starts here.
	MechanicalRuleModeWarn MechanicalRuleMode = "warn"
	// MechanicalRuleModeEnforce lets the rule fail work.
	MechanicalRuleModeEnforce MechanicalRuleMode = "enforce"
)

// IsValid reports whether the mode is declared.
func (value MechanicalRuleMode) IsValid() bool {
	return value == MechanicalRuleModeWarn || value == MechanicalRuleModeEnforce
}

// MinimumMechanicalRuleReplays is the sample below which a false-positive rate
// says nothing.
//
// MEM-064's rule applied to the promotion bar: a rule replayed twice with no
// false positives has a measured rate of zero and has demonstrated nothing, and
// reading that as "clean" would let a rule reach enforce on two lucky replays.
const MinimumMechanicalRuleReplays = 20

// MaximumMechanicalRuleFalsePositivePercent is the ceiling for leaving warn
// mode (§4.4 governance thresholds, MEM-015).
const MaximumMechanicalRuleFalsePositivePercent = 5

// MechanicalRuleContent is a machine-checkable predicate over a repository
// (MEM-015). The correctness domain, and the only new kind that climbs to L4.
//
// THE TWO COUNTERS ARE THE PROMOTION BAR AND THEY LIVE ON THE ARTIFACT, not in
// a recomputation somewhere else, so Mode can never reach enforce without the
// evidence sitting beside it in the same row. A rule that could be flipped to
// enforce by an argument rather than by a replay count is a rule that fails
// work on somebody's opinion.
type MechanicalRuleContent struct {
	Repository RepositoryID `json:"repository"`
	// PredicateKind reuses the applicability-predicate vocabulary rather than
	// inventing a second one, so the two machine-checkable things in this
	// subsystem stay describable in the same terms.
	PredicateKind string `json:"predicate_kind"`
	// PredicateJSON is the machine-checkable form. Checked as JSON here and
	// interpreted by whoever owns PredicateKind.
	PredicateJSON string `json:"predicate_json"`
	// StatementRedacted is the human rendering. Never the checked artefact --
	// a rule that carried the file it objects to would put source text into
	// every prompt that retrieves it.
	StatementRedacted string             `json:"statement_redacted"`
	Mode              MechanicalRuleMode `json:"mode"`
	// ReplayAcceptedRevisions is how many accepted revisions the predicate ran
	// against; FalsePositiveCount is how often it objected to one of them.
	ReplayAcceptedRevisions int             `json:"replay_accepted_revisions"`
	FalsePositiveCount      int             `json:"false_positive_count"`
	Binding                 RevisionBinding `json:"binding"`
}

// Validate checks required fields, the counters, and that enforce mode is
// earned rather than declared.
func (value MechanicalRuleContent) Validate() error {
	switch {
	case value.Repository.IsZero():
		return valueError("memory.mechanical_rule.repository", "must not be empty")
	case strings.TrimSpace(value.PredicateKind) == "":
		return valueError("memory.mechanical_rule.predicate_kind", "must not be empty")
	case !json.Valid([]byte(value.PredicateJSON)):
		return valueError("memory.mechanical_rule.predicate_json", "must be valid JSON")
	case strings.TrimSpace(value.StatementRedacted) == "":
		return valueError("memory.mechanical_rule.statement_redacted", "must not be empty")
	case !value.Mode.IsValid():
		return valueError("memory.mechanical_rule.mode", "is not declared")
	case value.ReplayAcceptedRevisions < 0 || value.FalsePositiveCount < 0:
		return valueError("memory.mechanical_rule.replay_accepted_revisions", "must not be negative")
	case value.FalsePositiveCount > value.ReplayAcceptedRevisions:
		return valueError("memory.mechanical_rule.false_positive_count",
			"cannot exceed the replays it was counted over")
	case value.Mode == MechanicalRuleModeEnforce && !value.MayEnforce():
		return valueError("memory.mechanical_rule.mode",
			"cannot enforce until it has replayed clean enough against enough accepted revisions")
	default:
		return value.Binding.Validate()
	}
}

// MayEnforce reports whether the recorded replay evidence clears the bar.
func (value MechanicalRuleContent) MayEnforce() bool {
	if value.ReplayAcceptedRevisions < MinimumMechanicalRuleReplays {
		return false
	}
	return value.FalsePositiveCount*100 <=
		MaximumMechanicalRuleFalsePositivePercent*value.ReplayAcceptedRevisions
}

// RoutingEvidenceReachedBy says how a rung was arrived at.
type RoutingEvidenceReachedBy string

const (
	// RoutingEvidenceSeeded means the rung was chosen up front.
	RoutingEvidenceSeeded RoutingEvidenceReachedBy = "seeded"
	// RoutingEvidenceClimbed means the ladder walked up to it after a failure.
	RoutingEvidenceClimbed RoutingEvidenceReachedBy = "climbed"
)

// IsValid reports whether the value is declared.
func (value RoutingEvidenceReachedBy) IsValid() bool {
	return value == RoutingEvidenceSeeded || value == RoutingEvidenceClimbed
}

// RoutingEvidenceContent is a cost observation about a routing key (MEM-022).
//
// The `spend` domain, and structurally barred from every correctness gate by
// the admissibility axis: knowing that a rung worked for a shape of task says
// nothing about whether a program is right, and the axis is what stops a cheap
// observation being read as a correctness claim.
//
// REPOSITORY IS HERE AND §4.5's SHAPE DOES NOT LIST IT. Every revision row
// carries content_repository_id NOT NULL, and a routing key is observed while
// working in a repository, so the field is the honest way to satisfy that
// rather than a widening of the claim -- the claim is still about the routing
// key, and ReachedBy is still what §4.18's loop break reads.
type RoutingEvidenceContent struct {
	Repository RepositoryID `json:"repository"`
	// RoutingKey is MEM-022's versioned projection of the task shape.
	RoutingKey string `json:"routing_key"`
	// ProjectionVersion is what MEM-023 compares before reading: a key from
	// another projection version describes a different partition of the task
	// space and is not comparable with this one.
	ProjectionVersion string                   `json:"projection_version"`
	RungObserved      string                   `json:"rung_observed"`
	ReachedBy         RoutingEvidenceReachedBy `json:"reached_by"`
	Attempts          int                      `json:"attempts"`
	Accepted          bool                     `json:"accepted"`
}

// Validate checks required fields.
func (value RoutingEvidenceContent) Validate() error {
	switch {
	case value.Repository.IsZero():
		return valueError("memory.routing_evidence.repository", "must not be empty")
	case strings.TrimSpace(value.RoutingKey) == "":
		return valueError("memory.routing_evidence.routing_key", "must not be empty")
	case strings.TrimSpace(value.ProjectionVersion) == "":
		return valueError("memory.routing_evidence.projection_version",
			"must name the projection version it was observed under")
	case strings.TrimSpace(value.RungObserved) == "":
		return valueError("memory.routing_evidence.rung_observed", "must not be empty")
	case !value.ReachedBy.IsValid():
		return valueError("memory.routing_evidence.reached_by", "is not declared")
	case value.Attempts < 1:
		return valueError("memory.routing_evidence.attempts", "must record at least one attempt")
	default:
		return nil
	}
}

// AdvisoryPatternPromotionRoute says which ladder route produced a pattern.
type AdvisoryPatternPromotionRoute string

const (
	// AdvisoryPatternPromotedByCorroboration is route ③: the same normalised
	// statement across k episodes with disjoint exposure families.
	AdvisoryPatternPromotedByCorroboration AdvisoryPatternPromotionRoute = "corroborate"
	// AdvisoryPatternPromotedByExperiment is route ④: a clean/exposed arm pair.
	AdvisoryPatternPromotedByExperiment AdvisoryPatternPromotionRoute = "experiment"
)

// IsValid reports whether the route is declared.
func (value AdvisoryPatternPromotionRoute) IsValid() bool {
	return value == AdvisoryPatternPromotedByCorroboration ||
		value == AdvisoryPatternPromotedByExperiment
}

// AdvisoryPatternContent is a promoted pattern that may only ever reach an
// agent through a send-back (MEM-017+).
//
// The `navigation` domain, never L4, and never a first-attempt injection: it
// reaches the agent only through the send-back for the gate it is indexed
// against, and only after that gate has actually failed. A pattern that could
// be injected up front would be advice nobody asked for, priced into every run.
//
// IndexedGate is validated against pipeline.ModelBearingStages() at settings
// time by pipeline.ValidateAdvisoryPatternGate rather than here, because domain
// cannot see the pipeline stage vocabulary -- so this checks that a gate was
// named, and that check catches naming one that sends nothing back.
type AdvisoryPatternContent struct {
	Repository RepositoryID `json:"repository"`
	// IndexedGate is the stage whose send-back carries this pattern.
	IndexedGate       string `json:"indexed_gate"`
	StatementRedacted string `json:"statement_redacted"`
	// OriginHypothesis is which hypothesis it was promoted from. Required: a
	// pattern with no origin is one nothing can be traced back through, and the
	// promotion route below is a claim about evidence that must be checkable.
	OriginHypothesis MemoryArtifactID              `json:"origin_hypothesis"`
	PromotedVia      AdvisoryPatternPromotionRoute `json:"promoted_via"`
	// CleanExposedPairs is how many MEM-021 arms were recorded. Required to be
	// positive for the experiment route and meaningless for corroboration.
	CleanExposedPairs int `json:"clean_exposed_pairs"`
}

// Validate checks required fields and that the promotion route agrees with the
// evidence recorded beside it.
func (value AdvisoryPatternContent) Validate() error {
	switch {
	case value.Repository.IsZero():
		return valueError("memory.advisory_pattern.repository", "must not be empty")
	case strings.TrimSpace(value.IndexedGate) == "":
		return valueError("memory.advisory_pattern.indexed_gate",
			"must name the gate whose send-back carries it")
	case strings.TrimSpace(value.StatementRedacted) == "":
		return valueError("memory.advisory_pattern.statement_redacted", "must not be empty")
	case value.OriginHypothesis.IsZero():
		return valueError("memory.advisory_pattern.origin_hypothesis",
			"must name the hypothesis it was promoted from")
	case !value.PromotedVia.IsValid():
		return valueError("memory.advisory_pattern.promoted_via", "is not declared")
	case value.CleanExposedPairs < 0:
		return valueError("memory.advisory_pattern.clean_exposed_pairs", "must not be negative")
	case value.PromotedVia == AdvisoryPatternPromotedByExperiment && value.CleanExposedPairs < 1:
		return valueError("memory.advisory_pattern.clean_exposed_pairs",
			"an experiment-promoted pattern records the arms it was promoted on")
	default:
		return nil
	}
}

// NewMechanicalRuleMemoryContent builds a mechanical-rule content value.
func NewMechanicalRuleMemoryContent(payload MechanicalRuleContent) (MemoryArtifactContent, error) {
	value := MemoryArtifactContent{Kind: MemoryArtifactKindMechanicalRule, MechanicalRule: &payload}
	return value, value.Validate()
}

// NewRoutingEvidenceMemoryContent builds a routing-evidence content value.
func NewRoutingEvidenceMemoryContent(payload RoutingEvidenceContent) (MemoryArtifactContent, error) {
	value := MemoryArtifactContent{Kind: MemoryArtifactKindRoutingEvidence, RoutingEvidence: &payload}
	return value, value.Validate()
}

// NewAdvisoryPatternMemoryContent builds an advisory-pattern content value.
func NewAdvisoryPatternMemoryContent(payload AdvisoryPatternContent) (MemoryArtifactContent, error) {
	value := MemoryArtifactContent{Kind: MemoryArtifactKindAdvisoryPattern, AdvisoryPattern: &payload}
	return value, value.Validate()
}
