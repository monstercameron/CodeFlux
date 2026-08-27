package coordinator

import (
	"strings"
	"testing"
)

// PIPE-163l, Round 4's stages. Stages 46, 59 and 60 all answer the same
// question — does this run have a secret — and answered it three different
// ways: 46 from a derivation with no secret path, 59 from 46's declaration,
// and 60 from a hard-coded scenario list that assumed one. These pin the
// single source, and record the gap that remains behind it.

// TestPIPE163c_ThreeStagesReadOneSecretDeclaration is the agreement that was
// missing when a calculator shipped a credential-redaction path.
//
// The three stages may legitimately do different things with the fact — 46
// records it, 59 decides whether a leak check has a population, 60 decides
// whether to probe — but they must not disagree about what the fact IS. A
// probe asserting a "declared secret" while the declaration it names is empty
// is not a stricter check; it is a different program being verified.
func TestPIPE163c_ThreeStagesReadOneSecretDeclaration(t *testing.T) {
	worktree := calculatorFixture(t)
	threat, derived := deriveProcessBoundaryThreatModel(worktree)
	if !derived {
		t.Fatal("the fixture is meant to derive a model")
	}
	declaresSecret := len(threat.Secrets) > 0

	model := checkThreatModel(threat, derived)
	// secret_examined since PIPE-164d: the subject is named, and the
	// derivation rides beside it as secret_derivation rather than as prose.
	counted, present := model.Evidence["secret_examined"].(int)
	if !present {
		t.Fatalf("stage 46 records no secret count: %+v", model.Evidence)
	}
	if (counted > 0) != declaresSecret {
		t.Errorf("stage 46 reports %d secret(s) from a declaration holding %d",
			counted, len(threat.Secrets))
	}

	verification := securityVerificationStageOutcome(threat, derived)
	if declaresSecret == verification.Skipped {
		t.Errorf("stage 59 skipped=%t for a model declaring %d secret(s): the "+
			"leak check population and the declaration disagree",
			verification.Skipped, len(threat.Secrets))
	}

	probedForASecret := false
	for _, scenario := range observabilityScenariosFor(threat, derived) {
		if scenario.secret {
			probedForASecret = true
		}
	}
	if probedForASecret != declaresSecret {
		t.Errorf("stage 60 probes for a secret=%t while the declaration all "+
			"three read holds %d: the probe is verifying a program the "+
			"threat model does not describe", probedForASecret,
			len(threat.Secrets))
	}
}

// TestPIPE163c_TheSecretDerivationGapIsRecordedRatherThanPapered keeps the
// agreement above from being read as a solved problem.
//
// All three stages now agree that this run declares no secret. What none of
// them can do is establish that the run HAS no secret: nothing derives
// secrets from a requirement or from source at all, so every agreement here
// rests on an absence. That is the authoritative-interface gap (151ax), and
// the honest form of it is evidence saying so at the stage that owns the
// declaration — not a probe quietly assuming one, and not a skip crediting a
// scan that never ran.
func TestPIPE163c_TheSecretDerivationGapIsRecordedRatherThanPapered(t *testing.T) {
	worktree := calculatorFixture(t)
	threat, derived := deriveProcessBoundaryThreatModel(worktree)

	model := checkThreatModel(threat, derived)
	provenance, recorded := model.Evidence["secret_derivation"].(string)
	if !recorded || !strings.Contains(provenance, "not-derived") {
		t.Errorf("stage 46 does not record that its secret count is the "+
			"absence of a deriver: %+v", model.Evidence)
	}

	verification := securityVerificationStageOutcome(threat, derived)
	established, _ := verification.Evidence["established_by"].(string)
	if !strings.Contains(established, "derives no secret") {
		t.Errorf("stage 59 does not name the real basis of its empty "+
			"population: %q", established)
	}
}

// TestPIPE163c_TheProbeStagesShareOneChannelBlindRule pins the rule stage 60
// already had and stage 31 was missing.
//
// Both stages feed a program input on channels it may never read, and both
// then say something about what came back. Stage 60 clears the channel a
// program does not consume before requiring its diagnostic to echo the input
// (DL-20260824-024 item 6); stage 31 asserted that an output line was
// injected by an input on a channel it never checked. One rule, both places:
// a probe may only blame a channel the program actually consumed.
func TestPIPE163c_TheProbeStagesShareOneChannelBlindRule(t *testing.T) {
	hostile := hostileRun{
		name:                  "structured-text line break",
		stdin:                 "[{\"name\":\"safe\"}]\n",
		forbiddenLinePrefixes: []string{"CODEFLUX_INJECTED_LINE"},
	}
	output := "CODEFLUX_INJECTED_LINE 1\n"

	blind := outputGrammarFindings("report", hostile, output, false)
	consuming := outputGrammarFindings("report", hostile, output, true)
	if len(blind) != 0 {
		t.Errorf("stage 31 blames a channel the program never read: %v", blind)
	}
	if len(consuming) == 0 {
		t.Error("stage 31 stopped reporting an injection on a program that " +
			"does read the channel, which is the case the probe is for")
	}

	// Stage 60's half of the same rule: a scenario whose channel the program
	// does not read is classified as having supplied nothing there, so the
	// echo requirement cannot fire for input that never arrived.
	scenario := observabilityScenario{
		name:      "unparseable structured input",
		stdin:     "{not valid json\n",
		arguments: nil,
	}
	blindScenario := scenario
	blindScenario.stdin = ""
	result := verificationCommandResult{
		Combined: "invalid operand", Succeeded: false, ExitCode: 1,
	}
	if outcome := classifyObservabilityResult(
		"calc", blindScenario, result, nil,
	); len(outcome.findings) != 0 {
		t.Errorf("stage 60 required an echo of input the program never "+
			"read: %v", outcome.findings)
	}
}
