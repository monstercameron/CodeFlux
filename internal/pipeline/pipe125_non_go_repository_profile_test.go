package pipeline

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// PIPE-125 SPIKE: recording StateFailed (or StateNotImplemented) for every
// stage of a repository this product has no Go-first mapping for
// misattributes a scope decision — "this repository is out of the declared
// prototype boundary" — as a defect in the run. The decision this spike
// records, in internal/pipeline/profiles.go beside ProfileNonGoRepository
// itself, is to carry that scope decision the same way PIPE-046 already
// carries every other one: as a declared RunProfile whose Declines cover
// every stage the flow currently has, so ClassifyDeclineForProfile reports
// DeclineByProfile — the "decision, not an excuse" class docs/plan.md §33
// names — rather than DeclineUnimplemented for a repository the profile was
// never going to be able to satisfy.
//
// These tests exercise the profile's public API only (RunProfile,
// ApplicableStages, DeclinedReason, ClassifyDeclineForProfile, Profiles,
// ProfileFor, ValidateProfiles) — the three production call sites that would
// select this profile for a real run and feed it into the scheduler and the
// skip audit are PIPE-046a's scope, under active edit by another session,
// and are deliberately not touched here.

// TestPIPE125_NonGoRepositoryProfileIsShippedAndValid proves the profile
// this spike decided on is registered where ProfileFor and ValidateProfiles
// already look, the same as every other shipped profile.
func TestPIPE125_NonGoRepositoryProfileIsShippedAndValid(t *testing.T) {
	if findings := ValidateProfiles(); len(findings) > 0 {
		t.Fatalf("the shipped Profiles table has findings once "+
			"ProfileNonGoRepository is added:\n  %s", strings.Join(findings, "\n  "))
	}
	found, ok := ProfileFor("non-go-repository")
	if !ok {
		t.Fatal("ProfileFor cannot find the non-go-repository profile")
	}
	if found.Name != ProfileNonGoRepository.Name {
		t.Fatalf("ProfileFor(%q) returned a different profile: %+v",
			"non-go-repository", found)
	}
}

// TestPIPE125_NonGoRepositoryProfileDeclinesEveryStage is the ticket's own
// requirement, checked directly: "not-implemented by declared profile ...
// for every stage." Every stage Flow declares today must appear in the
// profile's Declines, and none may survive into ApplicableStages.
func TestPIPE125_NonGoRepositoryProfileDeclinesEveryStage(t *testing.T) {
	if applicable := ProfileNonGoRepository.ApplicableStages(); len(applicable) != 0 {
		t.Fatalf("ProfileNonGoRepository's applicable-stage set is not empty: %v", applicable)
	}
	if got, want := len(ProfileNonGoRepository.Declines), len(Flow); got != want {
		t.Fatalf("ProfileNonGoRepository declines %d stage(s), want all %d the flow declares",
			got, want)
	}
	for _, stage := range Flow {
		reason, declined := ProfileNonGoRepository.DeclinedReason(stage.Number)
		if !declined {
			t.Errorf("stage %d (%s) is not declined by ProfileNonGoRepository",
				stage.Number, stage.Name)
			continue
		}
		if reason == "" {
			t.Errorf("stage %d (%s) is declined with no reason", stage.Number, stage.Name)
		}
	}
}

// TestPIPE125_TheDeclinedReasonNamesTheScopeDecision proves the recorded
// reason is not a generic placeholder: it names the actual scope decision
// (the Go-first prototype boundary and the ticket that would narrow it),
// which is what lets a reader of a declined row understand why without
// reopening this file.
func TestPIPE125_TheDeclinedReasonNamesTheScopeDecision(t *testing.T) {
	reason, declined := ProfileNonGoRepository.DeclinedReason(StageAtoms)
	if !declined {
		t.Fatal("StageAtoms is not declined by ProfileNonGoRepository")
	}
	for _, marker := range []string{"Go-first", "PIPE-122"} {
		if !strings.Contains(reason, marker) {
			t.Errorf("the declined reason does not name the scope decision (missing %q): %q",
				marker, reason)
		}
	}
}

// TestPIPE125_EveryStageClassifiesAsDeclinedByProfileRegardlessOfRecordedState
// is the direct answer to "recording failed for every stage misattributes a
// scope decision as a defect." Before PIPE-046a wires profile selection into
// the scheduler, a non-Go repository run still reaches every check and still
// records whatever State that check happens to produce today — typically
// StateFailed (the Go toolchain finding nothing to build) or
// StateNotImplemented. What this profile changes is how that recorded state
// classifies: DeclineByProfile, the "decision" class, rather than
// DeclineUnimplemented or a bare failure, for every stage and regardless of
// which of those two states was actually recorded.
func TestPIPE125_EveryStageClassifiesAsDeclinedByProfileRegardlessOfRecordedState(t *testing.T) {
	states := []State{StateFailed, StateNotImplemented, StateSkipped, StateBlocked}
	for _, stage := range Flow {
		for _, state := range states {
			class, reason := ClassifyDeclineForProfile(stage.Name, state, ProfileNonGoRepository)
			if class != DeclineByProfile {
				t.Errorf("stage %d (%s) state %q classified %q under "+
					"ProfileNonGoRepository, want %q",
					stage.Number, stage.Name, state, class, DeclineByProfile)
			}
			if reason == "" {
				t.Errorf("stage %d (%s) state %q classified with no reason",
					stage.Number, stage.Name, state)
			}
		}
	}
}

// TestPIPE125_WithoutTheProfileTheSameFailureReadsAsAnUnattributedDefect is
// the contrast that makes the decision legible: the same (stage, state) pair
// this test just proved reads as DeclineByProfile under
// ProfileNonGoRepository reads as an ordinary, undecided gap under
// ProfileDefault — which is the misattribution PIPE-125 exists to stop.
func TestPIPE125_WithoutTheProfileTheSameFailureReadsAsAnUnattributedDefect(t *testing.T) {
	class, _ := ClassifyDeclineForProfile(stageName(t, StageAtoms), StateNotImplemented, ProfileDefault)
	if class == DeclineByProfile {
		t.Fatalf("ProfileDefault reported a profile decline; it declines nothing "+
			"by construction: %q", class)
	}
}

// TestPIPE125_TheRecordedDecisionExistsBesideTheCodeItGoverns confirms the
// spike's decision was actually written down where a later reader will find
// it -- internal/pipeline/profiles.go, beside ProfileNonGoRepository itself
// -- rather than only in a ticket or a chat transcript nothing here can
// verify against.
func TestPIPE125_TheRecordedDecisionExistsBesideTheCodeItGoverns(t *testing.T) {
	source := readOwnPackageFile(t, "profiles.go")
	for _, marker := range []string{
		"PIPE-125",
		"ProfileNonGoRepository",
		"Go-first",
		"PIPE-122",
		"declineEveryFlowStage",
	} {
		if !strings.Contains(source, marker) {
			t.Errorf("profiles.go does not contain %q; the PIPE-125 decision is "+
				"not recorded beside the code it governs", marker)
		}
	}
}

// readOwnPackageFile reads a file from this test's own package directory,
// resolved from the test source location the same way
// internal/retrieval/vector_database_absence_test.go's
// repositoryRootForTest resolves the repository root, so the read does not
// depend on the process's working directory.
func readOwnPackageFile(t *testing.T, name string) string {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	content, err := os.ReadFile(filepath.Join(filepath.Dir(currentFile), name))
	if err != nil {
		t.Fatalf("reading %s: %v", name, err)
	}
	return string(content)
}
