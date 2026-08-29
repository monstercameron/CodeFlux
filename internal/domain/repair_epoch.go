package domain

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidRepairRecord classifies a repair-kernel value that cannot carry authority.
var ErrInvalidRepairRecord = errors.New("invalid repair record")

// ContentHash is a canonical lowercase SHA-256 digest.
type ContentHash string

// ParseContentHash rejects absent, non-canonical, and malformed digests.
func ParseContentHash(raw string) (ContentHash, error) {
	if len(raw) != 64 {
		return "", fmt.Errorf("%w: content hash must contain 64 hexadecimal characters", ErrInvalidRepairRecord)
	}
	for _, character := range raw {
		if !isLowerHex(character) {
			return "", fmt.Errorf("%w: content hash must use lowercase hexadecimal", ErrInvalidRepairRecord)
		}
	}
	return ContentHash(raw), nil
}

func (hash ContentHash) String() string { return string(hash) }
func (hash ContentHash) IsZero() bool   { return hash == "" }
func (hash ContentHash) Value() (driver.Value, error) {
	parsed, err := ParseContentHash(string(hash))
	if err != nil {
		return nil, err
	}
	return string(parsed), nil
}
func (hash *ContentHash) Scan(source any) error {
	var raw string
	switch value := source.(type) {
	case string:
		raw = value
	case []byte:
		raw = string(value)
	default:
		return fmt.Errorf("%w: content hash SQL value must be text", ErrInvalidRepairRecord)
	}
	parsed, err := ParseContentHash(raw)
	if err != nil {
		*hash = ""
		return err
	}
	*hash = parsed
	return nil
}

type repairEpochIDKind struct{}

func (repairEpochIDKind) prefix() string { return "rep" }
func (repairEpochIDKind) label() string  { return "repair epoch" }

type RepairEpochID struct{ typedID[repairEpochIDKind] }

func ParseRepairEpochID(raw string) (RepairEpochID, error) {
	value, err := parseTypedID[repairEpochIDKind](raw)
	return RepairEpochID{value}, err
}
func NewRepairEpochID() (RepairEpochID, error) {
	value, err := newTypedID[repairEpochIDKind]()
	return RepairEpochID{value}, err
}

type invariantIDKind struct{}

func (invariantIDKind) prefix() string { return "inv" }
func (invariantIDKind) label() string  { return "invariant" }

type InvariantID struct{ typedID[invariantIDKind] }

func ParseInvariantID(raw string) (InvariantID, error) {
	value, err := parseTypedID[invariantIDKind](raw)
	return InvariantID{value}, err
}
func NewInvariantID() (InvariantID, error) {
	value, err := newTypedID[invariantIDKind]()
	return InvariantID{value}, err
}

type authorityItemIDKind struct{}

func (authorityItemIDKind) prefix() string { return "aut" }
func (authorityItemIDKind) label() string  { return "authority item" }

type AuthorityItemID struct{ typedID[authorityItemIDKind] }

func ParseAuthorityItemID(raw string) (AuthorityItemID, error) {
	value, err := parseTypedID[authorityItemIDKind](raw)
	return AuthorityItemID{value}, err
}
func NewAuthorityItemID() (AuthorityItemID, error) {
	value, err := newTypedID[authorityItemIDKind]()
	return AuthorityItemID{value}, err
}

type findingIDKind struct{}

func (findingIDKind) prefix() string { return "fnd" }
func (findingIDKind) label() string  { return "repair finding" }

type FindingID struct{ typedID[findingIDKind] }

func ParseFindingID(raw string) (FindingID, error) {
	value, err := parseTypedID[findingIDKind](raw)
	return FindingID{value}, err
}
func NewFindingID() (FindingID, error) {
	value, err := newTypedID[findingIDKind]()
	return FindingID{value}, err
}

type patchProposalIDKind struct{}

func (patchProposalIDKind) prefix() string { return "pat" }
func (patchProposalIDKind) label() string  { return "patch proposal" }

type PatchProposalID struct{ typedID[patchProposalIDKind] }

func ParsePatchProposalID(raw string) (PatchProposalID, error) {
	value, err := parseTypedID[patchProposalIDKind](raw)
	return PatchProposalID{value}, err
}
func NewPatchProposalID() (PatchProposalID, error) {
	value, err := newTypedID[patchProposalIDKind]()
	return PatchProposalID{value}, err
}

type stagedRevisionIDKind struct{}

func (stagedRevisionIDKind) prefix() string { return "stg" }
func (stagedRevisionIDKind) label() string  { return "staged revision" }

type StagedRevisionID struct{ typedID[stagedRevisionIDKind] }

func ParseStagedRevisionID(raw string) (StagedRevisionID, error) {
	value, err := parseTypedID[stagedRevisionIDKind](raw)
	return StagedRevisionID{value}, err
}
func NewStagedRevisionID() (StagedRevisionID, error) {
	value, err := newTypedID[stagedRevisionIDKind]()
	return StagedRevisionID{value}, err
}

type promotionIDKind struct{}

func (promotionIDKind) prefix() string { return "pro" }
func (promotionIDKind) label() string  { return "repair promotion" }

type PromotionID struct{ typedID[promotionIDKind] }

func ParsePromotionID(raw string) (PromotionID, error) {
	value, err := parseTypedID[promotionIDKind](raw)
	return PromotionID{value}, err
}
func NewPromotionID() (PromotionID, error) {
	value, err := newTypedID[promotionIDKind]()
	return PromotionID{value}, err
}

type RepairEpochState string

const (
	RepairEpochStateOpen          RepairEpochState = "epoch-open"
	RepairEpochStatePatching      RepairEpochState = "patching"
	RepairEpochStateIntegrating   RepairEpochState = "integrating"
	RepairEpochStateReviewing     RepairEpochState = "reviewing"
	RepairEpochStatePromotable    RepairEpochState = "promotable"
	RepairEpochStateNeedsReplan   RepairEpochState = "needs-replan"
	RepairEpochStatePromoted      RepairEpochState = "promoted"
	RepairEpochStateStaleFrontier RepairEpochState = "stale-frontier"
)

func (state RepairEpochState) IsValid() bool {
	switch state {
	case RepairEpochStateOpen, RepairEpochStatePatching, RepairEpochStateIntegrating, RepairEpochStateReviewing, RepairEpochStatePromotable, RepairEpochStateNeedsReplan, RepairEpochStatePromoted, RepairEpochStateStaleFrontier:
		return true
	}
	return false
}
func ParseRepairEpochState(raw string) (RepairEpochState, error) {
	value := RepairEpochState(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown repair epoch state %q", ErrUnknownState, raw)
	}
	return value, nil
}

var repairEpochTransitions = transitions(
	[2]RepairEpochState{RepairEpochStateOpen, RepairEpochStatePatching},
	[2]RepairEpochState{RepairEpochStatePatching, RepairEpochStateIntegrating},
	[2]RepairEpochState{RepairEpochStateIntegrating, RepairEpochStateReviewing},
	[2]RepairEpochState{RepairEpochStateReviewing, RepairEpochStatePatching},
	[2]RepairEpochState{RepairEpochStateReviewing, RepairEpochStatePromotable},
	// A promotable epoch whose sealed candidate is superseded before promotion
	// — rung 100 r18: the fold re-integrated under a corrected host rule and
	// produced a fresh candidate hash — returns to reviewing so the fresh
	// candidate can earn its own clearance. Promotion itself never demotes.
	[2]RepairEpochState{RepairEpochStatePromotable, RepairEpochStateReviewing},
)

func ValidateRepairEpochTransition(from, to RepairEpochState) error {
	return validateTransition("repair epoch", from, to, RepairEpochState.IsValid, repairEpochTransitions)
}

type AuthorityKind string

const (
	AuthorityKindMust       AuthorityKind = "must"
	AuthorityKindGood       AuthorityKind = "good"
	AuthorityKindBad        AuthorityKind = "bad"
	AuthorityKindPreference AuthorityKind = "pref"
)

func (kind AuthorityKind) IsValid() bool {
	switch kind {
	case AuthorityKindMust, AuthorityKindGood, AuthorityKindBad, AuthorityKindPreference:
		return true
	}
	return false
}
func ParseAuthorityKind(raw string) (AuthorityKind, error) {
	value := AuthorityKind(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown authority kind %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type AuthorityStatus string

const (
	AuthorityStatusProvisional AuthorityStatus = "provisional"
	AuthorityStatusCommitted   AuthorityStatus = "committed"
	AuthorityStatusSuperseded  AuthorityStatus = "superseded"
	AuthorityStatusInvalid     AuthorityStatus = "invalid"
)

func (status AuthorityStatus) IsValid() bool {
	switch status {
	case AuthorityStatusProvisional, AuthorityStatusCommitted, AuthorityStatusSuperseded, AuthorityStatusInvalid:
		return true
	}
	return false
}
func ParseAuthorityStatus(raw string) (AuthorityStatus, error) {
	value := AuthorityStatus(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown authority status %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type AuthoritySource string

const (
	AuthoritySourceUser        AuthoritySource = "user"
	AuthoritySourceCoordinator AuthoritySource = "coordinator"
	AuthoritySourceRepository  AuthoritySource = "repository"
	AuthoritySourceValidation  AuthoritySource = "validation"
	AuthoritySourceReviewer    AuthoritySource = "reviewer"
	AuthoritySourceModel       AuthoritySource = "model"
)

func (source AuthoritySource) IsValid() bool {
	switch source {
	case AuthoritySourceUser, AuthoritySourceCoordinator, AuthoritySourceRepository, AuthoritySourceValidation, AuthoritySourceReviewer, AuthoritySourceModel:
		return true
	}
	return false
}
func ParseAuthoritySource(raw string) (AuthoritySource, error) {
	value := AuthoritySource(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown authority source %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type FindingDisposition string

const (
	FindingDispositionOpen               FindingDisposition = "open"
	FindingDispositionResolved           FindingDisposition = "resolved"
	FindingDispositionStagedClosed       FindingDisposition = "staged-closed"
	FindingDispositionCommittedClosed    FindingDisposition = "committed-closed"
	FindingDispositionSuperseded         FindingDisposition = "superseded"
	FindingDispositionInvalid            FindingDisposition = "invalid"
	FindingDispositionDuplicate          FindingDisposition = "duplicate"
	FindingDispositionUnsupported        FindingDisposition = "unsupported"
	FindingDispositionAcceptedLimitation FindingDisposition = "accepted-limitation"
)

func (value FindingDisposition) IsValid() bool {
	switch value {
	case FindingDispositionOpen, FindingDispositionResolved, FindingDispositionStagedClosed, FindingDispositionCommittedClosed, FindingDispositionSuperseded, FindingDispositionInvalid, FindingDispositionDuplicate, FindingDispositionUnsupported, FindingDispositionAcceptedLimitation:
		return true
	}
	return false
}
func ParseFindingDisposition(raw string) (FindingDisposition, error) {
	value := FindingDisposition(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown finding disposition %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type DependencyStrength string

const (
	DependencyStrengthHard DependencyStrength = "hard"
	DependencyStrengthSoft DependencyStrength = "soft"
)

func (value DependencyStrength) IsValid() bool {
	return value == DependencyStrengthHard || value == DependencyStrengthSoft
}
func ParseDependencyStrength(raw string) (DependencyStrength, error) {
	value := DependencyStrength(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown dependency strength %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type PatchOutcome string

const (
	PatchOutcomeProposed       PatchOutcome = "proposed"
	PatchOutcomeApplied        PatchOutcome = "applied"
	PatchOutcomeInvalid        PatchOutcome = "invalid"
	PatchOutcomeScopeViolation PatchOutcome = "scope-violation"
	PatchOutcomeStale          PatchOutcome = "stale"
	PatchOutcomeIncomplete     PatchOutcome = "incomplete"
	PatchOutcomeRegression     PatchOutcome = "regression"
	PatchOutcomeConflict       PatchOutcome = "conflict"
)

func (value PatchOutcome) IsValid() bool {
	switch value {
	case PatchOutcomeProposed, PatchOutcomeApplied, PatchOutcomeInvalid, PatchOutcomeScopeViolation, PatchOutcomeStale, PatchOutcomeIncomplete, PatchOutcomeRegression, PatchOutcomeConflict:
		return true
	}
	return false
}
func ParsePatchOutcome(raw string) (PatchOutcome, error) {
	value := PatchOutcome(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown patch outcome %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type StagedRevisionStatus string

const (
	StagedRevisionStatusCandidate  StagedRevisionStatus = "candidate"
	StagedRevisionStatusIntegrated StagedRevisionStatus = "integrated"
	StagedRevisionStatusCleared    StagedRevisionStatus = "cleared"
	StagedRevisionStatusRejected   StagedRevisionStatus = "rejected"
	StagedRevisionStatusPromoted   StagedRevisionStatus = "promoted"
)

func (value StagedRevisionStatus) IsValid() bool {
	switch value {
	case StagedRevisionStatusCandidate, StagedRevisionStatusIntegrated, StagedRevisionStatusCleared, StagedRevisionStatusRejected, StagedRevisionStatusPromoted:
		return true
	}
	return false
}
func ParseStagedRevisionStatus(raw string) (StagedRevisionStatus, error) {
	value := StagedRevisionStatus(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown staged revision status %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type PromotionStatus string

const (
	PromotionStatusPending  PromotionStatus = "pending"
	PromotionStatusPromoted PromotionStatus = "promoted"
	PromotionStatusConflict PromotionStatus = "conflict"
)

func (value PromotionStatus) IsValid() bool {
	return value == PromotionStatusPending || value == PromotionStatusPromoted || value == PromotionStatusConflict
}
func ParsePromotionStatus(raw string) (PromotionStatus, error) {
	value := PromotionStatus(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown promotion status %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type Invariant struct {
	ID                                                InvariantID
	ProjectID                                         ProjectID
	StatementHash, SourceRevisionHash, ProvenanceHash ContentHash
}

func NewInvariant(value Invariant) (Invariant, error) {
	if value.ID.IsZero() || value.ProjectID.IsZero() || invalidHashes(value.StatementHash, value.SourceRevisionHash, value.ProvenanceHash) {
		return Invariant{}, fmt.Errorf("%w: invariant identity, hashes, and provenance are required", ErrInvalidRepairRecord)
	}
	return value, nil
}

type AuthorityItem struct {
	ID                            AuthorityItemID
	ProjectID                     ProjectID
	InvariantID                   InvariantID
	Kind                          AuthorityKind
	Source, RecordedBy            AuthoritySource
	SourceRevisionHash            ContentHash
	AffectedSurfaces              []string
	OracleHash                    *ContentHash
	AuthorityHash, ProvenanceHash ContentHash
	Status                        AuthorityStatus
}

func NewAuthorityItem(value AuthorityItem) (AuthorityItem, error) {
	if value.ID.IsZero() || value.ProjectID.IsZero() || !value.Kind.IsValid() || !value.Source.IsValid() || !value.RecordedBy.IsValid() || !value.Status.IsValid() || invalidHashes(value.SourceRevisionHash, value.AuthorityHash, value.ProvenanceHash) || len(value.AffectedSurfaces) == 0 {
		return AuthorityItem{}, fmt.Errorf("%w: authority identity, source, surfaces, hashes, and status are required", ErrInvalidRepairRecord)
	}
	if value.Kind == AuthorityKindGood && value.InvariantID.IsZero() {
		return AuthorityItem{}, fmt.Errorf("%w: GOOD authority requires an invariant", ErrInvalidRepairRecord)
	}
	if value.Kind != AuthorityKindGood && value.Status != AuthorityStatusCommitted {
		return AuthorityItem{}, fmt.Errorf("%w: only GOOD authority has a lifecycle", ErrInvalidRepairRecord)
	}
	if value.RecordedBy == AuthoritySourceModel && (value.Source == AuthoritySourceUser || value.Source == AuthoritySourceCoordinator || value.Kind == AuthorityKindMust || value.Kind == AuthorityKindGood) {
		return AuthorityItem{}, fmt.Errorf("%w: model-authored authority cannot claim host authority", ErrInvalidRepairRecord)
	}
	if value.OracleHash != nil {
		if _, err := ParseContentHash(value.OracleHash.String()); err != nil {
			return AuthorityItem{}, err
		}
	}
	surfaces, err := canonicalSurfaces(value.AffectedSurfaces)
	if err != nil {
		return AuthorityItem{}, err
	}
	value.AffectedSurfaces = surfaces
	return value, nil
}

type Finding struct {
	ID                                                                                   FindingID
	EpochID                                                                              RepairEpochID
	InvariantID                                                                          InvariantID
	AuthorityIDs                                                                         []AuthorityItemID
	AffectedSurfaces                                                                     []string
	ObservedHash, ExpectedHash, CounterexampleHash, RegressionOracleHash, ProvenanceHash ContentHash
	ReproducerHash                                                                       *ContentHash
	RecurrenceOf                                                                         *FindingID
	DuplicateOf                                                                          *FindingID
	ConfidenceMillionths                                                                 uint32
	Disposition                                                                          FindingDisposition
}

func NewFinding(value Finding) (Finding, error) {
	if value.ID.IsZero() || value.EpochID.IsZero() || value.InvariantID.IsZero() || len(value.AuthorityIDs) == 0 || !value.Disposition.IsValid() || value.ConfidenceMillionths == 0 || value.ConfidenceMillionths > 1_000_000 || invalidHashes(value.ObservedHash, value.ExpectedHash, value.CounterexampleHash, value.RegressionOracleHash, value.ProvenanceHash) {
		return Finding{}, fmt.Errorf("%w: finding references, evidence hashes, and disposition are required", ErrInvalidRepairRecord)
	}
	if (value.Disposition == FindingDispositionDuplicate) != (value.DuplicateOf != nil && !value.DuplicateOf.IsZero()) {
		return Finding{}, fmt.Errorf("%w: duplicate disposition requires exactly one duplicate identity", ErrInvalidRepairRecord)
	}
	for _, id := range value.AuthorityIDs {
		if id.IsZero() {
			return Finding{}, fmt.Errorf("%w: finding contains zero authority ID", ErrInvalidRepairRecord)
		}
	}
	surfaces, err := canonicalSurfaces(value.AffectedSurfaces)
	if err != nil {
		return Finding{}, err
	}
	value.AffectedSurfaces = surfaces
	return value, nil
}

type PatchProposal struct {
	ID                                                                                           PatchProposalID
	EpochID                                                                                      RepairEpochID
	BaseHash                                                                                     ContentHash
	FindingIDs                                                                                   []FindingID
	PredictedReadHash, PredictedWriteHash, PatchHash, TestsHash, AssumptionsHash, ProvenanceHash ContentHash
	Outcome                                                                                      PatchOutcome
}

func NewPatchProposal(value PatchProposal) (PatchProposal, error) {
	if value.ID.IsZero() || value.EpochID.IsZero() || len(value.FindingIDs) == 0 || !value.Outcome.IsValid() || invalidHashes(value.BaseHash, value.PredictedReadHash, value.PredictedWriteHash, value.PatchHash, value.TestsHash, value.AssumptionsHash, value.ProvenanceHash) {
		return PatchProposal{}, fmt.Errorf("%w: patch identity, findings, content hashes, provenance, and outcome are required", ErrInvalidRepairRecord)
	}
	for _, id := range value.FindingIDs {
		if id.IsZero() {
			return PatchProposal{}, fmt.Errorf("%w: patch contains zero finding ID", ErrInvalidRepairRecord)
		}
	}
	return value, nil
}

type RepairEpoch struct {
	ID                                         RepairEpochID
	ProjectID                                  ProjectID
	TaskID                                     TaskID
	RunID                                      RunID
	GraphID                                    string
	FrontierRevision                           uint64
	ExpectedFrontierHash, InitialCandidateHash ContentHash
	State                                      RepairEpochState
}

func NewRepairEpoch(value RepairEpoch) (RepairEpoch, error) {
	if value.ID.IsZero() || value.ProjectID.IsZero() || value.TaskID.IsZero() || value.RunID.IsZero() || strings.TrimSpace(value.GraphID) == "" || value.FrontierRevision == 0 || !value.State.IsValid() || invalidHashes(value.ExpectedFrontierHash, value.InitialCandidateHash) {
		return RepairEpoch{}, fmt.Errorf("%w: epoch boundary, identities, hashes, and state are required", ErrInvalidRepairRecord)
	}
	return value, nil
}

type StagedRevision struct {
	ID                                      StagedRevisionID
	EpochID                                 RepairEpochID
	Sequence                                uint64
	ParentHash, ContentHash, ProvenanceHash ContentHash
	PatchProposalID                         *PatchProposalID
	Status                                  StagedRevisionStatus
}

func NewStagedRevision(value StagedRevision) (StagedRevision, error) {
	if value.ID.IsZero() || value.EpochID.IsZero() || value.Sequence == 0 || !value.Status.IsValid() || invalidHashes(value.ParentHash, value.ContentHash, value.ProvenanceHash) {
		return StagedRevision{}, fmt.Errorf("%w: staged revision identity, sequence, hashes, provenance, and status are required", ErrInvalidRepairRecord)
	}
	if value.PatchProposalID != nil && value.PatchProposalID.IsZero() {
		return StagedRevision{}, fmt.Errorf("%w: staged revision patch reference is zero", ErrInvalidRepairRecord)
	}
	return value, nil
}

type Promotion struct {
	ID                                                                     PromotionID
	EpochID                                                                RepairEpochID
	ExpectedFrontierHash, CandidateHash, ClearedReviewHash, ProvenanceHash ContentHash
	Status                                                                 PromotionStatus
}

func NewPromotion(value Promotion) (Promotion, error) {
	if value.ID.IsZero() || value.EpochID.IsZero() || !value.Status.IsValid() || invalidHashes(value.ExpectedFrontierHash, value.CandidateHash, value.ClearedReviewHash, value.ProvenanceHash) {
		return Promotion{}, fmt.Errorf("%w: promotion identity, hashes, provenance, and status are required", ErrInvalidRepairRecord)
	}
	return value, nil
}

func invalidHashes(values ...ContentHash) bool {
	for _, value := range values {
		if _, err := ParseContentHash(value.String()); err != nil {
			return true
		}
	}
	return false
}
func canonicalSurfaces(values []string) ([]string, error) {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || len(value) > 4096 {
			return nil, fmt.Errorf("%w: affected surface must contain 1 to 4096 characters", ErrInvalidRepairRecord)
		}
		if seen[value] {
			return nil, fmt.Errorf("%w: affected surfaces must be unique", ErrInvalidRepairRecord)
		}
		seen[value] = true
		result = append(result, value)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("%w: at least one affected surface is required", ErrInvalidRepairRecord)
	}
	return result, nil
}
