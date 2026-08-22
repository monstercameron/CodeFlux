package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// PIPE-139cm. Refines every Rung 33 prompt boundary (PIPE-139cl) against an
// aggressively adversarial coding-agent review across eight named axes. Five
// of them -- task completeness, usable repository context, plan/tool
// compatibility, patch/test affordances, and contradictory instructions --
// are decided here mechanically, from the retained boundary content alone,
// with no live model or human in the loop. The remaining three -- impossible
// verification demands, routing/model floor, and monotonic frontier
// reduction -- genuinely need judgement this offline artifact cannot supply,
// so they are recorded as explicit obligations rather than faked as checks.

// PromptBoundaryEnvelope is the retained redacted shape of one provider
// prompt. It reuses the same six-way split PIPE-139cf's byte-count
// projection (agent_prompt_projections / migration 000049) already reports,
// but carries the actual bounded redacted text, not only its length.
type PromptBoundaryEnvelope struct {
	TaskGoalRedacted          string `json:"task_goal_redacted"`
	RepositoryContextRedacted string `json:"repository_context_redacted"`
	PlanRedacted              string `json:"plan_redacted"`
	FactualEventsRedacted     string `json:"factual_events_redacted"`
	PreviousResultsRedacted   string `json:"previous_results_redacted"`
	// ClaimsRepositoryContext records whether this boundary's own task/schema
	// says repository context is needed. A structured-planning boundary may
	// legitimately claim none; an implementation or repair boundary claiming
	// none is itself reviewable, but that is a judgement call this package
	// leaves to the axes that need it -- this field only supplies the fact
	// the mechanical usable-repository-context axis checks against.
	ClaimsRepositoryContext bool `json:"claims_repository_context"`
}

// PromptBoundarySchema is the retained redacted shape of one provider tool
// schema: the exact tool names offered, and the reply's required top-level
// fields, both exactly as declared to the model for this boundary.
type PromptBoundarySchema struct {
	ToolNames           []string `json:"tool_names"`
	ReplyRequiredFields []string `json:"reply_required_fields"`
}

// ErrPromptBoundaryBindingMismatch classifies a retained prompt/schema/reply
// triple that cannot actually belong together.
var ErrPromptBoundaryBindingMismatch = errors.New("prompt boundary retained content is not bound to its boundary")

// ParsePromptBoundaryEnvelope decodes the retained redacted prompt JSON
// storage persists verbatim.
func ParsePromptBoundaryEnvelope(raw string) (PromptBoundaryEnvelope, error) {
	var envelope PromptBoundaryEnvelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return PromptBoundaryEnvelope{}, fmt.Errorf(
			"%w: prompt is not a valid retained envelope: %v", ErrPromptBoundaryBindingMismatch, err,
		)
	}
	return envelope, nil
}

// ParsePromptBoundarySchema decodes the retained redacted schema JSON.
func ParsePromptBoundarySchema(raw string) (PromptBoundarySchema, error) {
	var schema PromptBoundarySchema
	if err := json.Unmarshal([]byte(raw), &schema); err != nil {
		return PromptBoundarySchema{}, fmt.Errorf(
			"%w: schema is not a valid retained schema: %v", ErrPromptBoundaryBindingMismatch, err,
		)
	}
	return schema, nil
}

// ValidatePromptBoundaryBinding refuses a retained schema/reply pair that
// cannot actually belong together: a reply that is not a JSON object, or one
// that omits a field the retained schema declared required. This is the
// mechanical half of the contradictory-instructions axis -- a schema and
// reply that disagree are refusable without a model.
func ValidatePromptBoundaryBinding(schema PromptBoundarySchema, replyRedactedJSON string) error {
	var reply map[string]json.RawMessage
	if err := json.Unmarshal([]byte(replyRedactedJSON), &reply); err != nil {
		return fmt.Errorf("%w: reply is not a JSON object: %v", ErrPromptBoundaryBindingMismatch, err)
	}
	var missing []string
	for _, field := range schema.ReplyRequiredFields {
		if _, ok := reply[field]; !ok {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf(
			"%w: reply omits schema-required field(s) %s",
			ErrPromptBoundaryBindingMismatch, strings.Join(missing, ", "),
		)
	}
	return nil
}

// PromptBoundaryReviewAxis is the closed set of eight challenges PIPE-139cm's
// hostile review must raise against every retained boundary.
type PromptBoundaryReviewAxis string

const (
	PromptBoundaryReviewAxisTaskCompleteness              PromptBoundaryReviewAxis = "task-completeness"
	PromptBoundaryReviewAxisUsableRepositoryContext       PromptBoundaryReviewAxis = "usable-repository-context"
	PromptBoundaryReviewAxisPlanToolCompatibility         PromptBoundaryReviewAxis = "plan-tool-compatibility"
	PromptBoundaryReviewAxisPatchTestAffordances          PromptBoundaryReviewAxis = "patch-test-affordances"
	PromptBoundaryReviewAxisContradictoryInstructions     PromptBoundaryReviewAxis = "contradictory-instructions"
	PromptBoundaryReviewAxisImpossibleVerificationDemands PromptBoundaryReviewAxis = "impossible-verification-demands"
	PromptBoundaryReviewAxisRoutingModelFloor             PromptBoundaryReviewAxis = "routing-model-floor"
	PromptBoundaryReviewAxisMonotonicFrontierReduction    PromptBoundaryReviewAxis = "monotonic-frontier-reduction"
)

var promptBoundaryReviewAxes = []PromptBoundaryReviewAxis{
	PromptBoundaryReviewAxisTaskCompleteness,
	PromptBoundaryReviewAxisUsableRepositoryContext,
	PromptBoundaryReviewAxisPlanToolCompatibility,
	PromptBoundaryReviewAxisPatchTestAffordances,
	PromptBoundaryReviewAxisContradictoryInstructions,
	PromptBoundaryReviewAxisImpossibleVerificationDemands,
	PromptBoundaryReviewAxisRoutingModelFloor,
	PromptBoundaryReviewAxisMonotonicFrontierReduction,
}

// AllPromptBoundaryReviewAxes returns the complete declared axis set.
func AllPromptBoundaryReviewAxes() []PromptBoundaryReviewAxis {
	return append([]PromptBoundaryReviewAxis(nil), promptBoundaryReviewAxes...)
}

func (axis PromptBoundaryReviewAxis) IsValid() bool {
	return containsState(promptBoundaryReviewAxes, axis)
}

// MechanicallyCheckable reports whether hostile review can decide this axis
// from the retained boundary alone, with no live model or human judgement.
func (axis PromptBoundaryReviewAxis) MechanicallyCheckable() bool {
	switch axis {
	case PromptBoundaryReviewAxisTaskCompleteness,
		PromptBoundaryReviewAxisUsableRepositoryContext,
		PromptBoundaryReviewAxisPlanToolCompatibility,
		PromptBoundaryReviewAxisPatchTestAffordances,
		PromptBoundaryReviewAxisContradictoryInstructions:
		return true
	default:
		return false
	}
}

// PromptBoundaryReviewOutcome is what hostile review decided for one axis.
type PromptBoundaryReviewOutcome string

const (
	PromptBoundaryReviewOutcomePassed             PromptBoundaryReviewOutcome = "passed"
	PromptBoundaryReviewOutcomeRefused            PromptBoundaryReviewOutcome = "refused"
	PromptBoundaryReviewOutcomeObligationRecorded PromptBoundaryReviewOutcome = "obligation-recorded"
)

var promptBoundaryReviewOutcomes = []PromptBoundaryReviewOutcome{
	PromptBoundaryReviewOutcomePassed,
	PromptBoundaryReviewOutcomeRefused,
	PromptBoundaryReviewOutcomeObligationRecorded,
}

// AllPromptBoundaryReviewOutcomes returns the complete declared outcome set.
func AllPromptBoundaryReviewOutcomes() []PromptBoundaryReviewOutcome {
	return append([]PromptBoundaryReviewOutcome(nil), promptBoundaryReviewOutcomes...)
}

func (outcome PromptBoundaryReviewOutcome) IsValid() bool {
	return containsState(promptBoundaryReviewOutcomes, outcome)
}

// PromptBoundaryReviewFinding is one axis's result for one retained
// boundary.
type PromptBoundaryReviewFinding struct {
	Axis      PromptBoundaryReviewAxis
	Outcome   PromptBoundaryReviewOutcome
	Rationale string
}

// ErrPromptBoundaryReviewFinding classifies a review finding whose shape
// cannot have come from an honest review of its axis.
var ErrPromptBoundaryReviewFinding = errors.New("invalid prompt boundary review finding")

const maximumReviewRationaleLength = 2048

// ValidatePromptBoundaryReviewFinding refuses a finding whose outcome could
// not have come from that axis's actual review shape: a mechanically
// checkable axis must be decided Passed or Refused, never left as an
// unexamined obligation, and a judgement axis -- which an offline retained-
// boundary review cannot decide without a live model or a human -- must be
// recorded as an obligation rather than faking a check.
func ValidatePromptBoundaryReviewFinding(finding PromptBoundaryReviewFinding) error {
	if !finding.Axis.IsValid() {
		return fmt.Errorf("%w: unknown axis %q", ErrPromptBoundaryReviewFinding, finding.Axis)
	}
	if !finding.Outcome.IsValid() {
		return fmt.Errorf("%w: unknown outcome %q", ErrPromptBoundaryReviewFinding, finding.Outcome)
	}
	trimmed := strings.TrimSpace(finding.Rationale)
	if trimmed == "" || len(finding.Rationale) > maximumReviewRationaleLength {
		return fmt.Errorf(
			"%w: %s finding requires a bounded, non-empty rationale",
			ErrPromptBoundaryReviewFinding, finding.Axis,
		)
	}
	if finding.Axis.MechanicallyCheckable() {
		if finding.Outcome == PromptBoundaryReviewOutcomeObligationRecorded {
			return fmt.Errorf(
				"%w: %s is mechanically checkable and must not be left as an obligation",
				ErrPromptBoundaryReviewFinding, finding.Axis,
			)
		}
		return nil
	}
	if finding.Outcome != PromptBoundaryReviewOutcomeObligationRecorded {
		return fmt.Errorf(
			"%w: %s needs judgement this artifact cannot supply and must be recorded as an obligation, not %s",
			ErrPromptBoundaryReviewFinding, finding.Axis, finding.Outcome,
		)
	}
	return nil
}

func hasToolNamed(names []string, substrings ...string) bool {
	for _, name := range names {
		lower := strings.ToLower(name)
		for _, needle := range substrings {
			if strings.Contains(lower, needle) {
				return true
			}
		}
	}
	return false
}

// EvaluatePromptBoundaryMechanicalAxes runs every mechanically checkable
// PIPE-139cm axis against one retained boundary and returns one finding per
// axis. It never touches the three judgement axes -- see
// ObligationFindingsForJudgementAxes for those.
func EvaluatePromptBoundaryMechanicalAxes(
	kind PromptBoundaryKind,
	envelope PromptBoundaryEnvelope,
	schema PromptBoundarySchema,
	replyRedactedJSON string,
) []PromptBoundaryReviewFinding {
	return []PromptBoundaryReviewFinding{
		evaluateTaskCompleteness(envelope),
		evaluateUsableRepositoryContext(envelope),
		evaluatePlanToolCompatibility(kind, schema),
		evaluatePatchTestAffordances(kind, schema),
		evaluateContradictoryInstructions(schema, replyRedactedJSON),
	}
}

func evaluateTaskCompleteness(envelope PromptBoundaryEnvelope) PromptBoundaryReviewFinding {
	if strings.TrimSpace(envelope.TaskGoalRedacted) == "" {
		return PromptBoundaryReviewFinding{
			Axis: PromptBoundaryReviewAxisTaskCompleteness, Outcome: PromptBoundaryReviewOutcomeRefused,
			Rationale: "retained prompt carries no task goal section, so the task it claims to complete cannot be read back",
		}
	}
	return PromptBoundaryReviewFinding{
		Axis: PromptBoundaryReviewAxisTaskCompleteness, Outcome: PromptBoundaryReviewOutcomePassed,
		Rationale: "retained prompt carries a non-empty task goal section",
	}
}

func evaluateUsableRepositoryContext(envelope PromptBoundaryEnvelope) PromptBoundaryReviewFinding {
	if envelope.ClaimsRepositoryContext && strings.TrimSpace(envelope.RepositoryContextRedacted) == "" {
		return PromptBoundaryReviewFinding{
			Axis: PromptBoundaryReviewAxisUsableRepositoryContext, Outcome: PromptBoundaryReviewOutcomeRefused,
			Rationale: "boundary claims to provide repository context but the retained repository-context section is empty",
		}
	}
	return PromptBoundaryReviewFinding{
		Axis: PromptBoundaryReviewAxisUsableRepositoryContext, Outcome: PromptBoundaryReviewOutcomePassed,
		Rationale: "repository-context claim matches what was actually retained",
	}
}

func evaluatePlanToolCompatibility(kind PromptBoundaryKind, schema PromptBoundarySchema) PromptBoundaryReviewFinding {
	switch {
	case kind == PromptBoundaryKindStructuredPlanning && len(schema.ToolNames) != 0:
		return PromptBoundaryReviewFinding{
			Axis: PromptBoundaryReviewAxisPlanToolCompatibility, Outcome: PromptBoundaryReviewOutcomeRefused,
			Rationale: "structured-planning boundary declares tools, but a planning call has no plan yet to be tool-compatible with",
		}
	case kind != PromptBoundaryKindStructuredPlanning && len(schema.ToolNames) == 0:
		return PromptBoundaryReviewFinding{
			Axis: PromptBoundaryReviewAxisPlanToolCompatibility, Outcome: PromptBoundaryReviewOutcomeRefused,
			Rationale: "implementation/repair boundary declares no tools to execute a plan with",
		}
	default:
		return PromptBoundaryReviewFinding{
			Axis: PromptBoundaryReviewAxisPlanToolCompatibility, Outcome: PromptBoundaryReviewOutcomePassed,
			Rationale: "declared tool set matches what this boundary kind may compatibly use",
		}
	}
}

func evaluatePatchTestAffordances(kind PromptBoundaryKind, schema PromptBoundarySchema) PromptBoundaryReviewFinding {
	if kind == PromptBoundaryKindStructuredPlanning {
		return PromptBoundaryReviewFinding{
			Axis: PromptBoundaryReviewAxisPatchTestAffordances, Outcome: PromptBoundaryReviewOutcomePassed,
			Rationale: "structured-planning boundary makes no patch or test claim",
		}
	}
	hasPatch := hasToolNamed(schema.ToolNames, "patch", "write", "edit")
	hasTest := hasToolNamed(schema.ToolNames, "test", "validate", "verify")
	if !hasPatch || !hasTest {
		return PromptBoundaryReviewFinding{
			Axis: PromptBoundaryReviewAxisPatchTestAffordances, Outcome: PromptBoundaryReviewOutcomeRefused,
			Rationale: fmt.Sprintf(
				"declared tools miss a required affordance (patch affordance present=%v, test affordance present=%v)",
				hasPatch, hasTest,
			),
		}
	}
	return PromptBoundaryReviewFinding{
		Axis: PromptBoundaryReviewAxisPatchTestAffordances, Outcome: PromptBoundaryReviewOutcomePassed,
		Rationale: "declared tools carry both a patch affordance and a test affordance",
	}
}

func evaluateContradictoryInstructions(
	schema PromptBoundarySchema, replyRedactedJSON string,
) PromptBoundaryReviewFinding {
	if err := ValidatePromptBoundaryBinding(schema, replyRedactedJSON); err != nil {
		return PromptBoundaryReviewFinding{
			Axis: PromptBoundaryReviewAxisContradictoryInstructions, Outcome: PromptBoundaryReviewOutcomeRefused,
			Rationale: err.Error(),
		}
	}
	return PromptBoundaryReviewFinding{
		Axis: PromptBoundaryReviewAxisContradictoryInstructions, Outcome: PromptBoundaryReviewOutcomePassed,
		Rationale: "reply satisfies every schema-required field with no contradiction detected",
	}
}

// ObligationFindingsForJudgementAxes returns the three PIPE-139cm axes an
// offline retained-boundary review cannot mechanically decide, each recorded
// as an explicit obligation rather than a faked check.
func ObligationFindingsForJudgementAxes() []PromptBoundaryReviewFinding {
	return []PromptBoundaryReviewFinding{
		{
			Axis:    PromptBoundaryReviewAxisImpossibleVerificationDemands,
			Outcome: PromptBoundaryReviewOutcomeObligationRecorded,
			Rationale: "whether the retained verification demand is actually achievable requires running it against " +
				"live repository state, which a retained prompt/schema/reply triple does not carry",
		},
		{
			Axis:    PromptBoundaryReviewAxisRoutingModelFloor,
			Outcome: PromptBoundaryReviewOutcomeObligationRecorded,
			Rationale: "whether this boundary's model/effort respects the run's routing floor requires the live " +
				"ladder decision, which this offline review does not observe",
		},
		{
			Axis:    PromptBoundaryReviewAxisMonotonicFrontierReduction,
			Outcome: PromptBoundaryReviewOutcomeObligationRecorded,
			Rationale: "whether success here can monotonically reduce the preserved frontier requires the run's " +
				"live convergence/repair-frontier state, not present in a retained prompt/schema/reply triple",
		},
	}
}

// ErrPromptBoundaryReviewIncomplete classifies an attempt to derive a
// boundary decision before every declared axis has been reviewed.
var ErrPromptBoundaryReviewIncomplete = errors.New("prompt boundary review is not yet complete")

// DerivePromptBoundaryDecision derives the one-shot terminal decision
// PIPE-139cl records for a boundary from PIPE-139cm's finding set: Refused
// as soon as any axis was refused, Passed only once all eight axes have
// actually been evaluated and none was refused, and otherwise -- fewer than
// eight distinct axes present -- the review is incomplete and no decision
// may be derived yet. That incompleteness is exactly the "partial database
// report" PIPE-139cl asks for: a boundary can carry findings without yet
// carrying a decision.
func DerivePromptBoundaryDecision(findings []PromptBoundaryReviewFinding) (PromptBoundaryDecisionState, error) {
	seen := make(map[PromptBoundaryReviewAxis]struct{}, len(findings))
	anyRefused := false
	for _, finding := range findings {
		if err := ValidatePromptBoundaryReviewFinding(finding); err != nil {
			return "", err
		}
		if _, duplicate := seen[finding.Axis]; duplicate {
			return "", fmt.Errorf("%w: axis %s reviewed twice", ErrPromptBoundaryReviewFinding, finding.Axis)
		}
		seen[finding.Axis] = struct{}{}
		if finding.Outcome == PromptBoundaryReviewOutcomeRefused {
			anyRefused = true
		}
	}
	if anyRefused {
		return PromptBoundaryDecisionStateRefused, nil
	}
	if len(seen) < len(promptBoundaryReviewAxes) {
		return "", fmt.Errorf(
			"%w: %d of %d axes reviewed", ErrPromptBoundaryReviewIncomplete, len(seen), len(promptBoundaryReviewAxes),
		)
	}
	return PromptBoundaryDecisionStatePassed, nil
}
