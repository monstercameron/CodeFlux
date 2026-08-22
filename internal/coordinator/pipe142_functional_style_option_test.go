package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE142_TheRecordedDecisionExistsBesideTheCodeItGoverns confirms the
// spike's decision was actually written down where a later reader will find
// it -- internal/pipeline/settings.go, on the Code style postures const
// block that declares StyleNeutral and StyleFunctional, the setting that
// actually chooses whether a run's prompt includes FunctionalStyleDirective
// (internal/coordinator/agent_execution.go) -- rather than only in a ticket
// or a chat transcript nothing here can verify against. It is recorded in
// settings.go rather than beside FunctionalStyleDirective's own declaration
// because agent_execution.go is reserved for other in-flight work in this
// worktree; settings.go is the file that actually decides "default or
// option" at the type level, so it is the closer of the two available
// homes. The precedent is PIPE-125's own recorded-decision test on
// ProfileNonGoRepository (internal/pipeline/profiles.go) and PIPE-148k's on
// MemoryEfficacyReading (internal/storage/memory_efficacy.go): both put the
// decision beside the declaration, not in prose the build cannot see.
func TestPIPE142_TheRecordedDecisionExistsBesideTheCodeItGoverns(t *testing.T) {
	source := readRepositorySourceFile(t, "internal", "pipeline", "settings.go")
	for _, marker := range []string{
		"PIPE-142",
		"OPTION, NOT DEFAULT",
		"FunctionalStyleDirective",
		"checkAtoms",
		"atomsAndMolecules",
		"StageAtoms",
	} {
		if !strings.Contains(source, marker) {
			t.Errorf("settings.go does not contain %q; the PIPE-142 "+
				"decision is not recorded beside the code it governs", marker)
		}
	}
}

// TestPIPE142_DefaultSettingsChooseNeutralNotFunctional is the settings-layer
// half of the decision: a project that names no style gets
// pipeline.StyleNeutral, not pipeline.StyleFunctional. If this ever flips,
// the recorded PIPE-142 decision above it has been reversed and its doc
// comment must be revisited along with it.
func TestPIPE142_DefaultSettingsChooseNeutralNotFunctional(t *testing.T) {
	settings := pipeline.DefaultSettings()
	if settings.CodeStyle != pipeline.StyleNeutral {
		t.Fatalf("DefaultSettings().CodeStyle = %q, want %q (functional is an "+
			"option, not the default)", settings.CodeStyle, pipeline.StyleNeutral)
	}
}

// TestPIPE142_StyleDirectiveIsInjectedOnlyWhenFunctionalIsChosen proves
// FunctionalStyleDirective is advisory prose gated purely by a project's own
// setting, not something every run receives regardless of what it asked for.
// Neutral settings must never see the functional directive's text, and only
// StyleFunctional pulls it in.
func TestPIPE142_StyleDirectiveIsInjectedOnlyWhenFunctionalIsChosen(t *testing.T) {
	marker := "Write in a functional style."

	neutral := styleDirectiveFor(pipeline.StyleNeutral)
	if strings.Contains(neutral, marker) {
		t.Errorf("styleDirectiveFor(StyleNeutral) contains the functional "+
			"directive: %q", neutral)
	}

	functional := styleDirectiveFor(pipeline.StyleFunctional)
	if !strings.Contains(functional, marker) {
		t.Errorf("styleDirectiveFor(StyleFunctional) does not contain the "+
			"functional directive: %q", functional)
	}
}

// TestPIPE142_AnImpureUndeclaredAtomStillPassesTheAtomsGate is the gate-level
// proof behind the PIPE-142 decision: code that is not written in a
// functional style at all -- an atom with no //codeflux:atom contract that
// reaches outside its own arguments, exactly what FunctionalStyleDirective
// asks a project NOT to write -- is not refused by checkAtoms. Nothing here
// declared purity for the gate to hold this atom to, so checkAtoms judges it
// on structure alone (atomsAndMolecules: it calls nothing else, so it is an
// atom) and reports held. This is the same boundary
// TestPIPE138_AnUndeclaredImpureAtomIsNotJudged already proves for PIPE-138;
// this copy exists so the PIPE-142 decision has its own anchored evidence
// rather than only citing another ticket's test by name.
func TestPIPE142_AnImpureUndeclaredAtomStillPassesTheAtomsGate(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/pipe142\n\ngo 1.26.0\n",
		"lib.go": "package lib\n\nimport \"os\"\n\n" +
			"// WriteMarker writes an imperative side effect and names no\n" +
			"// //codeflux:atom contract at all: no style, functional or\n" +
			"// otherwise, is declared for it.\n" +
			"func WriteMarker() error {\n" +
			"\treturn os.WriteFile(\"marker\", nil, 0o600)\n}\n",
	})

	outcome := checkAtoms(worktree, newProducedFunctionCache(worktree))
	if !outcome.Held {
		t.Fatalf("an impure atom that never declared a style or a contract "+
			"was refused; the atoms gate is documented as narrower than a "+
			"functional-style mandate: %+v", outcome)
	}
}

// readRepositorySourceFile reads a file addressed by its path segments below
// the repository root, resolved the same way
// engine_produces_program_test.go's repositoryRootForTest resolves that
// root, so the read does not depend on the process's working directory.
func readRepositorySourceFile(t *testing.T, segments ...string) string {
	t.Helper()
	root := repositoryRootForTest(t)
	if root == "" {
		t.Fatal("could not locate repository root (no go.mod found upward from cwd)")
	}
	path := filepath.Join(append([]string{root}, segments...)...)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(content)
}
