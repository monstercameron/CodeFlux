package repair

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
)

type FailureKind string

const (
	FailurePatchInvalid          FailureKind = "PATCH_INVALID"
	FailurePatchScopeViolation   FailureKind = "PATCH_SCOPE_VIOLATION"
	FailurePatchStale            FailureKind = "PATCH_STALE"
	FailurePatchIncomplete       FailureKind = "PATCH_INCOMPLETE"
	FailurePatchRegression       FailureKind = "PATCH_REGRESSION"
	FailurePatchConflict         FailureKind = "PATCH_CONFLICT"
	FailureContextMissing        FailureKind = "CONTEXT_MISSING"
	FailureScopeInsufficient     FailureKind = "SCOPE_INSUFFICIENT"
	FailureRequirementConflict   FailureKind = "REQUIREMENT_CONFLICT"
	FailureReviewGrounding       FailureKind = "REVIEW_GROUNDING_FAILURE"
	FailureUnresolvedSurface     FailureKind = "UNRESOLVED_SURFACE"
	FailureTopologyMisprediction FailureKind = "TOPOLOGY_MISPREDICTION"
	FailureDependencyInvalidated FailureKind = "DEPENDENCY_INVALIDATED"
	FailureOracleMutationAttempt FailureKind = "ORACLE_MUTATION_ATTEMPT"
	FailureStaleAuthority        FailureKind = "STALE_AUTHORITY"
	FailureStaleFrontier         FailureKind = "STALE_FRONTIER"
	FailureL9NewFinding          FailureKind = "L9_NEW_FINDING"
	FailureLeaseLost             FailureKind = "LEASE_LOST"
)

type FailureSignal struct {
	ParseOrApplyFailed, ScopeViolation, StaleBase, OracleIncomplete, GoodRegression, PatchConflict bool
	ContextMissing, ScopeInsufficient, RequirementConflict, ReviewGroundingFailure                 bool
	UnresolvedSurface, TopologyMisprediction, DependencyInvalidated, OracleMutationAttempt         bool
	StaleAuthority, StaleFrontier, L9NewFinding, LeaseLost                                         bool
}

func ClassifyFailure(signal FailureSignal) (FailureKind, error) {
	ordered := []struct {
		yes  bool
		kind FailureKind
	}{{signal.StaleAuthority, FailureStaleAuthority}, {signal.StaleFrontier, FailureStaleFrontier}, {signal.L9NewFinding, FailureL9NewFinding}, {signal.LeaseLost, FailureLeaseLost}, {signal.OracleMutationAttempt, FailureOracleMutationAttempt}, {signal.TopologyMisprediction, FailureTopologyMisprediction}, {signal.DependencyInvalidated, FailureDependencyInvalidated}, {signal.UnresolvedSurface, FailureUnresolvedSurface}, {signal.ReviewGroundingFailure, FailureReviewGrounding}, {signal.RequirementConflict, FailureRequirementConflict}, {signal.StaleBase, FailurePatchStale}, {signal.ScopeViolation, FailurePatchScopeViolation}, {signal.ScopeInsufficient, FailureScopeInsufficient}, {signal.PatchConflict, FailurePatchConflict}, {signal.GoodRegression, FailurePatchRegression}, {signal.OracleIncomplete, FailurePatchIncomplete}, {signal.ContextMissing, FailureContextMissing}, {signal.ParseOrApplyFailed, FailurePatchInvalid}}
	found := FailureKind("")
	for _, item := range ordered {
		if item.yes {
			if found != "" {
				return "", fmt.Errorf("%w: ambiguous failure signals", ErrInvalid)
			}
			found = item.kind
		}
	}
	if found == "" {
		return "", fmt.Errorf("%w: unknown failure stops", ErrInvalid)
	}
	return found, nil
}

type RetryTarget string

const (
	RetryPatcher          RetryTarget = "patcher"
	RetryReviewer         RetryTarget = "reviewer"
	RetryPlanner          RetryTarget = "planner"
	RetryGroupCompiler    RetryTarget = "group-compiler"
	RetryContextProjector RetryTarget = "context-projector"
	RetryScheduler        RetryTarget = "scheduler"
)

type FailurePolicy struct {
	Target                                                       RetryTarget
	Rebase, IncludeFailedOracle, IncludeFailedGOOD, SharpenScope bool
}

func PolicyFor(kind FailureKind) (FailurePolicy, error) {
	switch kind {
	case FailurePatchInvalid:
		return FailurePolicy{Target: RetryPatcher}, nil
	case FailurePatchScopeViolation:
		return FailurePolicy{Target: RetryPatcher, SharpenScope: true}, nil
	case FailurePatchStale:
		return FailurePolicy{Target: RetryPatcher, Rebase: true}, nil
	case FailurePatchIncomplete:
		return FailurePolicy{Target: RetryPatcher, IncludeFailedOracle: true}, nil
	case FailurePatchRegression:
		return FailurePolicy{Target: RetryPatcher, IncludeFailedGOOD: true}, nil
	case FailurePatchConflict:
		return FailurePolicy{Target: RetryGroupCompiler}, nil
	case FailureTopologyMisprediction, FailureDependencyInvalidated, FailureUnresolvedSurface:
		return FailurePolicy{Target: RetryGroupCompiler, SharpenScope: true}, nil
	case FailureOracleMutationAttempt:
		return FailurePolicy{Target: RetryPatcher, IncludeFailedOracle: true, SharpenScope: true}, nil
	case FailureStaleAuthority, FailureStaleFrontier:
		return FailurePolicy{Target: RetryPlanner, Rebase: true}, nil
	case FailureL9NewFinding:
		return FailurePolicy{Target: RetryPlanner}, nil
	case FailureLeaseLost:
		return FailurePolicy{Target: RetryScheduler, Rebase: true}, nil
	case FailureContextMissing:
		return FailurePolicy{Target: RetryContextProjector}, nil
	case FailureScopeInsufficient, FailureRequirementConflict:
		return FailurePolicy{Target: RetryPlanner}, nil
	case FailureReviewGrounding:
		return FailurePolicy{Target: RetryReviewer}, nil
	default:
		return FailurePolicy{}, fmt.Errorf("%w: unknown failure stops", ErrInvalid)
	}
}

type RetryProjectionInput struct {
	Kind                                       FailureKind
	BADIDs                                     []string
	PreviousPatch, Rejection                   string
	AuthorityIDs, ContextIDs                   []string
	AuthorityHash, ContextHash, LatestBaseHash string
	FailedOracle, FailedGOOD                   string
}
type RetryProjection struct {
	Kind                                 FailureKind
	BADIDs                               []string
	PreviousPatch, Rejection             string
	AuthorityIDs, ContextIDs             []string
	AuthorityHash, ContextHash, BaseHash string
	Evidence                             string
	Hash                                 string
}

func ProjectRetry(input RetryProjectionInput) (RetryProjection, error) {
	policy, err := PolicyFor(input.Kind)
	if err != nil {
		return RetryProjection{}, err
	}
	bad, err := canonicalStrings(input.BADIDs)
	if err != nil || len(bad) == 0 {
		return RetryProjection{}, fmt.Errorf("%w: retry requires original BAD ids", ErrInvalid)
	}
	authority, err := canonicalStrings(input.AuthorityIDs)
	if err != nil {
		return RetryProjection{}, err
	}
	context, err := canonicalStrings(input.ContextIDs)
	if err != nil {
		return RetryProjection{}, err
	}
	if strings.TrimSpace(input.PreviousPatch) == "" || strings.TrimSpace(input.Rejection) == "" || validateHash("authority hash", input.AuthorityHash) != nil || validateHash("context hash", input.ContextHash) != nil || validateHash("latest base", input.LatestBaseHash) != nil {
		return RetryProjection{}, fmt.Errorf("%w: incomplete retry projection", ErrInvalid)
	}
	evidence := ""
	if policy.IncludeFailedOracle {
		evidence = input.FailedOracle
	}
	if policy.IncludeFailedGOOD {
		evidence = input.FailedGOOD
	}
	if (policy.IncludeFailedOracle || policy.IncludeFailedGOOD) && strings.TrimSpace(evidence) == "" {
		return RetryProjection{}, fmt.Errorf("%w: retry lacks classified evidence", ErrInvalid)
	}
	p := RetryProjection{input.Kind, bad, input.PreviousPatch, input.Rejection, authority, context, input.AuthorityHash, input.ContextHash, input.LatestBaseHash, evidence, ""}
	p.Hash, err = canonicalHash(p)
	return p, err
}

type ModelClass string

const (
	ModelDeterministic    ModelClass = "deterministic-fixer"
	ModelCheapCoding      ModelClass = "cheap-coding"
	ModelStrongCoding     ModelClass = "strong-coding-reasoning"
	ModelHighestReasoning ModelClass = "highest-reasoning"
)

type ModelEstimate struct {
	Model                 ModelClass
	ExpectedAttempts      float64
	CostPerAttemptMicros  int64
	AcceptanceProbability float64
	Supports              []FailureKind
}
type RoutingDecision struct {
	Failure                        FailureKind
	Model                          ModelClass
	ExpectedCostToAcceptanceMicros int64
	Candidates                     []ModelEstimate
}

func RouteModel(kind FailureKind, estimates []ModelEstimate) (RoutingDecision, error) {
	if _, err := PolicyFor(kind); err != nil {
		return RoutingDecision{}, err
	}
	allowed := minimumClass(kind)
	decision := RoutingDecision{Failure: kind}
	var bestExact *big.Rat
	for _, estimate := range estimates {
		if !slices.Contains(estimate.Supports, kind) || modelRank(estimate.Model) < modelRank(allowed) || estimate.ExpectedAttempts <= 0 || estimate.CostPerAttemptMicros < 0 || estimate.AcceptanceProbability <= 0 || estimate.AcceptanceProbability > 1 {
			continue
		}
		expected, ok := expectedCostToAcceptanceMicros(estimate)
		if !ok {
			continue
		}
		decision.Candidates = append(decision.Candidates, estimate)
		// The comparison is on the EXACT rational, not on the reported int64.
		// Two candidates whose true expected costs differ by less than one
		// micro must still order deterministically, and truncating first would
		// make them tie and hand the decision to whichever came first in the
		// slice.
		if bestExact == nil || expected.Cmp(bestExact) < 0 ||
			(expected.Cmp(bestExact) == 0 && modelRank(estimate.Model) < modelRank(decision.Model)) {
			bestExact, decision.Model = expected, estimate.Model
		}
	}
	if bestExact == nil {
		return RoutingDecision{}, fmt.Errorf("%w: no governed model route", ErrInvalid)
	}
	decision.ExpectedCostToAcceptanceMicros = truncateRatToMicros(bestExact)
	return decision, nil
}
func minimumClass(kind FailureKind) ModelClass {
	switch kind {
	case FailurePatchInvalid:
		return ModelDeterministic
	case FailurePatchIncomplete, FailurePatchRegression, FailurePatchConflict, FailureContextMissing, FailureTopologyMisprediction, FailureDependencyInvalidated, FailureOracleMutationAttempt, FailureUnresolvedSurface:
		return ModelStrongCoding
	case FailureRequirementConflict:
		return ModelHighestReasoning
	default:
		return ModelCheapCoding
	}
}
func modelRank(model ModelClass) int {
	switch model {
	case ModelDeterministic:
		return 1
	case ModelCheapCoding:
		return 2
	case ModelStrongCoding:
		return 3
	case ModelHighestReasoning:
		return 4
	}
	return 0
}

// expectedCostToAcceptanceMicros computes cost-per-attempt x expected-attempts
// / acceptance-probability as an exact rational (PIPE-148i).
//
// WHY THIS IS NOT A FLOAT MULTIPLY.
//
// It used to be `int64(float64(cost) * attempts / probability)`, which breaks
// the repository's own rule that binary floating point is never used for
// currency -- and it broke it in the one place the rule most matters, a
// comparison between candidates. Two models whose true expected costs differ by
// less than the float rounding could compare equal, or compare in the wrong
// order, and the routing decision flipped on a rounding artefact rather than on
// cost. Line 199's rank tie-break exists precisely to make close comparisons
// deterministic, and a float comparison quietly defeated it by deciding the tie
// before the tie-break was reached.
//
// big.Rat.SetFloat64 represents each float64 input EXACTLY -- a float64 is a
// rational -- so nothing is lost converting them, and the multiply and divide
// are then exact. The remaining imprecision belongs to the inputs, where the
// caller can see it, rather than being introduced here where nobody can.
//
// The second result is false for an input that cannot produce a finite cost:
// NaN and the infinities are representable as float64 and are not
// representable as rationals, so they are declined rather than silently
// becoming zero. The caller already filters non-positive probabilities and
// attempts; this is the case that filter cannot express.
func expectedCostToAcceptanceMicros(estimate ModelEstimate) (*big.Rat, bool) {
	// SetFloat64 returns nil for NaN and the infinities, which is the whole
	// reason this returns an ok rather than a value: those are representable
	// as float64 and are not representable as rationals, and treating a nil
	// result as zero would make an infinite cost look free.
	attempts := new(big.Rat).SetFloat64(estimate.ExpectedAttempts)
	if attempts == nil {
		return nil, false
	}
	probability := new(big.Rat).SetFloat64(estimate.AcceptanceProbability)
	if probability == nil {
		return nil, false
	}
	if probability.Sign() <= 0 {
		return nil, false
	}
	expected := new(big.Rat).SetInt64(estimate.CostPerAttemptMicros)
	expected.Mul(expected, attempts)
	expected.Quo(expected, probability)
	return expected, true
}

// truncateRatToMicros converts an exact expected cost to the reported int64.
//
// THE ROUNDING RULE, RECORDED because the ticket asks for it: truncation
// toward zero, which is what the previous int64() conversion did. It is kept
// deliberately rather than improved to nearest, because this value is REPORTED
// and the comparison that matters already happened on the exact rational. A
// reported figure that rounded up could exceed a budget line a reader then
// checks it against, and every cost in this system is stated as "at least this
// much" rather than "about this much".
//
// Costs here are non-negative -- RouteModel filters negatives -- so truncation
// toward zero and flooring coincide.
func truncateRatToMicros(value *big.Rat) int64 {
	quotient := new(big.Int).Quo(value.Num(), value.Denom())
	if !quotient.IsInt64() {
		// A cost that cannot be represented is reported at the ceiling rather
		// than wrapped. Wrapping would produce a small number for an enormous
		// cost, which is the one answer that would route work TOWARD it.
		if quotient.Sign() < 0 {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return quotient.Int64()
}
