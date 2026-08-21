package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

type repairGroupIDKind struct{}

func (repairGroupIDKind) prefix() string { return "rpg" }
func (repairGroupIDKind) label() string  { return "repair group" }

type RepairGroupID struct{ typedID[repairGroupIDKind] }

func ParseRepairGroupID(raw string) (RepairGroupID, error) {
	v, e := parseTypedID[repairGroupIDKind](raw)
	return RepairGroupID{v}, e
}
func NewRepairGroupID() (RepairGroupID, error) {
	v, e := newTypedID[repairGroupIDKind]()
	return RepairGroupID{v}, e
}

type repairAttemptIDKind struct{}

func (repairAttemptIDKind) prefix() string { return "rpa" }
func (repairAttemptIDKind) label() string  { return "repair group attempt" }

type RepairAttemptID struct{ typedID[repairAttemptIDKind] }

func ParseRepairAttemptID(raw string) (RepairAttemptID, error) {
	v, e := parseTypedID[repairAttemptIDKind](raw)
	return RepairAttemptID{v}, e
}
func NewRepairAttemptID() (RepairAttemptID, error) {
	v, e := newTypedID[repairAttemptIDKind]()
	return RepairAttemptID{v}, e
}

type repairLeaseIDKind struct{}

func (repairLeaseIDKind) prefix() string { return "rpl" }
func (repairLeaseIDKind) label() string  { return "repair mutation lease" }

type RepairLeaseID struct{ typedID[repairLeaseIDKind] }

func ParseRepairLeaseID(raw string) (RepairLeaseID, error) {
	v, e := parseTypedID[repairLeaseIDKind](raw)
	return RepairLeaseID{v}, e
}
func NewRepairLeaseID() (RepairLeaseID, error) {
	v, e := newTypedID[repairLeaseIDKind]()
	return RepairLeaseID{v}, e
}

type canonicalSurfaceIDKind struct{}

func (canonicalSurfaceIDKind) prefix() string { return "srf" }
func (canonicalSurfaceIDKind) label() string  { return "canonical repair surface" }

type CanonicalSurfaceID struct {
	typedID[canonicalSurfaceIDKind]
}

func ParseCanonicalSurfaceID(raw string) (CanonicalSurfaceID, error) {
	v, e := parseTypedID[canonicalSurfaceIDKind](raw)
	return CanonicalSurfaceID{v}, e
}
func NewCanonicalSurfaceID() (CanonicalSurfaceID, error) {
	v, e := newTypedID[canonicalSurfaceIDKind]()
	return CanonicalSurfaceID{v}, e
}

type authorityManifestIDKind struct{}

func (authorityManifestIDKind) prefix() string { return "ram" }
func (authorityManifestIDKind) label() string  { return "repair authority manifest" }

type AuthorityManifestID struct {
	typedID[authorityManifestIDKind]
}

func ParseAuthorityManifestID(raw string) (AuthorityManifestID, error) {
	v, e := parseTypedID[authorityManifestIDKind](raw)
	return AuthorityManifestID{v}, e
}
func NewAuthorityManifestID() (AuthorityManifestID, error) {
	v, e := newTypedID[authorityManifestIDKind]()
	return AuthorityManifestID{v}, e
}

type repairIntegrationIDKind struct{}

func (repairIntegrationIDKind) prefix() string { return "rpi" }
func (repairIntegrationIDKind) label() string  { return "repair integration" }

type RepairIntegrationID struct {
	typedID[repairIntegrationIDKind]
}

func ParseRepairIntegrationID(raw string) (RepairIntegrationID, error) {
	v, e := parseTypedID[repairIntegrationIDKind](raw)
	return RepairIntegrationID{v}, e
}
func NewRepairIntegrationID() (RepairIntegrationID, error) {
	v, e := newTypedID[repairIntegrationIDKind]()
	return RepairIntegrationID{v}, e
}

type CanonicalSurfaceKind string

const (
	CanonicalSurfaceFile       CanonicalSurfaceKind = "file"
	CanonicalSurfacePackage    CanonicalSurfaceKind = "package"
	CanonicalSurfaceSymbol     CanonicalSurfaceKind = "symbol"
	CanonicalSurfaceType       CanonicalSurfaceKind = "type"
	CanonicalSurfaceAPI        CanonicalSurfaceKind = "api"
	CanonicalSurfaceSchema     CanonicalSurfaceKind = "schema"
	CanonicalSurfaceTable      CanonicalSurfaceKind = "table"
	CanonicalSurfaceColumn     CanonicalSurfaceKind = "column"
	CanonicalSurfaceState      CanonicalSurfaceKind = "state"
	CanonicalSurfaceConfig     CanonicalSurfaceKind = "config"
	CanonicalSurfaceDependency CanonicalSurfaceKind = "dependency"
	CanonicalSurfaceInvariant  CanonicalSurfaceKind = "invariant"
	CanonicalSurfaceOracle     CanonicalSurfaceKind = "oracle"
)

func (k CanonicalSurfaceKind) IsValid() bool {
	switch k {
	case CanonicalSurfaceFile, CanonicalSurfacePackage, CanonicalSurfaceSymbol, CanonicalSurfaceType, CanonicalSurfaceAPI, CanonicalSurfaceSchema, CanonicalSurfaceTable, CanonicalSurfaceColumn, CanonicalSurfaceState, CanonicalSurfaceConfig, CanonicalSurfaceDependency, CanonicalSurfaceInvariant, CanonicalSurfaceOracle:
		return true
	}
	return false
}

func ParseCanonicalSurfaceKind(raw string) (CanonicalSurfaceKind, error) {
	value := CanonicalSurfaceKind(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown canonical surface kind %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type SurfaceAccess string

const (
	SurfaceAccessRead  SurfaceAccess = "read"
	SurfaceAccessWrite SurfaceAccess = "write"
)

func (access SurfaceAccess) IsValid() bool {
	return access == SurfaceAccessRead || access == SurfaceAccessWrite
}

func ParseSurfaceAccess(raw string) (SurfaceAccess, error) {
	value := SurfaceAccess(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown surface access %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type RepairDependencyRelation string

const (
	RepairDependencyDirectional     RepairDependencyRelation = "directional"
	RepairDependencyUncertain       RepairDependencyRelation = "uncertain"
	RepairDependencySharedInvariant RepairDependencyRelation = "shared-invariant"
)

func (relation RepairDependencyRelation) IsValid() bool {
	return relation == RepairDependencyDirectional || relation == RepairDependencyUncertain || relation == RepairDependencySharedInvariant
}

type RepairGroupState string

const (
	RepairGroupPending         RepairGroupState = "pending"
	RepairGroupReady           RepairGroupState = "ready"
	RepairGroupRunning         RepairGroupState = "running"
	RepairGroupPatched         RepairGroupState = "patched"
	RepairGroupValidating      RepairGroupState = "validating"
	RepairGroupComplete        RepairGroupState = "complete"
	RepairGroupRetryableFailed RepairGroupState = "retryable-failed"
	RepairGroupNeedsReplan     RepairGroupState = "needs-replan"
	RepairGroupBlocked         RepairGroupState = "blocked"
)

func (s RepairGroupState) IsValid() bool {
	switch s {
	case RepairGroupPending, RepairGroupReady, RepairGroupRunning, RepairGroupPatched, RepairGroupValidating, RepairGroupComplete, RepairGroupRetryableFailed, RepairGroupNeedsReplan, RepairGroupBlocked:
		return true
	}
	return false
}

func ParseRepairGroupState(raw string) (RepairGroupState, error) {
	value := RepairGroupState(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown repair group state %q", ErrUnknownState, raw)
	}
	return value, nil
}
func ValidateRepairGroupTransition(from, to RepairGroupState) error {
	legal := map[[2]RepairGroupState]bool{
		{RepairGroupPending, RepairGroupReady}: true, {RepairGroupReady, RepairGroupRunning}: true,
		{RepairGroupRunning, RepairGroupPatched}: true, {RepairGroupRunning, RepairGroupRetryableFailed}: true, {RepairGroupRunning, RepairGroupNeedsReplan}: true, {RepairGroupRunning, RepairGroupBlocked}: true,
		{RepairGroupPatched, RepairGroupValidating}: true, {RepairGroupPatched, RepairGroupNeedsReplan}: true,
		{RepairGroupValidating, RepairGroupComplete}: true, {RepairGroupValidating, RepairGroupRetryableFailed}: true, {RepairGroupValidating, RepairGroupNeedsReplan}: true, {RepairGroupValidating, RepairGroupBlocked}: true,
		{RepairGroupRetryableFailed, RepairGroupReady}: true, {RepairGroupNeedsReplan, RepairGroupPending}: true,
	}
	if !from.IsValid() || !to.IsValid() || !legal[[2]RepairGroupState{from, to}] {
		return fmt.Errorf("%w: repair group %s -> %s", ErrInvalidTransition, from, to)
	}
	return nil
}

type RepairAttemptState string

const (
	RepairAttemptRunning         RepairAttemptState = "running"
	RepairAttemptResultPersisted RepairAttemptState = "result-persisted"
	RepairAttemptConsumed        RepairAttemptState = "consumed"
	RepairAttemptRetryable       RepairAttemptState = "retryable"
	RepairAttemptFailed          RepairAttemptState = "failed"
)

func (s RepairAttemptState) IsValid() bool {
	return s == RepairAttemptRunning || s == RepairAttemptResultPersisted || s == RepairAttemptConsumed || s == RepairAttemptRetryable || s == RepairAttemptFailed
}

func ParseRepairAttemptState(raw string) (RepairAttemptState, error) {
	value := RepairAttemptState(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: unknown repair attempt state %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

func ValidateRepairAttemptTransition(from, to RepairAttemptState) error {
	legal := from == RepairAttemptRunning && (to == RepairAttemptResultPersisted || to == RepairAttemptRetryable || to == RepairAttemptFailed) || from == RepairAttemptResultPersisted && to == RepairAttemptConsumed
	if !from.IsValid() || !to.IsValid() || !legal {
		return fmt.Errorf("%w: repair attempt %s -> %s", ErrInvalidTransition, from, to)
	}
	return nil
}

type RepairAttemptFailureClass string

const (
	RepairFailureProvider        RepairAttemptFailureClass = "provider"
	RepairFailureDecode          RepairAttemptFailureClass = "decode"
	RepairFailureSemantic        RepairAttemptFailureClass = "semantic"
	RepairFailurePatchInvalid    RepairAttemptFailureClass = "patch-invalid"
	RepairFailurePatchIncomplete RepairAttemptFailureClass = "patch-incomplete"
	RepairFailurePatchStale      RepairAttemptFailureClass = "patch-stale"
	RepairFailureScopeViolation  RepairAttemptFailureClass = "scope-violation"
	RepairFailureGOODRegression  RepairAttemptFailureClass = "good-regression"
	RepairFailureNeedsReplan     RepairAttemptFailureClass = "needs-replan"
	RepairFailureBlocked         RepairAttemptFailureClass = "blocked"
	RepairFailureStaleAuthority  RepairAttemptFailureClass = "stale-authority"
	RepairFailureStaleFrontier   RepairAttemptFailureClass = "stale-frontier"
	RepairFailureOracleMutation  RepairAttemptFailureClass = "oracle-mutation"
)

func (c RepairAttemptFailureClass) IsValid() bool {
	switch c {
	case RepairFailureProvider, RepairFailureDecode, RepairFailureSemantic, RepairFailurePatchInvalid, RepairFailurePatchIncomplete, RepairFailurePatchStale, RepairFailureScopeViolation, RepairFailureGOODRegression, RepairFailureNeedsReplan, RepairFailureBlocked, RepairFailureStaleAuthority, RepairFailureStaleFrontier, RepairFailureOracleMutation:
		return true
	default:
		return false
	}
}

func ParseRepairAttemptFailureClass(raw string) (RepairAttemptFailureClass, error) {
	value := RepairAttemptFailureClass(raw)
	if !value.IsValid() {
		return "", fmt.Errorf("%w: invalid repair attempt failure class %q", ErrInvalidRepairRecord, raw)
	}
	return value, nil
}

type StagedRevisionKind string

const (
	StagedRevisionRoot        StagedRevisionKind = "root"
	StagedRevisionPatch       StagedRevisionKind = "patch"
	StagedRevisionIntegration StagedRevisionKind = "integration"
)

func (k StagedRevisionKind) IsValid() bool {
	return k == StagedRevisionRoot || k == StagedRevisionPatch || k == StagedRevisionIntegration
}

type RepairFindingState string

const (
	RepairFindingOpen            RepairFindingState = "open"
	RepairFindingStagedClosed    RepairFindingState = "staged-closed"
	RepairFindingCommittedClosed RepairFindingState = "committed-closed"
	RepairFindingSuperseded      RepairFindingState = "superseded"
	RepairFindingInvalid         RepairFindingState = "invalid"
)

func (state RepairFindingState) IsValid() bool {
	switch state {
	case RepairFindingOpen, RepairFindingStagedClosed, RepairFindingCommittedClosed, RepairFindingSuperseded, RepairFindingInvalid:
		return true
	}
	return false
}

type EpochAuthoritySnapshot struct {
	ManifestID                                                                           AuthorityManifestID
	AuthorityHash, MustHash, GoodHash, PreferenceHash, MemoryHash, ShapeHash, OracleHash ContentHash
}

func NewEpochAuthoritySnapshot(value EpochAuthoritySnapshot) (EpochAuthoritySnapshot, error) {
	if value.ManifestID.IsZero() || invalidHashes(value.AuthorityHash, value.MustHash, value.GoodHash, value.PreferenceHash, value.MemoryHash, value.ShapeHash, value.OracleHash) {
		return EpochAuthoritySnapshot{}, fmt.Errorf("%w: epoch authority snapshot is incomplete", ErrInvalidRepairRecord)
	}
	return value, nil
}

type AuthorityManifest struct {
	ID                                                                                   AuthorityManifestID
	ProjectID                                                                            ProjectID
	MustHash, GoodHash, PreferenceHash, MemoryHash, ShapeHash, OracleHash, AuthorityHash ContentHash
	SourceRevisionHash, ProvenanceHash                                                   ContentHash
}

// DeriveAuthorityManifestHash binds correctness authority to MUST, committed
// GOOD, and authoritative oracle manifests. Preference, memory, and shape are
// deliberately excluded from correctness authority.
func DeriveAuthorityManifestHash(must, good, oracle ContentHash) (ContentHash, error) {
	if invalidHashes(must, good, oracle) {
		return "", fmt.Errorf("%w: authority manifest components are invalid", ErrInvalidRepairRecord)
	}
	sum := sha256.Sum256([]byte("must=" + must.String() + "\ngood=" + good.String() + "\noracle=" + oracle.String() + "\n"))
	return ParseContentHash(hex.EncodeToString(sum[:]))
}

func NewAuthorityManifest(v AuthorityManifest) (AuthorityManifest, error) {
	if v.ID.IsZero() || v.ProjectID.IsZero() || invalidHashes(v.MustHash, v.GoodHash, v.PreferenceHash, v.MemoryHash, v.ShapeHash, v.OracleHash, v.AuthorityHash, v.SourceRevisionHash, v.ProvenanceHash) {
		return AuthorityManifest{}, fmt.Errorf("%w: authority manifest identity and hashes required", ErrInvalidRepairRecord)
	}
	expected, err := DeriveAuthorityManifestHash(v.MustHash, v.GoodHash, v.OracleHash)
	if err != nil || v.AuthorityHash != expected {
		return AuthorityManifest{}, fmt.Errorf("%w: authority manifest hash does not match correctness components", ErrInvalidRepairRecord)
	}
	return v, nil
}

type CanonicalSurface struct {
	ID                                             CanonicalSurfaceID
	ProjectID                                      ProjectID
	Kind                                           CanonicalSurfaceKind
	Revision                                       uint64
	CanonicalNameHash, ContentHash, ProvenanceHash ContentHash
}

func NewCanonicalSurface(v CanonicalSurface) (CanonicalSurface, error) {
	if v.ID.IsZero() || v.ProjectID.IsZero() || !v.Kind.IsValid() || v.Revision == 0 || invalidHashes(v.CanonicalNameHash, v.ContentHash, v.ProvenanceHash) {
		return CanonicalSurface{}, fmt.Errorf("%w: canonical surface identity, revision and hashes required", ErrInvalidRepairRecord)
	}
	return v, nil
}

type RepairGroup struct {
	ID                                                                                                                           RepairGroupID
	EpochID                                                                                                                      RepairEpochID
	StableKeyHash, BaseCandidateHash, ScheduledReadHash, ScheduledWriteHash, ForbiddenWriteHash, PatchBudgetHash, ProvenanceHash ContentHash
	State                                                                                                                        RepairGroupState
	CurrentAttemptID                                                                                                             *RepairAttemptID
}

func NewRepairGroup(v RepairGroup) (RepairGroup, error) {
	if v.ID.IsZero() || v.EpochID.IsZero() || !v.State.IsValid() || invalidHashes(v.StableKeyHash, v.BaseCandidateHash, v.ScheduledReadHash, v.ScheduledWriteHash, v.ForbiddenWriteHash, v.PatchBudgetHash, v.ProvenanceHash) {
		return RepairGroup{}, fmt.Errorf("%w: repair group identity, state, scope and hashes required", ErrInvalidRepairRecord)
	}
	if v.CurrentAttemptID != nil && v.CurrentAttemptID.IsZero() {
		return RepairGroup{}, ErrInvalidRepairRecord
	}
	return v, nil
}

type RepairGroupAttempt struct {
	ID                                                                    RepairAttemptID
	GroupID                                                               RepairGroupID
	Attempt                                                               uint64
	IdempotencyKey                                                        string
	BaseCandidateHash, ContextHash, AuthorityManifestHash, ProvenanceHash ContentHash
	State                                                                 RepairAttemptState
}

func NewRepairGroupAttempt(v RepairGroupAttempt) (RepairGroupAttempt, error) {
	if v.ID.IsZero() || v.GroupID.IsZero() || v.Attempt == 0 || strings.TrimSpace(v.IdempotencyKey) == "" || !v.State.IsValid() || invalidHashes(v.BaseCandidateHash, v.ContextHash, v.AuthorityManifestHash, v.ProvenanceHash) {
		return RepairGroupAttempt{}, fmt.Errorf("%w: repair attempt identity, key, state and hashes required", ErrInvalidRepairRecord)
	}
	return v, nil
}

type RepairMutationLease struct {
	ID                                  RepairLeaseID
	EpochID                             RepairEpochID
	GroupID                             RepairGroupID
	AttemptID                           RepairAttemptID
	SurfaceManifestHash, ProvenanceHash ContentHash
	ExpiresAt                           time.Time
}

func NewRepairMutationLease(v RepairMutationLease) (RepairMutationLease, error) {
	if v.ID.IsZero() || v.EpochID.IsZero() || v.GroupID.IsZero() || v.AttemptID.IsZero() || v.ExpiresAt.IsZero() || invalidHashes(v.SurfaceManifestHash, v.ProvenanceHash) {
		return RepairMutationLease{}, fmt.Errorf("%w: mutation lease identity, expiry and hashes required", ErrInvalidRepairRecord)
	}
	return v, nil
}

var ErrStaleAuthority = errors.New("repair epoch authority is stale")

// CanonicalRepairRevision is an immutable node in the epoch revision DAG.
type CanonicalRepairRevision struct {
	ID                                                  StagedRevisionID
	EpochID                                             RepairEpochID
	RootHash, ParentHash, CandidateHash, ProvenanceHash ContentHash
	ParentRevisionID                                    *StagedRevisionID
	OriginGroupID                                       *RepairGroupID
	OriginAttemptID                                     *RepairAttemptID
	PatchProposalID                                     *PatchProposalID
	Kind                                                StagedRevisionKind
	CanonicalFinal                                      bool
}

func NewCanonicalRepairRevision(value CanonicalRepairRevision) (CanonicalRepairRevision, error) {
	if value.ID.IsZero() || value.EpochID.IsZero() || !value.Kind.IsValid() || invalidHashes(value.RootHash, value.ParentHash, value.CandidateHash, value.ProvenanceHash) {
		return CanonicalRepairRevision{}, fmt.Errorf("%w: repair revision identity, lineage, kind, and hashes required", ErrInvalidRepairRecord)
	}
	if value.Kind == StagedRevisionRoot {
		if value.ParentRevisionID != nil || value.OriginGroupID != nil || value.OriginAttemptID != nil || value.ParentHash != value.RootHash {
			return CanonicalRepairRevision{}, fmt.Errorf("%w: root revision cannot claim an origin", ErrInvalidRepairRecord)
		}
	} else {
		if value.ParentRevisionID == nil || value.ParentRevisionID.IsZero() {
			return CanonicalRepairRevision{}, fmt.Errorf("%w: non-root revision requires a parent", ErrInvalidRepairRecord)
		}
		if value.Kind == StagedRevisionPatch && (value.OriginGroupID == nil || value.OriginGroupID.IsZero() || value.OriginAttemptID == nil || value.OriginAttemptID.IsZero()) {
			return CanonicalRepairRevision{}, fmt.Errorf("%w: patch revision requires group and attempt", ErrInvalidRepairRecord)
		}
		if value.Kind == StagedRevisionPatch && (value.PatchProposalID == nil || value.PatchProposalID.IsZero()) {
			return CanonicalRepairRevision{}, fmt.Errorf("%w: patch revision requires patch proposal", ErrInvalidRepairRecord)
		}
		if value.Kind != StagedRevisionPatch && value.PatchProposalID != nil {
			return CanonicalRepairRevision{}, fmt.Errorf("%w: non-patch revision cannot claim patch proposal", ErrInvalidRepairRecord)
		}
		if value.CanonicalFinal && value.Kind != StagedRevisionIntegration {
			return CanonicalRepairRevision{}, fmt.Errorf("%w: canonical final revision must be an integration", ErrInvalidRepairRecord)
		}
	}
	return value, nil
}

// RepairIntegration records deterministic composition of revision DAG nodes.
type RepairIntegration struct {
	ID                           RepairIntegrationID
	EpochID                      RepairEpochID
	OutputRevisionID             StagedRevisionID
	InputRevisionIDs             []StagedRevisionID
	OrderingHash, ProvenanceHash ContentHash
}

func NewRepairIntegration(value RepairIntegration) (RepairIntegration, error) {
	if value.ID.IsZero() || value.EpochID.IsZero() || value.OutputRevisionID.IsZero() || len(value.InputRevisionIDs) < 1 || invalidHashes(value.OrderingHash, value.ProvenanceHash) {
		return RepairIntegration{}, fmt.Errorf("%w: integration identity, inputs, and ordering required", ErrInvalidRepairRecord)
	}
	seen := map[StagedRevisionID]bool{}
	for _, id := range value.InputRevisionIDs {
		if id.IsZero() || id == value.OutputRevisionID || seen[id] {
			return RepairIntegration{}, fmt.Errorf("%w: integration revision references are invalid", ErrInvalidRepairRecord)
		}
		seen[id] = true
	}
	return value, nil
}

// RepairGateBinding authenticates deterministic evidence against all freshness dimensions.
type RepairGateBinding struct {
	CandidateHash, AuthorityManifestHash, OracleManifestHash, EnvironmentHash, ResultHash ContentHash
}

func NewRepairGateBinding(value RepairGateBinding) (RepairGateBinding, error) {
	if invalidHashes(value.CandidateHash, value.AuthorityManifestHash, value.OracleManifestHash, value.EnvironmentHash, value.ResultHash) {
		return RepairGateBinding{}, fmt.Errorf("%w: gate freshness binding is incomplete", ErrInvalidRepairRecord)
	}
	return value, nil
}
