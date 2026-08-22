package coordinator

import (
	"context"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// TestPIPE046a_ExamineStructureConsultsTheDeclaredProfileWhenRoutingIsEnabled
// drives the ACTUAL production call site -- AgentExecution.examineStructure,
// the zero-profile-argument method agent_execution.go's Run calls at its own
// examineStructure(ctx, ledger, scope, compiles, verified) call -- through
// the real scheduler, and is what closes PIPE-046a's "zero production call
// sites" gap for this file. Before this change, examineStructure always
// called examineStructureWithCorrection with pipeline.ProfileDefault
// hard-coded, so no run could ever decline a stage in advance no matter what
// its requirement was. declaredRunProfileFor (pipe046a_declared_profile.go)
// is what examineStructure now resolves its profile through.
//
// The discriminating case is the same one
// TestPIPE046a_ALibraryProfileDeclinesPlatformMatrixThroughTheRealScheduler
// already proved for examineStructureWithProfile directly: platform-matrix.
// Here it is proved for examineStructure itself, under two conditions that
// differ only in whether planningFastPathRoutingEnabled's environment
// variable is set -- declaredRunProfileFor's own gate:
//
//   - unset (the default): examineStructure must behave exactly as it always
//     has, regardless of the requirement -- pipeline.ProfileDefault,
//     platform-matrix actually checked by checkPlatformMatrix. A run that
//     never opted in must see zero behavior change from PIPE-046a landing.
//   - set, with a requirement selectPlanningProfile classifies as a trivial
//     surface: the SAME method, same scope.requirement aside from the env
//     var, must decline platform-matrix in advance instead, with a detail
//     naming the declared profile and reason rather than a real check
//     outcome.
func TestPIPE046a_ExamineStructureConsultsTheDeclaredProfileWhenRoutingIsEnabled(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": "package main\n\nfunc main() {}\n",
	})
	// One surface (mentions standard output), no acceptance example, far
	// under the byte bound -- inside all three of selectPlanningProfile's
	// trivial bounds, so it selects pipeline.ProfileTrivialSurface once
	// routing is enabled.
	const trivialRequirement = "Create a CLI that prints a greeting to standard output."

	runUnder := func(t *testing.T, enableRouting bool) []storage.PipelineStageRecord {
		t.Helper()
		if enableRouting {
			t.Setenv(planningFastPathRoutingEnvironment, "1")
		}
		repositories, taskID := createPipelineStageGRPCFixture(t)
		execution := &AgentExecution{
			repositories: repositories,
			settings:     pipeline.DefaultSettings(),
		}
		ctx := context.Background()
		ledger := newPipelineLedger(ctx, repositories, taskID, domain.RunID{})
		scope := agentScope{taskID: taskID, worktree: worktree, requirement: trivialRequirement}

		// The exact production call: no profile argument, exactly what
		// agent_execution.go's Run invokes.
		execution.examineStructure(ctx, ledger, scope, true, false)

		records, err := repositories.ListPipelineStages(ctx, taskID, ledger.currentAttempt())
		if err != nil {
			t.Fatalf("read back the recorded ledger: %v", err)
		}
		return records
	}

	byStage := func(records []storage.PipelineStageRecord, stage pipeline.Number) (storage.PipelineStageRecord, bool) {
		for _, record := range records {
			if record.Stage == stage {
				return record, true
			}
		}
		return storage.PipelineStageRecord{}, false
	}

	withoutRouting := runUnder(t, false)
	withRouting := runUnder(t, true)

	plainPlatform, ok := byStage(withoutRouting, pipeline.StagePlatformMatrix)
	if !ok {
		t.Fatalf("with routing disabled, examineStructure recorded no platform-matrix row: %+v", withoutRouting)
	}
	if plainPlatform.State == pipeline.StateSkipped &&
		strings.Contains(plainPlatform.DetailRedacted, "declined in advance by run profile") {
		t.Fatalf("with CODEFLUX_PLANNING_FAST_PATH unset, examineStructure declined "+
			"platform-matrix by profile; declaredRunProfileFor must resolve to "+
			"pipeline.ProfileDefault (which declines nothing) when routing is off: %+v",
			plainPlatform)
	}

	routedPlatform, ok := byStage(withRouting, pipeline.StagePlatformMatrix)
	if !ok {
		t.Fatalf("with routing enabled, examineStructure recorded no platform-matrix row at all: %+v", withRouting)
	}
	if routedPlatform.State != pipeline.StateSkipped {
		t.Fatalf("with CODEFLUX_PLANNING_FAST_PATH set and a trivial-surface requirement, "+
			"platform-matrix state = %q, want %q (declined by the trivial-surface profile)",
			routedPlatform.State, pipeline.StateSkipped)
	}
	if !strings.Contains(routedPlatform.DetailRedacted, "declined in advance by run profile") ||
		!strings.Contains(routedPlatform.DetailRedacted, pipeline.ProfileTrivialSurface.Name) {
		t.Fatalf("routed platform-matrix detail = %q, want it to name the declared "+
			"profile %q and record an in-advance decline", routedPlatform.DetailRedacted,
			pipeline.ProfileTrivialSurface.Name)
	}

	// The two runs must actually differ -- otherwise the toggle changed
	// nothing and this test could pass against the pre-PIPE-046a code too.
	if plainPlatform.State == routedPlatform.State &&
		plainPlatform.DetailRedacted == routedPlatform.DetailRedacted {
		t.Fatalf("platform-matrix recorded identically with routing on and off: %+v", plainPlatform)
	}
}

// TestPIPE046a_DeclaredRunProfileForIsInertWithoutRouting is the direct,
// scheduler-free companion: declaredRunProfileFor itself must resolve to
// exactly pipeline.ProfileDefault whenever planningFastPathRoutingEnabled's
// toggle is unset, for any requirement, including one selectPlanningProfile
// would otherwise fast-path.
func TestPIPE046a_DeclaredRunProfileForIsInertWithoutRouting(t *testing.T) {
	scope := agentScope{requirement: "Create a CLI that prints a greeting to standard output."}
	got := declaredRunProfileFor(scope)
	if got.Name != pipeline.ProfileDefault.Name || len(got.Declines) != 0 {
		t.Fatalf("declaredRunProfileFor with routing disabled = %+v, want pipeline.ProfileDefault", got)
	}
}

// TestPIPE046a_DeclaredRunProfileForSelectsTheTrivialSurfaceProfileWhenRouted
// proves declaredRunProfileFor, with routing enabled, actually reproduces
// selectPlanningProfile's own decision for a requirement inside the trivial
// bounds, rather than always returning ProfileDefault or a hard-coded
// non-default profile regardless of the requirement.
func TestPIPE046a_DeclaredRunProfileForSelectsTheTrivialSurfaceProfileWhenRouted(t *testing.T) {
	t.Setenv(planningFastPathRoutingEnvironment, "1")

	trivial := agentScope{requirement: "Create a CLI that prints a greeting to standard output."}
	got := declaredRunProfileFor(trivial)
	if got.Name != pipeline.ProfileTrivialSurface.Name {
		t.Fatalf("declaredRunProfileFor(trivial requirement) = %q, want %q",
			got.Name, pipeline.ProfileTrivialSurface.Name)
	}

	// A requirement with two independent surfaces takes the full cascade
	// under selectPlanningProfile, so declaredRunProfileFor must still
	// resolve to ProfileDefault for it even with routing enabled -- the
	// toggle only stops the selection from being IGNORED, it does not force
	// every requirement onto the trivial profile.
	multiSurface := agentScope{requirement: "Implement POST /signup and GET /me."}
	got = declaredRunProfileFor(multiSurface)
	if got.Name != pipeline.ProfileDefault.Name {
		t.Fatalf("declaredRunProfileFor(multi-surface requirement) = %q, want %q",
			got.Name, pipeline.ProfileDefault.Name)
	}
}
