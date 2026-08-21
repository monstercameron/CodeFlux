package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func durableHash(c string) ContentHash { v, _ := ParseContentHash(strings.Repeat(c, 64)); return v }
func durableID[T any](t *testing.T, parse func(string) (T, error), prefix string, n int) T {
	t.Helper()
	v, err := parse(prefix + repairUUID(n))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDurableRepairEnumsAndTransitions(t *testing.T) {
	for _, raw := range []string{"file", "package", "symbol", "type", "api", "schema", "table", "column", "state", "config", "dependency", "invariant", "oracle"} {
		if _, err := ParseCanonicalSurfaceKind(raw); err != nil {
			t.Errorf("surface %s: %v", raw, err)
		}
	}
	for _, raw := range []string{"read", "write"} {
		if _, err := ParseSurfaceAccess(raw); err != nil {
			t.Errorf("access %s: %v", raw, err)
		}
	}
	for _, raw := range []string{"pending", "ready", "running", "patched", "validating", "complete", "retryable-failed", "needs-replan", "blocked"} {
		if _, err := ParseRepairGroupState(raw); err != nil {
			t.Errorf("group %s: %v", raw, err)
		}
	}
	for _, raw := range []string{"running", "result-persisted", "consumed", "retryable"} {
		if _, err := ParseRepairAttemptState(raw); err != nil {
			t.Errorf("attempt %s: %v", raw, err)
		}
	}
	for _, raw := range []string{"root", "patch", "integration"} {
		if !StagedRevisionKind(raw).IsValid() {
			t.Errorf("revision kind %s invalid", raw)
		}
	}
	legal := [][2]RepairGroupState{{RepairGroupPending, RepairGroupReady}, {RepairGroupReady, RepairGroupRunning}, {RepairGroupRunning, RepairGroupPatched}, {RepairGroupPatched, RepairGroupValidating}, {RepairGroupValidating, RepairGroupComplete}, {RepairGroupRunning, RepairGroupRetryableFailed}, {RepairGroupRetryableFailed, RepairGroupReady}}
	for _, edge := range legal {
		if err := ValidateRepairGroupTransition(edge[0], edge[1]); err != nil {
			t.Errorf("legal %v: %v", edge, err)
		}
	}
	if err := ValidateRepairGroupTransition(RepairGroupComplete, RepairGroupReady); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("illegal transition=%v", err)
	}
	for _, raw := range []string{"bogus", ""} {
		if _, err := ParseRepairGroupState(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestDurableRepairConstructorsBindFreshnessAndLineage(t *testing.T) {
	project := durableID(t, ParseProjectID, "prj_", 90001)
	epoch := durableID(t, ParseRepairEpochID, "rep_", 90002)
	manifestID := durableID(t, ParseAuthorityManifestID, "ram_", 90003)
	must, good, oracle := durableHash("1"), durableHash("2"), durableHash("3")
	authority, _ := DeriveAuthorityManifestHash(must, good, oracle)
	manifest := AuthorityManifest{ID: manifestID, ProjectID: project, MustHash: must, GoodHash: good, PreferenceHash: durableHash("4"), MemoryHash: durableHash("5"), ShapeHash: durableHash("6"), OracleHash: oracle, AuthorityHash: authority, SourceRevisionHash: durableHash("7"), ProvenanceHash: durableHash("8")}
	if _, err := NewAuthorityManifest(manifest); err != nil {
		t.Fatal(err)
	}
	manifest.AuthorityHash = durableHash("9")
	if _, err := NewAuthorityManifest(manifest); err == nil {
		t.Fatal("accepted forged authority hash")
	}
	surface := CanonicalSurface{ID: durableID(t, ParseCanonicalSurfaceID, "srf_", 90004), ProjectID: project, Kind: CanonicalSurfaceFile, Revision: 1, CanonicalNameHash: durableHash("a"), ContentHash: durableHash("b"), ProvenanceHash: durableHash("c")}
	if _, err := NewCanonicalSurface(surface); err != nil {
		t.Fatal(err)
	}
	group := RepairGroup{ID: durableID(t, ParseRepairGroupID, "rpg_", 90005), EpochID: epoch, StableKeyHash: durableHash("1"), BaseCandidateHash: durableHash("2"), ScheduledReadHash: durableHash("3"), ScheduledWriteHash: durableHash("4"), ForbiddenWriteHash: durableHash("5"), PatchBudgetHash: durableHash("6"), ProvenanceHash: durableHash("7"), State: RepairGroupPending}
	if _, err := NewRepairGroup(group); err != nil {
		t.Fatal(err)
	}
	attempt := RepairGroupAttempt{ID: durableID(t, ParseRepairAttemptID, "rpa_", 90006), GroupID: group.ID, Attempt: 1, IdempotencyKey: "stable-attempt", BaseCandidateHash: durableHash("1"), ContextHash: durableHash("2"), AuthorityManifestHash: authority, ProvenanceHash: durableHash("3"), State: RepairAttemptRunning}
	if _, err := NewRepairGroupAttempt(attempt); err != nil {
		t.Fatal(err)
	}
	lease := RepairMutationLease{ID: durableID(t, ParseRepairLeaseID, "rpl_", 90007), EpochID: epoch, GroupID: group.ID, AttemptID: attempt.ID, SurfaceManifestHash: durableHash("4"), ProvenanceHash: durableHash("5"), ExpiresAt: time.Now().Add(time.Minute)}
	if _, err := NewRepairMutationLease(lease); err != nil {
		t.Fatal(err)
	}
	rootID := durableID(t, ParseStagedRevisionID, "stg_", 90008)
	patchID := durableID(t, ParsePatchProposalID, "pat_", 90009)
	patchRevision := CanonicalRepairRevision{ID: durableID(t, ParseStagedRevisionID, "stg_", 90010), EpochID: epoch, RootHash: durableHash("1"), ParentHash: durableHash("1"), CandidateHash: durableHash("2"), ProvenanceHash: durableHash("3"), ParentRevisionID: &rootID, OriginGroupID: &group.ID, OriginAttemptID: &attempt.ID, PatchProposalID: &patchID, Kind: StagedRevisionPatch}
	if _, err := NewCanonicalRepairRevision(patchRevision); err != nil {
		t.Fatal(err)
	}
	patchRevision.PatchProposalID = nil
	if _, err := NewCanonicalRepairRevision(patchRevision); err == nil {
		t.Fatal("accepted patch revision without proposal")
	}
	integration := CanonicalRepairRevision{ID: durableID(t, ParseStagedRevisionID, "stg_", 90011), EpochID: epoch, RootHash: durableHash("1"), ParentHash: durableHash("2"), CandidateHash: durableHash("3"), ProvenanceHash: durableHash("4"), ParentRevisionID: &rootID, Kind: StagedRevisionIntegration, CanonicalFinal: true}
	if _, err := NewCanonicalRepairRevision(integration); err != nil {
		t.Fatal(err)
	}
	binding := RepairGateBinding{CandidateHash: durableHash("1"), AuthorityManifestHash: authority, OracleManifestHash: oracle, EnvironmentHash: durableHash("2"), ResultHash: durableHash("3")}
	if _, err := NewRepairGateBinding(binding); err != nil {
		t.Fatal(err)
	}
}
