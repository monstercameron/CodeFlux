package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// R38-PROV-002. A deterministic planning/compiler rule is only as trustworthy
// as the claim that the same input always yields the same output. That claim
// is unenforced today: nothing stops a rule from reading a package-level
// variable, the wall clock, or map iteration order, and nothing records what
// a given rule execution actually consumed or produced so a later dispute
// could be re-derived. This file gives every rule three things at once: an
// enumerable registered identity, an immutable explicit frontier as its only
// input, and reproducible input/output/rule hashes for every execution.

// RegisteredRuleID names one deterministic planning/compiler rule by
// identity rather than by Go symbol, so the registry can enumerate and
// address rules independent of how they happen to be implemented.
type RegisteredRuleID struct {
	ID      string
	Version string
}

// String renders the rule identity as the single string used for registry
// lookups and hash derivation.
func (id RegisteredRuleID) String() string {
	return id.ID + "/" + id.Version
}

func (id RegisteredRuleID) hash() string {
	sum := sha256.Sum256([]byte("rule\x00" + id.ID + "\x00" + id.Version))
	return hex.EncodeToString(sum[:])
}

// RuleHashes is the reproducible identity of one rule execution. Two
// executions of the same rule over byte-identical input frontiers must
// produce byte-identical hashes in all three fields; a rule that reads
// anything besides its frontier is the thing most likely to break that.
type RuleHashes struct {
	RuleHash   string
	InputHash  string
	OutputHash string
}

// ErrRuleNotRegistered is returned when a caller names a rule identity that
// was never registered. An unregistered rule cannot execute -- there is no
// fallback, implicit, or best-effort path.
var ErrRuleNotRegistered = errors.New("planning: rule is not registered")

// ErrRuleAlreadyRegistered is returned by RegisterRuleSafe -- and is what
// RegisterRule panics with -- when an identity is registered twice. A
// silently shadowed rule identity is a worse failure than a loud one at
// package init, because it would let two different rule bodies answer to the
// same addressable name depending on registration order.
var ErrRuleAlreadyRegistered = errors.New("planning: rule identity is already registered")

type registeredRule struct {
	id   RegisteredRuleID
	call func(frontierJSON []byte) ([]byte, error)
}

var (
	ruleRegistryMu sync.RWMutex
	ruleRegistry   = map[string]registeredRule{}
)

// RegisterRuleSafe adds fn to the enumerable rule registry under id and
// returns an error, rather than panicking, when id collides with an
// existing registration. fn must be pure: it may read only the frontier
// argument it is given, and it must return the same output for the same
// frontier on every call. Frontier and output are round-tripped through
// canonical JSON, so both must be JSON-marshalable value types -- this is
// also what makes the frontier "immutable and explicit": nothing enters the
// rule that is not a plain value passed in this call.
func RegisterRuleSafe[F any, O any](id RegisteredRuleID, fn func(F) (O, error)) (RegisteredRuleID, error) {
	if strings.TrimSpace(id.ID) == "" || strings.TrimSpace(id.Version) == "" {
		return RegisteredRuleID{}, errors.New("planning: rule identity requires a non-empty id and version")
	}
	ruleRegistryMu.Lock()
	defer ruleRegistryMu.Unlock()
	key := id.String()
	if _, exists := ruleRegistry[key]; exists {
		return RegisteredRuleID{}, fmt.Errorf("%w: %q", ErrRuleAlreadyRegistered, key)
	}
	ruleRegistry[key] = registeredRule{id: id, call: func(frontierJSON []byte) ([]byte, error) {
		var frontier F
		if err := json.Unmarshal(frontierJSON, &frontier); err != nil {
			return nil, fmt.Errorf("planning: rule %q: decode frontier: %w", key, err)
		}
		output, err := fn(frontier)
		if err != nil {
			return nil, err
		}
		return canonicalRuleJSON(output)
	}}
	return id, nil
}

// RegisterRule is RegisterRuleSafe for package-level `var` registration at
// init time, where a collision is a programming error that should fail
// loudly and immediately rather than propagate as a runtime error a caller
// might not check.
func RegisterRule[F any, O any](id RegisteredRuleID, fn func(F) (O, error)) RegisteredRuleID {
	registered, err := RegisterRuleSafe(id, fn)
	if err != nil {
		panic(err)
	}
	return registered
}

// RegisteredRuleIDs enumerates every rule currently registered, sorted by
// identity string for deterministic reporting.
func RegisteredRuleIDs() []RegisteredRuleID {
	ruleRegistryMu.RLock()
	defer ruleRegistryMu.RUnlock()
	ids := make([]RegisteredRuleID, 0, len(ruleRegistry))
	for _, entry := range ruleRegistry {
		ids = append(ids, entry.id)
	}
	slices.SortFunc(ids, func(a, b RegisteredRuleID) int { return strings.Compare(a.String(), b.String()) })
	return ids
}

// ExecuteRegisteredRule runs the named rule over frontier and returns its
// typed output alongside reproducible input/output/rule hashes. Executing an
// unregistered id returns ErrRuleNotRegistered rather than a zero-value
// output that a caller could mistake for a real answer. The returned output
// is round-tripped through JSON, so a field tagged `json:"-"` on O (such as
// CompiledPlan.CanonicalJSON) comes back zero-valued even though the
// identity-bearing fields the hash is computed from -- PlanSHA256 included --
// are exact; a caller that needs the untagged field should call the
// underlying function directly instead of the registry.
func ExecuteRegisteredRule[F any, O any](id RegisteredRuleID, frontier F) (O, RuleHashes, error) {
	var zero O
	ruleRegistryMu.RLock()
	entry, ok := ruleRegistry[id.String()]
	ruleRegistryMu.RUnlock()
	if !ok {
		return zero, RuleHashes{}, fmt.Errorf("%w: %q", ErrRuleNotRegistered, id.String())
	}
	frontierJSON, err := canonicalRuleJSON(frontier)
	if err != nil {
		return zero, RuleHashes{}, fmt.Errorf("planning: rule %q: encode frontier: %w", id.String(), err)
	}
	outputJSON, err := entry.call(frontierJSON)
	if err != nil {
		return zero, RuleHashes{}, err
	}
	var output O
	if err := json.Unmarshal(outputJSON, &output); err != nil {
		return zero, RuleHashes{}, fmt.Errorf("planning: rule %q: decode output: %w", id.String(), err)
	}
	inputSum := sha256.Sum256(frontierJSON)
	outputSum := sha256.Sum256(outputJSON)
	return output, RuleHashes{
		RuleHash:   id.hash(),
		InputHash:  hex.EncodeToString(inputSum[:]),
		OutputHash: hex.EncodeToString(outputSum[:]),
	}, nil
}

// AssertRulePurity invokes the named rule twice over the identical frontier,
// running disturb (when non-nil) between the two calls to mutate ambient
// state the frontier does not carry. It reports whether the rule's hashes
// stayed identical across the two calls. A rule that reads package-level
// mutable state, the clock, or randomness will disagree with itself here
// even though its frontier never changed; disturb exists precisely to give
// that ambient state something to disagree about.
func AssertRulePurity[F any, O any](id RegisteredRuleID, frontier F, disturb func()) (bool, error) {
	_, first, err := ExecuteRegisteredRule[F, O](id, frontier)
	if err != nil {
		return false, err
	}
	if disturb != nil {
		disturb()
	}
	_, second, err := ExecuteRegisteredRule[F, O](id, frontier)
	if err != nil {
		return false, err
	}
	return first == second, nil
}

func canonicalRuleJSON(value any) ([]byte, error) {
	// encoding/json sorts map[string]T keys and preserves struct field
	// declaration order, so a plain Marshal is already a canonical encoding
	// for the value types this registry accepts.
	return json.Marshal(value)
}

// CompileFrontier is the immutable explicit frontier the registered
// "compile-plan" rule reads: exactly Compile's two parameters, aggregated
// into one addressable value so the whole input has one hash.
type CompileFrontier struct {
	Graph   Graph
	Options CompileOptions
}

// CompilePlanRuleID is the registered identity of Compile, exposed so
// callers that want a hashed, purity-checkable compile can address it by
// identity instead of calling Compile directly.
var CompilePlanRuleID = RegisterRule(
	RegisteredRuleID{ID: "compile-plan", Version: "v1"},
	func(frontier CompileFrontier) (CompiledPlan, error) {
		return Compile(frontier.Graph, frontier.Options)
	},
)

// PromoteVerificationFrontier is the immutable explicit frontier the
// registered "promote-verification" rule reads: exactly
// PromoteVerification's two parameters.
type PromoteVerificationFrontier struct {
	Graph    Graph
	Evidence TrustedEvidence
}

// PromoteVerificationRuleID is the registered identity of PromoteVerification.
var PromoteVerificationRuleID = RegisterRule(
	RegisteredRuleID{ID: "promote-verification", Version: "v1"},
	func(frontier PromoteVerificationFrontier) (Graph, error) {
		return PromoteVerification(frontier.Graph, frontier.Evidence)
	},
)

// ResolveInterfaceChoicesFrontier is the immutable explicit frontier the
// registered "resolve-interface-choices" rule reads.
type ResolveInterfaceChoicesFrontier struct {
	Graph       Graph
	Resolutions []InterfaceChoiceResolution
}

// ResolveInterfaceChoicesRuleID is the registered identity of
// ResolveInterfaceChoices.
var ResolveInterfaceChoicesRuleID = RegisterRule(
	RegisteredRuleID{ID: "resolve-interface-choices", Version: "v1"},
	func(frontier ResolveInterfaceChoicesFrontier) (Graph, error) {
		return ResolveInterfaceChoices(frontier.Graph, frontier.Resolutions)
	},
)

// ApplyTrustedScreeningsFrontier is the immutable explicit frontier the
// registered "apply-trusted-screenings" rule reads.
type ApplyTrustedScreeningsFrontier struct {
	Graph    Graph
	Screened []FeatureEvidence
}

// ApplyTrustedScreeningsRuleID is the registered identity of
// ApplyTrustedScreenings.
var ApplyTrustedScreeningsRuleID = RegisterRule(
	RegisteredRuleID{ID: "apply-trusted-screenings", Version: "v1"},
	func(frontier ApplyTrustedScreeningsFrontier) (Graph, error) {
		return ApplyTrustedScreenings(frontier.Graph, frontier.Screened)
	},
)

// SelectPlanningPhasesFrontier is the immutable explicit frontier the
// registered "select-planning-phases" rule reads: the canonical risk feature
// vector, exactly BuildPlanningProfile's one parameter, aggregated into one
// addressable value.
type SelectPlanningPhasesFrontier struct {
	Features []FeatureEvidence
}

// SelectPlanningPhasesRuleID is the registered identity of the PIPE-139co
// Plan Depth Controller (BuildPlanningProfile): the deterministic classifier
// that turns a risk feature vector into a task's complexity, uncertainty,
// minimum required phase set, and pending screenings. Addressing it through
// the registry -- rather than only calling BuildPlanningProfile directly --
// is what gives phase selection the same reproducible rule/input/output hash
// triple every other deterministic planning/compiler rule carries.
var SelectPlanningPhasesRuleID = RegisterRule(
	RegisteredRuleID{ID: "select-planning-phases", Version: "v1"},
	func(frontier SelectPlanningPhasesFrontier) (PlanningProfile, error) {
		return BuildPlanningProfile(frontier.Features)
	},
)
