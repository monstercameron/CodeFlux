package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-022/MEM-023 (docs/plan.md "Routing Evidence Keys", docs/memory-subsystem.md
// §4.18). The exact fingerprint (fingerprint.go) binds the base revision and
// therefore identifies one run and recurs for no other -- correct for reuse,
// useless for routing, where the question is what work of THIS SHAPE has
// cost before. This file declares routing evidence's own key: a named,
// versioned projection of the fingerprint over structured fields only.
//
// The projection admits task class, difficulty tier, requested authority
// classes, required assurance, risk, and BANDED counts of affected paths and
// affected symbols. It excludes the base revision and the affected
// identifiers themselves -- RoutingKeyInput has no field capable of carrying
// either, so a caller cannot accidentally widen the key by constructing or
// extending this type, exactly as ExactFingerprint structurally excludes
// descriptive prose (M21-059).

// RoutingKeyProjectionVersion is MEM-022's current declared projection
// version. It must change whenever the field set changes, and also when a
// band edge moves (see BandAffectedCount): a count that fell in one band and
// now falls in another is a different key under a projection that changed
// its bands without changing its version, which would silently merge two
// populations that were never comparable. MEM-023's refusal
// (RequireCurrentRoutingKeyProjectionVersion) compares every stored routing
// record's recorded version against this constant before permitting a read.
const RoutingKeyProjectionVersion = "routing-key-v1"

// ErrInvalidRoutingKeyInput classifies a malformed routing-key projection
// field, mirroring ErrInvalidFingerprint's role for ExactFingerprint.
var ErrInvalidRoutingKeyInput = errors.New("invalid routing key input")

func routingKeyFieldError(field, reason string) error {
	return fmt.Errorf("%w: %s is invalid: %s", ErrInvalidRoutingKeyInput, field, reason)
}

// DifficultyTier mirrors PIPE-086/PIPE-092's closed difficulty-rating
// vocabulary (internal/pipeline's TierDirect/TierConditional/
// TierStructural/TierAlgorithmic) by string value, without importing
// internal/pipeline -- exactly as AuthorityClass above mirrors
// internal/executor's vocabulary without importing that package. A
// near-pure computation package must not depend on a pipeline-stage
// package; the two vocabularies interoperate at the string level, and a
// caller that already has a pipeline tier string can convert with a simple
// cast.
type DifficultyTier string

const (
	DifficultyTierDirect      DifficultyTier = "direct"
	DifficultyTierConditional DifficultyTier = "conditional"
	DifficultyTierStructural  DifficultyTier = "structural"
	DifficultyTierAlgorithmic DifficultyTier = "algorithmic"
)

var allDifficultyTiers = []DifficultyTier{
	DifficultyTierDirect,
	DifficultyTierConditional,
	DifficultyTierStructural,
	DifficultyTierAlgorithmic,
}

// AllDifficultyTiers returns the complete declared difficulty-tier set.
func AllDifficultyTiers() []DifficultyTier {
	return append([]DifficultyTier(nil), allDifficultyTiers...)
}

// IsValid reports whether the difficulty tier is declared.
func (value DifficultyTier) IsValid() bool {
	for _, tier := range allDifficultyTiers {
		if tier == value {
			return true
		}
	}
	return false
}

// AffectedCountBand is one banded population membership for a raw affected
// path or affected symbol count. The band, not the raw count, is what MEM-022
// admits into the routing key: an exact count makes every routing key unique
// (every task touches a slightly different number of files) and a prior over
// unique keys never accumulates evidence. The edges are declared constants
// and are part of the projection's meaning -- moving one requires bumping
// RoutingKeyProjectionVersion, exactly as docs/plan.md states.
type AffectedCountBand string

const (
	// AffectedCountBandNone is exactly zero affected paths or symbols.
	AffectedCountBandNone AffectedCountBand = "0"
	// AffectedCountBandSmall is 1 through 3, inclusive.
	AffectedCountBandSmall AffectedCountBand = "1-3"
	// AffectedCountBandMedium is 4 through 10, inclusive.
	AffectedCountBandMedium AffectedCountBand = "4-10"
	// AffectedCountBandLarge is 11 or more.
	AffectedCountBandLarge AffectedCountBand = "11+"
)

// affectedCountSmallUpperBound, affectedCountMediumUpperBound are the two
// interior band edges BandAffectedCount applies. Named rather than inlined
// so the boundary values driving the table-driven boundary tests and the
// banding logic itself can never silently drift apart.
const (
	affectedCountSmallUpperBound  = 3
	affectedCountMediumUpperBound = 10
)

// BandAffectedCount buckets a raw affected-path or affected-symbol count
// into its declared band. A negative count is refused rather than banded:
// it cannot occur from a real len() of a normalized list and admitting one
// here would hide a caller bug behind a plausible-looking band.
func BandAffectedCount(count int) (AffectedCountBand, error) {
	switch {
	case count < 0:
		return "", routingKeyFieldError("routingkey.affected_count", "must not be negative")
	case count == 0:
		return AffectedCountBandNone, nil
	case count <= affectedCountSmallUpperBound:
		return AffectedCountBandSmall, nil
	case count <= affectedCountMediumUpperBound:
		return AffectedCountBandMedium, nil
	default:
		return AffectedCountBandLarge, nil
	}
}

// RoutingKeyInput is the caller-supplied raw material for BuildRoutingKey:
// every field the projection admits, and nothing else. It deliberately does
// NOT accept a base revision, an affected-path list, or an affected-symbol
// list -- only their already-counted lengths -- and it has no field capable
// of carrying a requirement body or other descriptive prose, so a caller
// cannot widen the key by construction the way ExactFingerprint cannot carry
// descriptive text (M21-059).
type RoutingKeyInput struct {
	TaskClass           TaskClass
	DifficultyTier      DifficultyTier
	RequestedAuthority  []AuthorityClass
	RequiredAssurance   domain.AssuranceLevel
	Risk                domain.RiskLevel
	AffectedPathCount   int
	AffectedSymbolCount int
}

// RoutingKeyValue is the validated, normalized, versioned projection MEM-022
// declares. It is a pure function of RoutingKeyInput's structured fields:
// two inputs that agree on every field here produce byte-identical
// CanonicalJSON and therefore the same Key(), regardless of anything else
// true about the two tasks -- in particular regardless of their requirement
// bodies, which this type has no field to carry.
type RoutingKeyValue struct {
	ProjectionVersion  string                `json:"projection_version"`
	TaskClass          TaskClass             `json:"task_class"`
	DifficultyTier     DifficultyTier        `json:"difficulty_tier"`
	RequestedAuthority []AuthorityClass      `json:"requested_authority"`
	RequiredAssurance  domain.AssuranceLevel `json:"required_assurance"`
	Risk               domain.RiskLevel      `json:"risk"`
	AffectedPathBand   AffectedCountBand     `json:"affected_path_band"`
	AffectedSymbolBand AffectedCountBand     `json:"affected_symbol_band"`
}

// BuildRoutingKey validates input, bands the two counts, normalizes the
// requested-authority list (reusing the same normalizeAuthorityClasses
// ExactFingerprint uses, so the two projections can never disagree about
// what "normalized authority" means), and returns the current-version
// routing key.
func BuildRoutingKey(input RoutingKeyInput) (RoutingKeyValue, error) {
	if !input.TaskClass.IsValid() {
		return RoutingKeyValue{}, routingKeyFieldError("routingkey.task_class", "is not declared")
	}
	if !input.DifficultyTier.IsValid() {
		return RoutingKeyValue{}, routingKeyFieldError("routingkey.difficulty_tier", "is not declared")
	}
	if !input.Risk.IsValid() {
		return RoutingKeyValue{}, routingKeyFieldError("routingkey.risk", "is not declared")
	}
	if !input.RequiredAssurance.IsValid() || input.RequiredAssurance == domain.AssuranceLevelInvalidated {
		return RoutingKeyValue{}, routingKeyFieldError(
			"routingkey.required_assurance", "must be a valid non-invalidated level")
	}

	authority, err := normalizeAuthorityClasses(input.RequestedAuthority)
	if err != nil {
		return RoutingKeyValue{}, err
	}
	pathBand, err := BandAffectedCount(input.AffectedPathCount)
	if err != nil {
		return RoutingKeyValue{}, fmt.Errorf("routingkey.affected_path_count: %w", err)
	}
	symbolBand, err := BandAffectedCount(input.AffectedSymbolCount)
	if err != nil {
		return RoutingKeyValue{}, fmt.Errorf("routingkey.affected_symbol_count: %w", err)
	}

	value := RoutingKeyValue{
		ProjectionVersion:  RoutingKeyProjectionVersion,
		TaskClass:          input.TaskClass,
		DifficultyTier:     input.DifficultyTier,
		RequestedAuthority: authority,
		RequiredAssurance:  input.RequiredAssurance,
		Risk:               input.Risk,
		AffectedPathBand:   pathBand,
		AffectedSymbolBand: symbolBand,
	}
	if err := value.Validate(); err != nil {
		return RoutingKeyValue{}, err
	}
	return value, nil
}

// Validate checks that value is a well-formed, current-projection-version
// routing key: every enum declared, authority already normalized, and both
// bands one of the declared constants. Safe to call on a value read back
// from storage, not only one just built by BuildRoutingKey.
func (value RoutingKeyValue) Validate() error {
	if value.ProjectionVersion != RoutingKeyProjectionVersion {
		return &RoutingKeyProjectionVersionMismatchError{
			RecordVersion:  value.ProjectionVersion,
			CurrentVersion: RoutingKeyProjectionVersion,
		}
	}
	if !value.TaskClass.IsValid() {
		return routingKeyFieldError("routingkey.task_class", "is not declared")
	}
	if !value.DifficultyTier.IsValid() {
		return routingKeyFieldError("routingkey.difficulty_tier", "is not declared")
	}
	if !value.Risk.IsValid() {
		return routingKeyFieldError("routingkey.risk", "is not declared")
	}
	if !value.RequiredAssurance.IsValid() || value.RequiredAssurance == domain.AssuranceLevelInvalidated {
		return routingKeyFieldError("routingkey.required_assurance", "must be a valid non-invalidated level")
	}
	if !normalizedAuthority(value.RequestedAuthority) {
		return routingKeyFieldError("routingkey.requested_authority", "must be declared, deduplicated, sorted, and bounded")
	}
	if !isValidAffectedCountBand(value.AffectedPathBand) {
		return routingKeyFieldError("routingkey.affected_path_band", "is not a declared band")
	}
	if !isValidAffectedCountBand(value.AffectedSymbolBand) {
		return routingKeyFieldError("routingkey.affected_symbol_band", "is not a declared band")
	}
	return nil
}

func isValidAffectedCountBand(band AffectedCountBand) bool {
	switch band {
	case AffectedCountBandNone, AffectedCountBandSmall, AffectedCountBandMedium, AffectedCountBandLarge:
		return true
	default:
		return false
	}
}

// CanonicalJSON returns the deterministic, order-independent serialization
// of value: fixed struct field order, no maps, no floats -- the same
// discipline ExactFingerprint.CanonicalJSON applies, for the same reason.
func (value RoutingKeyValue) CanonicalJSON() ([]byte, error) {
	if err := value.Validate(); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("%w: encode routing key: %v", ErrInvalidRoutingKeyInput, err)
	}
	return encoded, nil
}

// Key returns the lowercase hex SHA-256 of value's CanonicalJSON. This is
// the routing key stored on a routing record: identical structured fields,
// in any input order for the list-valued ones, always produce identical
// output, and any material field change -- including a band the count
// crossed -- always changes it.
func (value RoutingKeyValue) Key() (string, error) {
	encoded, err := value.CanonicalJSON()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// RoutingKeyProjectionVersionMismatchError is MEM-023's typed refusal: a
// routing record was written under RecordVersion and cannot be read as
// CurrentVersion, because a key whose meaning changed is a different key
// wearing the same value. errors.As recovers both versions for a caller
// that wants to report or quarantine the row; errors.Is against
// ErrRoutingKeyProjectionVersionMismatch also matches.
type RoutingKeyProjectionVersionMismatchError struct {
	// RecordVersion is what was actually recorded on the row, verbatim --
	// including the empty string for a legacy row that predates projection
	// versioning entirely.
	RecordVersion string
	// CurrentVersion is the version the reader required, normally
	// RoutingKeyProjectionVersion.
	CurrentVersion string
}

func (err *RoutingKeyProjectionVersionMismatchError) Error() string {
	recorded := err.RecordVersion
	if strings.TrimSpace(recorded) == "" {
		recorded = "(unversioned)"
	}
	return fmt.Sprintf(
		"routing record projection version %s cannot be read as version %s: "+
			"a key whose meaning changed is a different key wearing the same value",
		recorded, err.CurrentVersion)
}

// Unwrap allows errors.Is(err, ErrRoutingKeyProjectionVersionMismatch).
func (err *RoutingKeyProjectionVersionMismatchError) Unwrap() error {
	return ErrRoutingKeyProjectionVersionMismatch
}

// ErrRoutingKeyProjectionVersionMismatch classifies
// RoutingKeyProjectionVersionMismatchError for errors.Is callers that do not
// need either version's value.
var ErrRoutingKeyProjectionVersionMismatch = errors.New("routing key projection version mismatch")

// RequireCurrentRoutingKeyProjectionVersion is MEM-023: refuse to read a
// routing record written under one projection version through another. A
// hard refusal, never a best-effort migration or reinterpretation.
//
// recordVersion == "" -- an unversioned legacy row, from before projection
// versioning existed -- takes exactly the same refusal path as an explicit
// mismatch. There is no branch here that reads an absent or zero version as
// "assume current": the comparison is a single equality check against
// RoutingKeyProjectionVersion with no default fallback, so the refusal
// cannot be bypassed by a caller omitting the field.
func RequireCurrentRoutingKeyProjectionVersion(recordVersion string) error {
	if recordVersion != RoutingKeyProjectionVersion {
		return &RoutingKeyProjectionVersionMismatchError{
			RecordVersion:  recordVersion,
			CurrentVersion: RoutingKeyProjectionVersion,
		}
	}
	return nil
}
