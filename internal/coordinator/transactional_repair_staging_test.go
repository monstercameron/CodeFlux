package coordinator

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/repair"
)

type capturedRepairStagingStore struct {
	patches []domain.PatchProposal
	staged  []domain.StagedRevision
}

func (store *capturedRepairStagingStore) RecordPatchProposal(_ context.Context, _ domain.ProjectID, value domain.PatchProposal) error {
	store.patches = append(store.patches, value)
	return nil
}
func (store *capturedRepairStagingStore) RecordStagedRevision(_ context.Context, _ domain.ProjectID, value domain.StagedRevision) error {
	store.staged = append(store.staged, value)
	return nil
}

func TestScopeViolationNeverConsumesAStagedRevision(t *testing.T) {
	input := repairStagingFixture(t)
	forbidden, _ := repair.NewSurfaceSet(repair.Surface{Kind: repair.SurfaceFile, Name: "other.go"})
	input.Allowed = forbidden
	store := &capturedRepairStagingStore{}
	if _, err := stageRepairPatch(t.Context(), store, input); err == nil {
		t.Fatal("scope violation accepted")
	}
	if len(store.patches) != 0 || len(store.staged) != 0 {
		t.Fatalf("scope violation wrote patch=%d staged=%d", len(store.patches), len(store.staged))
	}
	input = repairStagingFixture(t)
	input.EffectsInput.After["main.go"] = repair.FileState{Content: []byte("package main\nfunc Changed(){}\n"), Symlink: true}
	if _, err := stageRepairPatch(t.Context(), store, input); err == nil || len(store.staged) != 0 {
		t.Fatal("symlink write consumed a staged revision")
	}
}

func TestValidBoundedDeltaBecomesOneInternalCandidate(t *testing.T) {
	input := repairStagingFixture(t)
	store := &capturedRepairStagingStore{}
	effects, err := stageRepairPatch(t.Context(), store, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.patches) != 1 || len(store.staged) != 1 || store.staged[0].ContentHash != input.CandidateHash || effects.ChangedLines == 0 {
		t.Fatalf("patches=%+v staged=%+v effects=%+v", store.patches, store.staged, effects)
	}
}

func repairStagingFixture(t *testing.T) stageRepairPatchInput {
	t.Helper()
	projectID, _ := domain.ParseProjectID("prj_018f0c12-3456-7abc-8def-0123456789ab")
	epochID, _ := domain.ParseRepairEpochID("rep_018f0c12-3456-7abc-8def-0123456789ac")
	patchID, _ := domain.ParsePatchProposalID("pat_018f0c12-3456-7abc-8def-0123456789ad")
	stagedID, _ := domain.ParseStagedRevisionID("stg_018f0c12-3456-7abc-8def-0123456789ae")
	findingID, _ := domain.ParseFindingID("fnd_018f0c12-3456-7abc-8def-0123456789af")
	base := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	candidate, _ := domain.ParseContentHash("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	provenance, _ := domain.ParseContentHash("cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc")
	file, _ := repair.NewSurfaceSet(repair.Surface{Kind: repair.SurfaceFile, Name: "main.go", Parent: "package:main"}, repair.Surface{Kind: repair.SurfacePackage, Name: "main"}, repair.Surface{Kind: repair.SurfaceSymbol, Name: "Changed", Parent: "file:main.go"}, repair.Surface{Kind: repair.SurfaceAPI, Name: "Changed", Parent: "symbol:Changed"})
	patch := "--- a/main.go\n+++ b/main.go\n@@ -1 +1,2 @@\n package main\n+func Changed(){}\n"
	return stageRepairPatchInput{ProjectID: projectID, EpochProjectID: projectID, EpochID: epochID, PatchID: patchID, StagedID: stagedID, Sequence: 2,
		Proposal: repair.PatchProposal{BaseHash: base, FindingIDs: []string{"BAD-1"}, PredictedWrites: file, Patch: patch}, ProposalRules: repair.ProposalRules{ExpectedBaseHash: base, AssignedFindingIDs: map[string]struct{}{"BAD-1": {}}, MaxPatchBytes: 4096},
		EffectsInput: repair.EffectsInput{Patch: patch, Before: map[string]repair.FileState{"main.go": {Content: []byte("package main\n")}}, After: map[string]repair.FileState{"main.go": {Content: []byte("package main\nfunc Changed(){}\n")}}}, Allowed: file,
		Budget: repair.PatchBudget{Revision: "budget-1", MaxFiles: 1, MaxPackages: 1, MaxSymbols: 1, MaxChangedLines: 4, AllowPublicAPIChange: true}, CandidateHash: candidate, ProvenanceHash: provenance, FindingIDs: map[string]domain.FindingID{"BAD-1": findingID}}
}
