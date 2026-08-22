package pipelineledger

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

// TestPIPE046a_LedgerCardConsultsPropsProfileThroughTheRealComponent drives
// LedgerCard itself -- the real, mounted component, not ComputeSkipSummary
// called in isolation -- and proves it now consults Props.Profile
// (PIPE-046a) rather than always the pipeline.ProfileDefault ComputeSkipSummary
// hard-codes.
//
// It renders the SAME rows twice, changing only Props.Profile, mirroring the
// discrimination TestPIPE046a_ALibraryProfileDeclinesPlatformMatrixThroughTheRealScheduler
// uses server-side: a test that only ever left Profile unset would pass
// whether or not LedgerCard's ComputeSkipSummary call was ever switched to
// ComputeSkipSummaryWithProfile, because Profile's zero value classifies
// identically to pipeline.ProfileDefault. Comparing the unset and the
// pipeline.ProfileLibrary renders is what actually exercises the wiring.
func TestPIPE046a_LedgerCardConsultsPropsProfileThroughTheRealComponent(t *testing.T) {
	rows := rowsFromFlow(t)
	rows = setState(rows, pipeline.StageAdversarial, pipeline.StateNotImplemented)

	withoutProfile := render(t, ui.CreateElement(LedgerCard, Props{
		State: Ready, Attempt: 1, Rows: rows,
	}))
	if strings.Contains(withoutProfile, `data-classification="declined-by-profile"`) {
		t.Fatalf("Props left with a zero-valued Profile rendered a profile decline; "+
			"the zero value must classify exactly like pipeline.ProfileDefault\n%s", withoutProfile)
	}
	if !strings.Contains(withoutProfile, "Not implemented") {
		t.Fatalf("without a declared profile, adversarial not-implemented should read "+
			"as unimplemented\n%s", withoutProfile)
	}

	withProfile := render(t, ui.CreateElement(LedgerCard, Props{
		State: Ready, Attempt: 1, Rows: rows, Profile: pipeline.ProfileLibrary,
	}))
	for _, want := range []string{
		`data-classification="declined-by-profile"`,
		"Declined by profile",
		"adversarial",
	} {
		if !strings.Contains(withProfile, want) {
			t.Errorf("markup with Profile: pipeline.ProfileLibrary missing %q\n%s", want, withProfile)
		}
	}

	// The two renders must actually differ, or Props.Profile changed
	// nothing and this test could pass against the pre-PIPE-046a component.
	if withoutProfile == withProfile {
		t.Fatal("rendering with and without Props.Profile produced identical markup")
	}
}
