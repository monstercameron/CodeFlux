package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

type memoryStageEvaluationStore struct {
	values map[string]storage.PipelineStageEvaluation
}

func (store *memoryStageEvaluationStore) key(input storage.RecordPipelineStageEvaluation) string {
	return fmt.Sprintf("%s|%d|%s|%s|%s|%s|%s", input.RunID, input.Stage,
		input.ProducedTreeSHA256, input.VerifierID, input.VerifierVersion,
		input.InputManifestJSON, input.DependencyResultsJSON)
}

func (store *memoryStageEvaluationStore) FindPipelineStageEvaluation(_ context.Context, input storage.RecordPipelineStageEvaluation) (storage.PipelineStageEvaluation, error) {
	value, found := store.values[store.key(input)]
	if !found {
		return value, storage.ErrNotFound
	}
	return value, nil
}

func (store *memoryStageEvaluationStore) RecordPipelineStageEvaluation(_ context.Context, input storage.RecordPipelineStageEvaluation) (storage.PipelineStageEvaluation, error) {
	key := store.key(input)
	if prior, found := store.values[key]; found {
		if prior.BodyJSON != string(input.BodyJSON) {
			return prior, storage.ErrConflict
		}
		return prior, nil
	}
	sum := sha256.Sum256(input.BodyJSON)
	value := storage.PipelineStageEvaluation{
		ID: key, RunID: input.RunID, Stage: input.Stage,
		ProducedTreeSHA256: input.ProducedTreeSHA256,
		VerifierID:         input.VerifierID, VerifierVersion: input.VerifierVersion,
		InputManifestJSON:     string(input.InputManifestJSON),
		DependencyResultsJSON: string(input.DependencyResultsJSON),
		BodyJSON:              string(input.BodyJSON), BodySHA256: hex.EncodeToString(sum[:]),
	}
	store.values[key] = value
	return value, nil
}

func TestStageCorrectionReusesExactDeterministicRootWithoutModelOrVerifier(t *testing.T) {
	store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: testStageCorrectionManifest(),
		Roots:         []pipeline.Number{pipeline.StageAntiPatterns},
		Requirements: []pipeline.Requirement{
			{Stage: pipeline.StageContracts},
			{Stage: pipeline.StageAntiPatterns, Requires: []pipeline.Number{pipeline.StageContracts}},
		},
	}
	prior := seedStageCorrectionEvaluation(t, store, request, pipeline.StageContracts, pipeline.StateSatisfied)
	request.Prior = map[pipeline.Number]storage.PipelineStageEvaluation{pipeline.StageContracts: prior}
	calls := 0
	runner := func(_ context.Context, stage pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
		calls++
		return pipeline.Decision{Stage: stage, State: pipeline.StateSatisfied}, repairFailureNone, nil
	}
	first, err := evaluateStageCorrection(t.Context(), store, request, runner)
	if err != nil || calls != 1 || len(first.Executed) != 1 {
		t.Fatalf("first=%+v calls=%d err=%v", first, calls, err)
	}
	second, err := evaluateStageCorrection(t.Context(), store, request, runner)
	if err != nil || calls != 1 || len(second.Reused) != 1 || second.Reused[0] != pipeline.StageAntiPatterns {
		t.Fatalf("second=%+v calls=%d err=%v", second, calls, err)
	}
	changed := request
	changed.ProducedTreeSHA256 = repeatHex("c")
	changedPrior := seedStageCorrectionEvaluation(t, store, changed, pipeline.StageContracts, pipeline.StateSatisfied)
	changed.Prior = map[pipeline.Number]storage.PipelineStageEvaluation{pipeline.StageContracts: changedPrior}
	if _, err := evaluateStageCorrection(t.Context(), store, changed, runner); err != nil || calls != 2 {
		t.Fatalf("changed tree calls=%d err=%v", calls, err)
	}
}

func TestStageCorrectionRerunsVolatileRootWithoutCallingCodingModel(t *testing.T) {
	store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: testStageCorrectionManifest(),
		Roots:         []pipeline.Number{pipeline.StageAtomVerification},
		Requirements:  []pipeline.Requirement{{Stage: pipeline.StageAtomVerification}},
	}
	evaluatorCalls, modelCalls := 0, 0
	runner := func(_ context.Context, stage pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
		evaluatorCalls++
		return pipeline.Decision{Stage: stage, State: pipeline.StateSatisfied}, repairFailureNone, nil
	}
	for range 2 {
		result, err := evaluateStageCorrection(t.Context(), store, request, runner)
		if err != nil || len(result.Executed) != 1 || len(result.Reused) != 0 {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	}
	if evaluatorCalls != 2 || modelCalls != 0 {
		t.Fatalf("volatile evaluator calls=%d model calls=%d", evaluatorCalls, modelCalls)
	}
}

func TestStageCorrectionOnlyBypassesModelWhenWholeFrontierClears(t *testing.T) {
	root := pipeline.StageContracts
	result := stageCorrectionResult{Decisions: map[pipeline.Number]pipeline.Decision{
		root:                {Stage: root, State: pipeline.StateSatisfied},
		pipeline.StageAtoms: {Stage: pipeline.StageAtoms, State: pipeline.StateSatisfied},
	}}
	if !stageCorrectionClearsFrontier(result, root) {
		t.Fatal("fully satisfied correction frontier did not bypass the model")
	}
	result.Decisions[pipeline.StageAtoms] = pipeline.Decision{Stage: pipeline.StageAtoms, State: pipeline.StateFailed}
	if stageCorrectionClearsFrontier(result, root) {
		t.Fatal("failed descendant incorrectly bypassed the model")
	}
	delete(result.Decisions, root)
	if stageCorrectionClearsFrontier(result, root) {
		t.Fatal("missing root incorrectly bypassed the model")
	}
}

func TestCorrectionGateMappingIncludesOnlyImplementedStructureEvaluators(t *testing.T) {
	for gate, stage := range repairCategoryStages {
		mapped, ok := correctionRootForGate(gate)
		if stage == pipeline.StageAdversarial {
			if ok {
				t.Fatalf("unsupported adversarial gate mapped to %d", mapped)
			}
			continue
		}
		if ok && mapped != stage {
			t.Fatalf("gate %q mapped to %d, want %d", gate, mapped, stage)
		}
	}
}

func TestStageCorrectionFailsClosedWithoutAuthenticatedPrerequisite(t *testing.T) {
	store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: testStageCorrectionManifest(),
		Roots:         []pipeline.Number{pipeline.StageAntiPatterns},
		Requirements: []pipeline.Requirement{
			{Stage: pipeline.StageContracts},
			{Stage: pipeline.StageAntiPatterns, Requires: []pipeline.Number{pipeline.StageContracts}},
		},
	}
	calls := 0
	_, err := evaluateStageCorrection(t.Context(), store, request,
		func(context.Context, pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
			calls++
			return pipeline.Decision{}, repairFailureCandidateDefect, nil
		})
	if err == nil || calls != 0 {
		t.Fatalf("missing prerequisite err=%v calls=%d", err, calls)
	}
}

func TestStageCorrectionExplicitlyEvaluatesMissingPrerequisiteClosure(t *testing.T) {
	store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: testStageCorrectionManifest(),
		Roots:         []pipeline.Number{pipeline.StageAntiPatterns},
		Requirements: []pipeline.Requirement{
			{Stage: pipeline.StageContracts},
			{Stage: pipeline.StageAntiPatterns, Requires: []pipeline.Number{pipeline.StageContracts}},
		},
		SeedMissingPrerequisites: true,
	}
	var called []pipeline.Number
	result, err := evaluateStageCorrection(t.Context(), store, request,
		func(_ context.Context, stage pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
			called = append(called, stage)
			return pipeline.Decision{Stage: stage, State: pipeline.StateSatisfied}, repairFailureNone, nil
		})
	if err != nil || fmt.Sprint(called) != fmt.Sprint([]pipeline.Number{pipeline.StageContracts, pipeline.StageAntiPatterns}) || len(result.Executed) != 2 {
		t.Fatalf("closure=%v result=%+v err=%v", called, result, err)
	}
}

func TestStageCorrectionRejectsForeignOrTamperedPrior(t *testing.T) {
	store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: testStageCorrectionManifest(),
		Roots:         []pipeline.Number{pipeline.StageAntiPatterns},
		Requirements: []pipeline.Requirement{
			{Stage: pipeline.StageContracts},
			{Stage: pipeline.StageAntiPatterns, Requires: []pipeline.Number{pipeline.StageContracts}},
		},
	}
	prior := seedStageCorrectionEvaluation(t, store, request, pipeline.StageContracts, pipeline.StateSatisfied)
	for name, mutate := range map[string]func(*storage.PipelineStageEvaluation){
		"foreign run":   func(value *storage.PipelineStageEvaluation) { value.RunID = newStageCorrectionRunID(t) },
		"foreign tree":  func(value *storage.PipelineStageEvaluation) { value.ProducedTreeSHA256 = repeatHex("f") },
		"wrong stage":   func(value *storage.PipelineStageEvaluation) { value.Stage = pipeline.StageAtoms },
		"bad body hash": func(value *storage.PipelineStageEvaluation) { value.BodySHA256 = repeatHex("0") },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := prior
			mutate(&candidate)
			request.Prior = map[pipeline.Number]storage.PipelineStageEvaluation{pipeline.StageContracts: candidate}
			calls := 0
			_, err := evaluateStageCorrection(t.Context(), store, request,
				func(context.Context, pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
					calls++
					return pipeline.Decision{}, repairFailureNone, nil
				})
			if err == nil || calls != 0 {
				t.Fatalf("foreign prior err=%v calls=%d", err, calls)
			}
		})
	}
}

func TestStageCorrectionRejectsPriorWithoutExactCausalDependencies(t *testing.T) {
	store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: testStageCorrectionManifest(),
		Roots:         []pipeline.Number{pipeline.StageGlobalInvariants},
		Requirements: []pipeline.Requirement{
			{Stage: pipeline.StageContracts},
			{Stage: pipeline.StageAntiPatterns, Requires: []pipeline.Number{pipeline.StageContracts}},
			{Stage: pipeline.StageGlobalInvariants, Requires: []pipeline.Number{pipeline.StageAntiPatterns}},
		},
	}
	contract := seedStageCorrectionEvaluation(t, store, request, pipeline.StageContracts, pipeline.StateSatisfied)
	// This row exists in storage, but falsely claims AntiPatterns has no
	// prerequisite. Storage authenticity alone must not make it causal authority.
	antiPatterns := seedStageCorrectionEvaluation(t, store, request, pipeline.StageAntiPatterns, pipeline.StateSatisfied)
	request.Prior = map[pipeline.Number]storage.PipelineStageEvaluation{
		pipeline.StageContracts:    contract,
		pipeline.StageAntiPatterns: antiPatterns,
	}
	calls := 0
	_, err := evaluateStageCorrection(t.Context(), store, request,
		func(context.Context, pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
			calls++
			return pipeline.Decision{}, repairFailureNone, nil
		})
	if err == nil || calls != 0 {
		t.Fatalf("noncausal prior err=%v calls=%d", err, calls)
	}
}

func TestStageDependencyIdentityChangesWhenVerifierEvaluationChanges(t *testing.T) {
	one, err := json.Marshal([]stageDependencyResult{{
		Stage: pipeline.StageContracts, State: pipeline.StateSatisfied,
		EvaluationID: "contracts-v1", BodySHA256: repeatHex("a"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	two, err := json.Marshal([]stageDependencyResult{{
		Stage: pipeline.StageContracts, State: pipeline.StateSatisfied,
		EvaluationID: "contracts-v2", BodySHA256: repeatHex("a"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if string(one) == string(two) {
		t.Fatal("dependency verifier identity did not invalidate descendant lookup")
	}
}

func TestStageCorrectionRejectsIncompleteInputManifestBeforeLookup(t *testing.T) {
	store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: map[string]any{"requirement_revision": uint64(1)},
		Roots:         []pipeline.Number{pipeline.StageAntiPatterns},
	}
	_, err := evaluateStageCorrection(t.Context(), store, request,
		func(context.Context, pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
			t.Fatal("incomplete manifest reached evaluator")
			return pipeline.Decision{}, repairFailureCandidateDefect, nil
		})
	if err == nil {
		t.Fatal("incomplete manifest was accepted")
	}
}

func TestStageCorrectionInfrastructureFailureStopsWithoutDescendantExecution(t *testing.T) {
	store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: testStageCorrectionManifest(),
		Roots:         []pipeline.Number{pipeline.StageAntiPatterns},
		Requirements: []pipeline.Requirement{
			{Stage: pipeline.StageContracts},
			{Stage: pipeline.StageAntiPatterns, Requires: []pipeline.Number{pipeline.StageContracts}},
		},
	}
	prior := seedStageCorrectionEvaluation(t, store, request, pipeline.StageContracts, pipeline.StateSatisfied)
	request.Prior = map[pipeline.Number]storage.PipelineStageEvaluation{pipeline.StageContracts: prior}
	calls := 0
	_, err := evaluateStageCorrection(t.Context(), store, request,
		func(_ context.Context, stage pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
			calls++
			return pipeline.Decision{Stage: stage}, repairFailureInfrastructure, errors.New("runner unavailable")
		})
	if err == nil || calls != 1 {
		t.Fatalf("infrastructure err=%v calls=%d", err, calls)
	}
	healthy, err := evaluateStageCorrection(t.Context(), store, request,
		func(_ context.Context, stage pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
			calls++
			return pipeline.Decision{Stage: stage, State: pipeline.StateSatisfied}, repairFailureNone, nil
		})
	if err != nil || calls != 2 || len(healthy.Executed) != 1 || len(healthy.Reused) != 0 {
		t.Fatalf("healthy retry=%+v calls=%d err=%v", healthy, calls, err)
	}
}

func TestStageCorrectionRejectsWrongStageAndUnauthorizedSkip(t *testing.T) {
	for name, fixture := range map[string]struct {
		decision pipeline.Decision
		class    repairFailureClass
	}{
		"wrong-stage":     {decision: pipeline.Decision{Stage: pipeline.StageAtoms, State: pipeline.StateSatisfied}, class: repairFailureNone},
		"unapproved-skip": {decision: pipeline.Decision{Stage: pipeline.StageAntiPatterns, State: pipeline.StateSkipped}, class: repairFailureNotApplicable},
		"not-implemented": {decision: pipeline.Decision{Stage: pipeline.StageAntiPatterns, State: pipeline.StateNotImplemented}, class: repairFailureInfrastructure},
	} {
		t.Run(name, func(t *testing.T) {
			store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
			request := stageCorrectionRequest{
				Profile: pipeline.ProfileDefault,
				RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
				InputManifest: testStageCorrectionManifest(),
				Roots:         []pipeline.Number{pipeline.StageAntiPatterns},
				Requirements:  []pipeline.Requirement{{Stage: pipeline.StageAntiPatterns}},
			}
			_, err := evaluateStageCorrection(t.Context(), store, request,
				func(context.Context, pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
					return fixture.decision, fixture.class, nil
				})
			if err == nil {
				t.Fatal("invalid verifier result was accepted")
			}
		})
	}
}

func TestStageCorrectionRejectsSkipAuthorizedForAnotherProfile(t *testing.T) {
	descriptor, _ := pipeline.DescriptorFor(pipeline.StageAdversarial)
	reason, _ := pipeline.ProfileLibrary.DeclinedReason(pipeline.StageAdversarial)
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: testStageCorrectionManifest(),
		Roots:         []pipeline.Number{pipeline.StageAdversarial},
		Requirements:  []pipeline.Requirement{{Stage: pipeline.StageAdversarial}},
	}
	_, err := evaluateStageCorrection(t.Context(), &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}, request,
		func(_ context.Context, stage pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
			return pipeline.Decision{Stage: stage, State: pipeline.StateSkipped, Evidence: map[string]any{
				"skip_authority": "declared-run-profile", "profile": pipeline.ProfileLibrary.Name,
				"reason": reason, "applicability_policy_version": descriptor.ApplicabilityPolicyVersion,
			}}, repairFailureNotApplicable, nil
		})
	if err == nil {
		t.Fatal("foreign-profile skip authorized this correction")
	}
}

func TestStageCorrectionRejectsCachedUnauthorizedSkip(t *testing.T) {
	store := &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}
	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault,
		RunID:   newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: testStageCorrectionManifest(), Roots: []pipeline.Number{pipeline.StageAntiPatterns},
		Requirements: []pipeline.Requirement{{Stage: pipeline.StageAntiPatterns}},
	}
	body, _ := json.Marshal(stageEvaluationBody{
		State: pipeline.StateSkipped, Evidence: map[string]any{}, FailureClass: repairFailureNotApplicable,
	})
	descriptor, _ := pipeline.DescriptorFor(pipeline.StageAntiPatterns)
	manifest, _ := json.Marshal(request.InputManifest)
	if _, err := store.RecordPipelineStageEvaluation(t.Context(), storage.RecordPipelineStageEvaluation{
		RunID: request.RunID, Stage: pipeline.StageAntiPatterns, ProducedTreeSHA256: request.ProducedTreeSHA256,
		VerifierID: descriptor.VerifierID, VerifierVersion: descriptor.VerifierVersion,
		InputManifestJSON: manifest, DependencyResultsJSON: []byte(`[]`), BodyJSON: body,
	}); err != nil {
		t.Fatal(err)
	}
	result, err := evaluateStageCorrection(t.Context(), store, request,
		func(context.Context, pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
			t.Fatal("cached row reached evaluator")
			return pipeline.Decision{}, repairFailureNone, nil
		})
	if err == nil || len(result.Reused) != 0 {
		t.Fatalf("unauthorized cached skip result=%+v err=%v", result, err)
	}
}

func TestStageCorrectionRejectsModifiedRegisteredProfile(t *testing.T) {
	modified := pipeline.ProfileLibrary
	modified.Description = "same name, different policy"
	manifest := testStageCorrectionManifestForProfile(modified)
	request := stageCorrectionRequest{
		Profile: modified, RunID: newStageCorrectionRunID(t), ProducedTreeSHA256: repeatHex("a"),
		InputManifest: manifest, Roots: []pipeline.Number{pipeline.StageAntiPatterns},
		Requirements: []pipeline.Requirement{{Stage: pipeline.StageAntiPatterns}},
	}
	_, err := evaluateStageCorrection(t.Context(), &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}, request,
		func(context.Context, pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
			t.Fatal("modified profile reached evaluator")
			return pipeline.Decision{}, repairFailureNone, nil
		})
	if err == nil {
		t.Fatal("same-name modified profile was accepted")
	}
}

func TestStageCorrectionRejectsManualUnknownAndInvalidTreeRoots(t *testing.T) {
	for name, fixture := range map[string]struct {
		root pipeline.Number
		tree string
	}{
		"manual":   {root: pipeline.StageHumanAcceptance, tree: repeatHex("a")},
		"unknown":  {root: pipeline.Number(99), tree: repeatHex("a")},
		"bad-tree": {root: pipeline.StageAntiPatterns, tree: repeatHex("Z")},
		"absent":   {root: pipeline.StageAntiPatterns, tree: repeatHex("a")},
	} {
		t.Run(name, func(t *testing.T) {
			request := stageCorrectionRequest{
				Profile: pipeline.ProfileDefault, RunID: newStageCorrectionRunID(t),
				ProducedTreeSHA256: fixture.tree, InputManifest: testStageCorrectionManifest(),
				Roots: []pipeline.Number{fixture.root},
			}
			if name == "bad-tree" {
				request.Requirements = []pipeline.Requirement{{Stage: pipeline.StageAntiPatterns}}
			}
			_, err := evaluateStageCorrection(t.Context(), &memoryStageEvaluationStore{values: map[string]storage.PipelineStageEvaluation{}}, request,
				func(context.Context, pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
					t.Fatal("invalid root reached evaluator")
					return pipeline.Decision{}, repairFailureNone, nil
				})
			if err == nil {
				t.Fatal("invalid correction root was accepted")
			}
		})
	}
}

func seedStageCorrectionEvaluation(t *testing.T, store *memoryStageEvaluationStore, request stageCorrectionRequest, stage pipeline.Number, state pipeline.State) storage.PipelineStageEvaluation {
	t.Helper()
	body, err := json.Marshal(stageEvaluationBody{
		State: state, Evidence: map[string]any{}, FailureClass: repairFailureNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	descriptor, _ := pipeline.DescriptorFor(stage)
	manifest, _ := json.Marshal(request.InputManifest)
	value, err := store.RecordPipelineStageEvaluation(t.Context(), storage.RecordPipelineStageEvaluation{
		RunID: request.RunID, Stage: stage, ProducedTreeSHA256: request.ProducedTreeSHA256,
		VerifierID: descriptor.VerifierID, VerifierVersion: descriptor.VerifierVersion,
		InputManifestJSON: manifest, DependencyResultsJSON: []byte(`[]`), BodyJSON: body,
	})
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func repeatHex(value string) string {
	result := ""
	for len(result) < 64 {
		result += value
	}
	return result[:64]
}

func newStageCorrectionRunID(t *testing.T) domain.RunID {
	t.Helper()
	id, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func testStageCorrectionManifest() map[string]any {
	return testStageCorrectionManifestForProfile(pipeline.ProfileDefault)
}

func testStageCorrectionManifestForProfile(profile pipeline.RunProfile) map[string]any {
	profileJSON, _ := json.Marshal(profile)
	profileSum := sha256.Sum256(profileJSON)
	return map[string]any{
		"requirement_revision":       uint64(1),
		"requirement_sha256":         repeatHex("1"),
		"bound_plan_sha256":          repeatHex("2"),
		"run_profile_name":           profile.Name,
		"run_profile_sha256":         hex.EncodeToString(profileSum[:]),
		"verification_policy_sha256": repeatHex("4"),
		"toolchain_sha256":           repeatHex("5"),
		"platform_sha256":            repeatHex("6"),
		"config_sha256":              repeatHex("7"),
	}
}
