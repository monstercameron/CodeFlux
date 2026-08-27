package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-163c, the probe family: stage 46 threat-model, stage 59
// security-verification, stage 60 observability, stage 31 adversarial. This
// is the family that shipped invented semantics into a delivered artifact, so
// what these pin is provenance: where a probe got the idea that the run has
// the thing it is probing for.

// calculatorFixture is rung 6's shape — a command that reads its arguments,
// parses numbers, and has nothing whatever to do with credentials. Its
// requirement never mentioned a secret, and neither does its source.
func calculatorFixture(t *testing.T) string {
	t.Helper()
	return testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\n" +
			"import (\n\t\"fmt\"\n\t\"os\"\n\t\"strconv\"\n)\n\n" +
			"// Evaluate sums the operands it is given.\n" +
			"func Evaluate(operands []string) (int, error) {\n" +
			"\ttotal := 0\n" +
			"\tfor _, operand := range operands {\n" +
			"\t\tvalue, err := strconv.Atoi(operand)\n" +
			"\t\tif err != nil {\n" +
			"\t\t\treturn 0, fmt.Errorf(\"invalid integer %q\", operand)\n\t\t}\n" +
			"\t\ttotal += value\n\t}\n" +
			"\treturn total, nil\n}\n\n" +
			"func main() {\n" +
			"\ttotal, err := Evaluate(os.Args[1:])\n" +
			"\tif err != nil {\n" +
			"\t\tfmt.Fprintln(os.Stderr, err)\n\t\tos.Exit(1)\n\t}\n" +
			"\tfmt.Println(total)\n}\n",
	})
}

// TestPIPE163c_NoProbeInventsASecretTheThreatModelNeverDeclared is the
// invented-semantics defect, at its source.
//
// Stage 46 derives the threat model, and its derivation has no secret path at
// all: deriveProcessBoundaryThreatModel populates boundaries and inputs and
// never a Secret, so secret_count is structurally zero for every run there
// has ever been. Stage 59 then skips because no secret is declared. Stage 60
// nonetheless probed every produced command with "a declared secret
// argument" and required the failure to acknowledge a redaction — declared by
// nobody, for a calculator whose requirement never mentioned credentials.
//
// The artifact rung 6 delivered is what that cost: a secret/password/token
// substring redaction path, its own exit code 5, and a TestCredentialToken,
// none of which anything asked for. A probe may only assert a "declared"
// secret when something actually declared one.
func TestPIPE163c_NoProbeInventsASecretTheThreatModelNeverDeclared(t *testing.T) {
	worktree := calculatorFixture(t)

	threat, derived := deriveProcessBoundaryThreatModel(worktree)
	if !derived {
		t.Fatal("a program that reads only its arguments has a derivable model")
	}
	if len(threat.Secrets) != 0 {
		t.Fatalf("the fixture is meant to declare no secret: %+v", threat.Secrets)
	}

	scenarios := observabilityScenariosFor(threat, derived)
	for _, scenario := range scenarios {
		if scenario.secret {
			t.Errorf("stage 60 probes %q against a run whose threat model "+
				"declares no secret, so the finding it can raise names a "+
				"declaration that does not exist", scenario.name)
		}
	}
	if len(scenarios) == 0 {
		t.Error("the scenarios that do not depend on a declaration must " +
			"still run: this stage is not being switched off")
	}
}

// TestPIPE163c_ADeclaredSecretIsStillProbed is the control that keeps the
// applicability rule from becoming a hole. Where a threat model does declare
// a secret, the probe that checks it is named rather than printed is exactly
// the check PIPE-024/PIPE-037 require, and it must still run.
func TestPIPE163c_ADeclaredSecretIsStillProbed(t *testing.T) {
	declared := threatModelDeclaration{
		Secrets: []pipeline.DeclaredSecret{{
			Name:      "api-token",
			Rationale: "the requirement names a credential this program reads",
		}},
	}
	scenarios := observabilityScenariosFor(declared, true)

	found := false
	for _, scenario := range scenarios {
		if scenario.secret {
			found = true
		}
	}
	if !found {
		t.Error("a run whose threat model declares a secret owes the " +
			"named-not-printed probe, and it went missing")
	}
}

// TestPIPE163c_SecurityVerificationDoesNotClaimAScanEstablishedAnEmptySecretSet
// is the misattributed skip.
//
// Stage 59 records a mechanically-established-empty-population skip whose
// established_by reads "the threat model derived from a go/ast scan of the
// produced source". No scan for secrets exists: the derivation cannot produce
// one, so the population is undetermined rather than examined-and-empty. A
// skip that claims a scan established emptiness is the same
// self-reported-success shape as a gate reporting a dimension it never
// measured, and it is what made "no secret exists" read as a finding about
// this program rather than a fact about the deriver.
func TestPIPE163c_SecurityVerificationDoesNotClaimAScanEstablishedAnEmptySecretSet(t *testing.T) {
	worktree := calculatorFixture(t)
	threat, derived := deriveProcessBoundaryThreatModel(worktree)

	outcome := securityVerificationStageOutcome(threat, derived)
	if !outcome.Skipped {
		t.Fatalf("nothing declares a secret, so there is no leak check to "+
			"perform: %+v", outcome)
	}
	established, _ := outcome.Evidence["established_by"].(string)
	if strings.Contains(established, "go/ast scan") &&
		!strings.Contains(established, "derives no secret") {
		t.Errorf("the skip credits a scan that never looked for a secret: %q",
			established)
	}
	if !strings.Contains(outcome.Detail, "derives") &&
		!strings.Contains(outcome.Detail, "underived") {
		t.Errorf("the skip reads as a fact about the program when it is a "+
			"fact about the deriver: %q", outcome.Detail)
	}
}

// TestPIPE163c_TheThreatModelSaysItsSecretSetIsUnderivedRatherThanEmpty is the
// same honesty one stage upstream. secret_count: 0 beside trust_boundary_count
// and untrusted_input_count reads as three derived facts; two of them are, and
// the third is a field nothing ever fills.
func TestPIPE163c_TheThreatModelSaysItsSecretSetIsUnderivedRatherThanEmpty(t *testing.T) {
	worktree := calculatorFixture(t)
	threat, derived := deriveProcessBoundaryThreatModel(worktree)
	if !derived {
		t.Fatal("the fixture is meant to derive")
	}

	outcome := checkThreatModel(threat, derived)
	if !outcome.Held {
		t.Fatalf("a derived model with no secret is an honest model: %+v", outcome)
	}
	provenance, recorded := outcome.Evidence["secret_derivation"].(string)
	if !recorded {
		t.Fatalf("the evidence does not say where the secret count came "+
			"from: %+v", outcome.Evidence)
	}
	if !strings.Contains(provenance, "not-derived") {
		t.Errorf("secret_count reads as a derived zero when nothing derives "+
			"secrets at all: %q", provenance)
	}
}

// TestPIPE163c_AnOutputGrammarFindingNeedsTheChannelItBlames is stage 31's
// invented causality.
//
// The structured-text probes feed JSON records on standard input and then
// assert properties of the output: a line beginning with an injected prefix,
// or more occurrences of a reserved prefix than the grammar allows. Both
// findings are written as causal claims — "an input value injected an output
// record", "input collided with reserved output prefix" — but nothing checks
// that the output line came from the input at all.
//
// A program that never reads standard input cannot have had anything injected
// through it. Its own output, printed from its own logic, was being reported
// as a hostile input's doing. The channel-blind waiver stage 60 already
// applies to its echo requirement is the same rule this needs.
func TestPIPE163c_AnOutputGrammarFindingNeedsTheChannelItBlames(t *testing.T) {
	hostile := hostileRun{
		name:                  "structured-text line break",
		stdin:                 "[{\"name\":\"safe\\nCODEFLUX_INJECTED_LINE\",\"amount\":1}]\n",
		forbiddenLinePrefixes: []string{"CODEFLUX_INJECTED_LINE"},
	}
	// The program printed the forbidden prefix out of its own logic, having
	// never read a byte of the standard input the probe supplied.
	output := "CODEFLUX_INJECTED_LINE 1\n"

	if findings := outputGrammarFindings(
		"report", hostile, output, false,
	); len(findings) != 0 {
		t.Errorf("a program that reads no standard input cannot have had a "+
			"record injected through it, yet the probe blames one: %v",
			findings)
	}
	if findings := outputGrammarFindings(
		"report", hostile, output, true,
	); len(findings) != 1 {
		t.Errorf("a program that does read standard input is exactly what "+
			"this probe is for, and the finding went missing: %v", findings)
	}
}

// TestPIPE163c_AReservedPrefixCollisionIsStillCaughtOnAConsumingProgram keeps
// the second grammar rule live on the programs it was written for.
func TestPIPE163c_AReservedPrefixCollisionIsStillCaughtOnAConsumingProgram(t *testing.T) {
	hostile := hostileRun{
		name:                "structured-text reserved record collision",
		stdin:               "[{\"name\":\"TOTAL\",\"amount\":2}]\n",
		maximumLinePrefixes: map[string]int{"TOTAL ": 1},
	}
	output := "TOTAL 2\nTOTAL 7\n"

	findings := outputGrammarFindings("report", hostile, output, true)
	if len(findings) != 1 {
		t.Fatalf("two reserved records where one is allowed is the collision "+
			"this probe exists to catch: %v", findings)
	}
	if !strings.Contains(findings[0], "TOTAL ") {
		t.Errorf("the finding does not name the prefix that collided: %q",
			findings[0])
	}
}
