package domain

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func repairUUID(number int) string { return fmt.Sprintf("01890f3c-4a00-7abc-8def-%012x", number) }
func repairHash(character byte) ContentHash {
	value, _ := ParseContentHash(string(makeBytes(character, 64)))
	return value
}
func makeBytes(character byte, count int) []byte {
	value := make([]byte, count)
	for index := range value {
		value[index] = character
	}
	return value
}

func TestRepairEnumsRoundTripAndRejectUnknownValues(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		parse  func(string) (string, error)
	}{
		{"epoch", []string{"epoch-open", "patching", "integrating", "reviewing", "promotable"}, func(raw string) (string, error) { v, e := ParseRepairEpochState(raw); return string(v), e }},
		{"authority-kind", []string{"must", "good", "bad", "pref"}, func(raw string) (string, error) { v, e := ParseAuthorityKind(raw); return string(v), e }},
		{"authority-status", []string{"provisional", "committed", "superseded", "invalid"}, func(raw string) (string, error) { v, e := ParseAuthorityStatus(raw); return string(v), e }},
		{"authority-source", []string{"user", "coordinator", "repository", "validation", "reviewer", "model"}, func(raw string) (string, error) { v, e := ParseAuthoritySource(raw); return string(v), e }},
		{"finding", []string{"open", "resolved", "duplicate", "unsupported", "accepted-limitation"}, func(raw string) (string, error) { v, e := ParseFindingDisposition(raw); return string(v), e }},
		{"dependency", []string{"hard", "soft"}, func(raw string) (string, error) { v, e := ParseDependencyStrength(raw); return string(v), e }},
		{"patch", []string{"proposed", "applied", "invalid", "scope-violation", "stale", "incomplete", "regression", "conflict"}, func(raw string) (string, error) { v, e := ParsePatchOutcome(raw); return string(v), e }},
		{"staged", []string{"candidate", "integrated", "cleared", "rejected", "promoted"}, func(raw string) (string, error) { v, e := ParseStagedRevisionStatus(raw); return string(v), e }},
		{"promotion", []string{"pending", "promoted", "conflict"}, func(raw string) (string, error) { v, e := ParsePromotionStatus(raw); return string(v), e }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, raw := range test.values {
				got, err := test.parse(raw)
				if err != nil || got != raw {
					t.Fatalf("parse %q = %q, %v", raw, got, err)
				}
			}
			for _, raw := range []string{"", "unknown", "GOOD", " candidate "} {
				if _, err := test.parse(raw); err == nil {
					t.Fatalf("invalid %q accepted", raw)
				}
			}
		})
	}
}

func TestRepairEpochTransitionGraphIsClosed(t *testing.T) {
	legal := map[[2]RepairEpochState]bool{{RepairEpochStateOpen, RepairEpochStatePatching}: true, {RepairEpochStatePatching, RepairEpochStateIntegrating}: true, {RepairEpochStateIntegrating, RepairEpochStateReviewing}: true, {RepairEpochStateReviewing, RepairEpochStatePatching}: true, {RepairEpochStateReviewing, RepairEpochStatePromotable}: true,
		// Rung 100 r18: a promotable epoch whose sealed candidate was superseded
		// by a re-fold demotes to reviewing so the fresh candidate earns its own
		// clearance.
		{RepairEpochStatePromotable, RepairEpochStateReviewing}: true}
	states := []RepairEpochState{RepairEpochStateOpen, RepairEpochStatePatching, RepairEpochStateIntegrating, RepairEpochStateReviewing, RepairEpochStatePromotable}
	for _, from := range states {
		for _, to := range states {
			err := ValidateRepairEpochTransition(from, to)
			if (err == nil) != legal[[2]RepairEpochState{from, to}] {
				t.Fatalf("transition %s -> %s err=%v", from, to, err)
			}
		}
	}
	if err := ValidateRepairEpochTransition("future", RepairEpochStatePatching); !errors.Is(err, ErrUnknownState) {
		t.Fatalf("unknown transition error=%v", err)
	}
}

func TestRepairRecordsRejectMissingIdentityHashProvenanceAndCrossReferences(t *testing.T) {
	project, _ := ParseProjectID("prj_" + repairUUID(1))
	task, _ := ParseTaskID("tsk_" + repairUUID(2))
	run, _ := ParseRunID("run_" + repairUUID(3))
	epochID, _ := ParseRepairEpochID("rep_" + repairUUID(4))
	invariantID, _ := ParseInvariantID("inv_" + repairUUID(5))
	authorityID, _ := ParseAuthorityItemID("aut_" + repairUUID(6))
	findingID, _ := ParseFindingID("fnd_" + repairUUID(7))
	patchID, _ := ParsePatchProposalID("pat_" + repairUUID(8))
	stagedID, _ := ParseStagedRevisionID("stg_" + repairUUID(9))
	promotionID, _ := ParsePromotionID("pro_" + repairUUID(10))
	h := repairHash('a')
	invariant := Invariant{ID: invariantID, ProjectID: project, StatementHash: h, SourceRevisionHash: h, ProvenanceHash: h}
	if _, err := NewInvariant(invariant); err != nil {
		t.Fatal(err)
	}
	badInvariant := invariant
	badInvariant.ProvenanceHash = ""
	if _, err := NewInvariant(badInvariant); err == nil {
		t.Fatal("missing invariant provenance accepted")
	}
	item := AuthorityItem{ID: authorityID, ProjectID: project, InvariantID: invariantID, Kind: AuthorityKindGood, Source: AuthoritySourceValidation, RecordedBy: AuthoritySourceCoordinator, SourceRevisionHash: h, AffectedSurfaces: []string{"file:a.go"}, OracleHash: &h, AuthorityHash: h, ProvenanceHash: h, Status: AuthorityStatusProvisional}
	validItem, err := NewAuthorityItem(item)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(validItem.AffectedSurfaces, item.AffectedSurfaces) {
		t.Fatal("surfaces changed")
	}
	badItem := item
	badItem.InvariantID = InvariantID{}
	if _, err := NewAuthorityItem(badItem); err == nil {
		t.Fatal("GOOD without invariant accepted")
	}
	badItem = item
	badItem.RecordedBy = AuthoritySourceModel
	badItem.Source = AuthoritySourceUser
	if _, err := NewAuthorityItem(badItem); err == nil {
		t.Fatal("model-authored user authority accepted")
	}
	badItem = item
	badItem.AffectedSurfaces = []string{"x", "x"}
	if _, err := NewAuthorityItem(badItem); err == nil {
		t.Fatal("duplicate surfaces accepted")
	}
	epoch := RepairEpoch{ID: epochID, ProjectID: project, TaskID: task, RunID: run, GraphID: "graph", FrontierRevision: 1, ExpectedFrontierHash: h, InitialCandidateHash: h, State: RepairEpochStateOpen}
	if _, err := NewRepairEpoch(epoch); err != nil {
		t.Fatal(err)
	}
	badEpoch := epoch
	badEpoch.TaskID = TaskID{}
	if _, err := NewRepairEpoch(badEpoch); err == nil {
		t.Fatal("epoch with zero task accepted")
	}
	finding := Finding{ID: findingID, EpochID: epochID, InvariantID: invariantID, AuthorityIDs: []AuthorityItemID{authorityID}, AffectedSurfaces: []string{"file:a.go"}, ObservedHash: h, ExpectedHash: h, CounterexampleHash: h, RegressionOracleHash: h, ProvenanceHash: h, ConfidenceMillionths: 900_000, Disposition: FindingDispositionOpen}
	if _, err := NewFinding(finding); err != nil {
		t.Fatal(err)
	}
	badFinding := finding
	badFinding.AuthorityIDs = []AuthorityItemID{{}}
	if _, err := NewFinding(badFinding); err == nil {
		t.Fatal("zero authority cross-reference accepted")
	}
	badFinding = finding
	badFinding.ConfidenceMillionths = 0
	if _, err := NewFinding(badFinding); err == nil {
		t.Fatal("zero confidence accepted")
	}
	badFinding = finding
	badFinding.Disposition = FindingDispositionDuplicate
	if _, err := NewFinding(badFinding); err == nil {
		t.Fatal("duplicate without identity accepted")
	}
	patch := PatchProposal{ID: patchID, EpochID: epochID, BaseHash: h, FindingIDs: []FindingID{findingID}, PredictedReadHash: h, PredictedWriteHash: h, PatchHash: h, TestsHash: h, AssumptionsHash: h, ProvenanceHash: h, Outcome: PatchOutcomeProposed}
	if _, err := NewPatchProposal(patch); err != nil {
		t.Fatal(err)
	}
	badPatch := patch
	badPatch.FindingIDs = []FindingID{{}}
	if _, err := NewPatchProposal(badPatch); err == nil {
		t.Fatal("zero finding cross-reference accepted")
	}
	staged := StagedRevision{ID: stagedID, EpochID: epochID, Sequence: 1, ParentHash: h, ContentHash: h, ProvenanceHash: h, Status: StagedRevisionStatusCandidate}
	if _, err := NewStagedRevision(staged); err != nil {
		t.Fatal(err)
	}
	badStaged := staged
	badStaged.Sequence = 0
	if _, err := NewStagedRevision(badStaged); err == nil {
		t.Fatal("zero staged sequence accepted")
	}
	promotion := Promotion{ID: promotionID, EpochID: epochID, ExpectedFrontierHash: h, CandidateHash: h, ClearedReviewHash: h, ProvenanceHash: h, Status: PromotionStatusPending}
	if _, err := NewPromotion(promotion); err != nil {
		t.Fatal(err)
	}
	badPromotion := promotion
	badPromotion.CandidateHash = ""
	if _, err := NewPromotion(badPromotion); err == nil {
		t.Fatal("missing promotion candidate accepted")
	}
}

func TestRepairTypedIDsAndContentHashesRejectMalformedValues(t *testing.T) {
	parsers := []func(string) error{func(raw string) error { _, e := ParseRepairEpochID(raw); return e }, func(raw string) error { _, e := ParseInvariantID(raw); return e }, func(raw string) error { _, e := ParseAuthorityItemID(raw); return e }, func(raw string) error { _, e := ParseFindingID(raw); return e }, func(raw string) error { _, e := ParsePatchProposalID(raw); return e }, func(raw string) error { _, e := ParseStagedRevisionID(raw); return e }, func(raw string) error { _, e := ParsePromotionID(raw); return e }}
	for _, parse := range parsers {
		if err := parse(""); !errors.Is(err, ErrInvalidID) {
			t.Fatalf("empty id error=%v", err)
		}
		if err := parse("bad_" + repairUUID(1)); !errors.Is(err, ErrInvalidID) {
			t.Fatalf("wrong prefix error=%v", err)
		}
	}
	for _, raw := range []string{"", string(makeBytes('a', 63)), string(makeBytes('A', 64)), string(makeBytes('z', 64))} {
		if _, err := ParseContentHash(raw); !errors.Is(err, ErrInvalidRepairRecord) {
			t.Fatalf("hash %q error=%v", raw, err)
		}
	}
}
