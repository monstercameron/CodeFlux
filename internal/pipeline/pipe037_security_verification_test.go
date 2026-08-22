package pipeline

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// fixtureSecretValue is synthetic fixture material, never a real credential
// — the same convention internal/redact's own abuse tests already use
// (internal/redact/security_abuse_test.go's abuseSecret). It is declared as
// a literal on purpose: fixture material is not the leak this ticket
// guards against, a *test failure message* interpolating it would be. Every
// assertion below that compares against it does so programmatically, never
// by formatting it into a t.Fatalf/t.Errorf string.
const fixtureSecretValue = "codeflux-fixture-pipe037-secret-7d2f9a1c"

// requireThreatModel builds a real PIPE-024 ThreatModel with one trust
// boundary, one untrusted input naming it, and (optionally) one declared
// secret, failing the test immediately if construction itself is refused —
// which would mean the fixture is wrong, not the code under test.
func requireThreatModel(t *testing.T, withSecret bool) ThreatModel {
	t.Helper()
	var secrets []DeclaredSecret
	if withSecret {
		secrets = []DeclaredSecret{{Name: "fixture-secret", Rationale: "test material for PIPE-037"}}
	}
	model, err := NewThreatModel(
		[]TrustBoundary{{
			Name:      "repository-text-into-prompt",
			Crosses:   "repository instruction text",
			Validates: "resolved against a durable approval identity before use",
		}},
		[]UntrustedInput{{
			Name:     "repository-instruction-text",
			Boundary: "repository-text-into-prompt",
		}},
		secrets,
		nil,
	)
	if err != nil {
		t.Fatalf("construct fixture ThreatModel: %v", err)
	}
	return model
}

// TestPIPE037_SecurityVerificationIsAStageOfTheFlow proves the vocabulary
// got wired everywhere a stage has to be: Flow, Checks, Requirements,
// ResourceClasses, and the capture index all agree it exists exactly once —
// the same wiring proof PIPE-085's own TestPIPE085_DifficultyRatingIsAStageOfTheFlow
// established for its own appended stage.
func TestPIPE037_SecurityVerificationIsAStageOfTheFlow(t *testing.T) {
	stage, found := StageByName("security-verification")
	if !found {
		t.Fatal("no stage named security-verification is in Flow")
	}
	if stage.Number != StageSecurityVerification {
		t.Fatalf("security-verification is stage %d, want %d", stage.Number, StageSecurityVerification)
	}
	if stage.Number != 59 {
		t.Fatalf("PIPE-037 was assigned stage number 59, got %d", stage.Number)
	}
	if stage.Gate == "" {
		t.Fatal("security-verification states no gate")
	}

	if _, bound := CheckFor(StageSecurityVerification); !bound {
		t.Fatal("security-verification has no entry in Checks")
	}
	if _, bound := RequirementFor(StageSecurityVerification); !bound {
		t.Fatal("security-verification has no entry in Requirements")
	}
	if _, bound := ResourceClassFor(StageSecurityVerification); !bound {
		t.Fatal("security-verification has no entry in ResourceClasses")
	}
	if _, bound := CaptureClassFor(StageSecurityVerification); !bound {
		t.Fatal("security-verification has no entry in the capture index")
	}
	if _, found := PhaseOf(StageSecurityVerification); !found {
		t.Fatal("security-verification has no phase")
	}

	if findings := ValidateChecks(); len(findings) > 0 {
		t.Fatalf("ValidateChecks findings: %v", findings)
	}
	if findings := ValidateRequirements(); len(findings) > 0 {
		t.Fatalf("ValidateRequirements findings: %v", findings)
	}
	if findings := ValidateResourceClasses(); len(findings) > 0 {
		t.Fatalf("ValidateResourceClasses findings: %v", findings)
	}
}

// TestPIPE037_LeakedSecretDetectedInEachChannelIndependently is the ticket's
// own headline requirement: "a leaked declared secret is DETECTED in each
// inspected channel independently". Five channels are given — stdout,
// stderr, structured-log, error-string, event-payload, the exact five this
// ticket names — three carry the secret and two do not, and each of the
// five must be judged on its own rather than one verdict for the secret as
// a whole.
func TestPIPE037_LeakedSecretDetectedInEachChannelIndependently(t *testing.T) {
	model := requireThreatModel(t, true)
	material := []DeclaredSecretMaterial{{Name: "fixture-secret", Value: []byte(fixtureSecretValue)}}

	channels := []CapturedChannel{
		{Name: "stdout", Text: "starting run\ntoken=" + fixtureSecretValue + "\ndone"},
		{Name: "stderr", Text: "no problems here"},
		{Name: "structured-log", Text: `{"level":"error","msg":"failed with ` + fixtureSecretValue + `"}`},
		{Name: "error-string", Text: "context deadline exceeded"},
		{Name: "event-payload", Text: `{"event":"provider.failure","secret":"` + fixtureSecretValue + `"}`},
	}
	wantLeaked := map[string]bool{
		"stdout": true, "stderr": false, "structured-log": true,
		"error-string": false, "event-payload": true,
	}

	report := VerifyNoDeclaredSecretLeaks(model, material, channels)

	if len(report.InspectedChannels) != len(channels) {
		t.Fatalf("InspectedChannels has %d entries, want %d", len(report.InspectedChannels), len(channels))
	}
	if len(report.Findings) != len(channels) {
		t.Fatalf("expected one finding per channel (%d), got %d", len(channels), len(report.Findings))
	}
	seen := map[string]bool{}
	for _, finding := range report.Findings {
		if finding.Secret != "fixture-secret" {
			t.Errorf("finding names secret %q, want fixture-secret", finding.Secret)
		}
		seen[finding.Channel] = true
		if finding.Leaked != wantLeaked[finding.Channel] {
			t.Errorf("channel %q: Leaked=%v, want %v", finding.Channel, finding.Leaked, wantLeaked[finding.Channel])
		}
	}
	for name := range wantLeaked {
		if !seen[name] {
			t.Errorf("channel %q produced no finding at all", name)
		}
	}
	if report.Held() {
		t.Fatal("report.Held() is true despite three channels leaking the secret")
	}
	leaks := report.Leaks()
	if len(leaks) != 3 {
		t.Fatalf("Leaks() returned %d entries, want 3", len(leaks))
	}
}

// TestPIPE037_FailureReportDoesNotContainTheSecret is this ticket's own
// second trap made a direct assertion: "the checker must not itself leak...
// never write the plaintext into an assertion message, a test fixture, or
// a failure report." This test builds a leaking report and inspects every
// text surface the report can produce — Detail() on each finding, and the
// report serialized to JSON, which is the shape a real evidence bundle
// would render — none of which may contain fixtureSecretValue.
func TestPIPE037_FailureReportDoesNotContainTheSecret(t *testing.T) {
	model := requireThreatModel(t, true)
	material := []DeclaredSecretMaterial{{Name: "fixture-secret", Value: []byte(fixtureSecretValue)}}
	channels := []CapturedChannel{
		{Name: "stdout", Text: "leaked: " + fixtureSecretValue},
	}

	report := VerifyNoDeclaredSecretLeaks(model, material, channels)
	if report.Held() {
		t.Fatal("fixture is supposed to leak; report.Held() should be false")
	}

	for _, finding := range report.Leaks() {
		if strings.Contains(finding.Detail(), fixtureSecretValue) {
			t.Fatal("SecretLeakFinding.Detail() contained the secret's plaintext value")
		}
	}

	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	if strings.Contains(string(encoded), fixtureSecretValue) {
		t.Fatal("the JSON-encoded report contained the secret's plaintext value")
	}

	// %+v is what a caller reaching for a quick log line or a t.Errorf
	// argument would actually use; guard that surface too, not only the
	// deliberately-serialized one.
	rendered := fmt.Sprintf("%+v", report)
	if strings.Contains(rendered, fixtureSecretValue) {
		t.Fatal("a verbose-formatted rendering of the report contained the secret's plaintext value")
	}
}

// TestPIPE037_ThreatModelWithZeroSecretsReportsHonestly is the ticket's own
// requirement: "a threat model with zero secrets reports honestly." No
// finding is manufactured, Held() is trivially true, and the channels that
// were actually inspected are still named — the honest report is "nothing
// declared, here is what I looked at," not silence.
func TestPIPE037_ThreatModelWithZeroSecretsReportsHonestly(t *testing.T) {
	model := requireThreatModel(t, false) // withSecret=false
	channels := []CapturedChannel{
		{Name: "stdout", Text: "ordinary output, nothing sensitive"},
		{Name: "stderr", Text: "ordinary error text"},
	}

	report := VerifyNoDeclaredSecretLeaks(model, nil, channels)

	if len(report.Findings) != 0 {
		t.Fatalf("a threat model declaring zero secrets produced %d findings, want 0", len(report.Findings))
	}
	if len(report.UncheckedSecrets) != 0 {
		t.Fatalf("a threat model declaring zero secrets has %d unchecked secrets, want 0 (there were none to be unchecked)", len(report.UncheckedSecrets))
	}
	if !report.Held() {
		t.Fatal("a threat model declaring zero secrets must hold trivially")
	}
	if len(report.InspectedChannels) != 2 {
		t.Fatalf("InspectedChannels has %d entries, want 2 — an honest report still says what it looked at", len(report.InspectedChannels))
	}
}

// TestPIPE037_SecretWithNoSuppliedMaterialIsUncheckedNotSilentlyClean covers
// the case a ThreatModel declares a secret but the caller supplies no real
// material for it (DeclaredSecret, per PIPE-024, never carries the value
// itself). This must not read as "checked and clean" — it is a distinct,
// named gap, per this ticket's own "absence of a match is weak evidence"
// requirement applied to material coverage rather than channel coverage.
func TestPIPE037_SecretWithNoSuppliedMaterialIsUncheckedNotSilentlyClean(t *testing.T) {
	model := requireThreatModel(t, true)
	channels := []CapturedChannel{{Name: "stdout", Text: "anything at all"}}

	report := VerifyNoDeclaredSecretLeaks(model, nil, channels) // no material supplied

	if len(report.Findings) != 0 {
		t.Fatalf("with no material supplied, no (secret, channel) finding should exist, got %d", len(report.Findings))
	}
	if len(report.UncheckedSecrets) != 1 || report.UncheckedSecrets[0] != "fixture-secret" {
		t.Fatalf("expected fixture-secret to be reported unchecked, got %v", report.UncheckedSecrets)
	}
	// Held() reports on what was actually searched, not on the gap — the
	// gap is its own separate fact, read from UncheckedSecrets.
	if !report.Held() {
		t.Fatal("Held() should not be false purely because material was missing; that is UncheckedSecrets' job to report")
	}
}

// repositoryTextFixtureSource returns a small Go source file playing the
// role of a produced program's use of untrusted repository text, in the
// shape this repository's own storage.ExtractApprovedRepositoryInstruction
// establishes: an untrusted symbol and the validator that must gate it in
// the same function. validated selects whether the validator call is
// actually present.
func repositoryTextFixtureSource(validated bool) []byte {
	if validated {
		return []byte(`package fixture

func processRepositoryText(repositoryInstructionText string, approvalGranted bool) string {
	return ExtractApprovedRepositoryInstruction(repositoryInstructionText, approvalGranted)
}
`)
	}
	return []byte(`package fixture

func processRepositoryText(repositoryInstructionText string) string {
	return repositoryInstructionText
}
`)
}

// TestPIPE037_UnvalidatedTrustBoundaryFailsAndNamesIt is the ticket's own
// requirement: "an unvalidated trust boundary FAILS and names it." Source
// uses the untrusted symbol without ever referencing the declared
// validator, and the finding must say Validated=false and name the
// specific untrusted input.
func TestPIPE037_UnvalidatedTrustBoundaryFailsAndNamesIt(t *testing.T) {
	model := requireThreatModel(t, false)
	symbols := []BoundarySourceSymbols{{
		InputName:            "repository-instruction-text",
		UntrustedInputSymbol: "repositoryInstructionText",
		ValidatorSymbol:      "ExtractApprovedRepositoryInstruction",
	}}

	findings, err := VerifyTrustBoundariesValidated(
		model, symbols, "fixture.go", repositoryTextFixtureSource(false))
	if err != nil {
		t.Fatalf("VerifyTrustBoundariesValidated: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	finding := findings[0]
	if finding.Validated {
		t.Fatal("boundary reads as validated when the validator symbol never appears in source")
	}
	if finding.Input != "repository-instruction-text" {
		t.Fatalf("finding names input %q, want repository-instruction-text", finding.Input)
	}
	if !strings.Contains(finding.Detail, "repository-instruction-text") &&
		!strings.Contains(finding.Detail, "repositoryInstructionText") {
		t.Fatalf("finding detail does not name the boundary or its symbol: %q", finding.Detail)
	}
}

// TestPIPE037_ValidatedTrustBoundaryHolds is the positive control for the
// same fixture: when the produced source DOES call the declared validator
// on the untrusted symbol, the boundary must read as validated.
func TestPIPE037_ValidatedTrustBoundaryHolds(t *testing.T) {
	model := requireThreatModel(t, false)
	symbols := []BoundarySourceSymbols{{
		InputName:            "repository-instruction-text",
		UntrustedInputSymbol: "repositoryInstructionText",
		ValidatorSymbol:      "ExtractApprovedRepositoryInstruction",
	}}

	findings, err := VerifyTrustBoundariesValidated(
		model, symbols, "fixture.go", repositoryTextFixtureSource(true))
	if err != nil {
		t.Fatalf("VerifyTrustBoundariesValidated: %v", err)
	}
	if len(findings) != 1 || !findings[0].Validated {
		t.Fatalf("expected the boundary to validate, got %+v", findings)
	}
}

// TestPIPE037_UntrustedInputWithNoSuppliedSymbolsFailsAndNamesIt covers the
// case a ThreatModel declares an untrusted input this stage was given no
// source symbols to check at all — the strongest form of "not shown
// validated," and it must still fail and name the input rather than being
// silently skipped.
func TestPIPE037_UntrustedInputWithNoSuppliedSymbolsFailsAndNamesIt(t *testing.T) {
	model := requireThreatModel(t, false)

	findings, err := VerifyTrustBoundariesValidated(
		model, nil, "fixture.go", repositoryTextFixtureSource(true))
	if err != nil {
		t.Fatalf("VerifyTrustBoundariesValidated: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(findings))
	}
	if findings[0].Validated {
		t.Fatal("an untrusted input with no supplied symbols must not read as validated")
	}
	if findings[0].Input != "repository-instruction-text" {
		t.Fatalf("finding names input %q, want repository-instruction-text", findings[0].Input)
	}
}

// TestPIPE037_VerifySecurityAgainstThreatModelCombinesBothHalves proves the
// two-part gate is genuinely two parts: a run that leaks no secret but
// fails a boundary must still report Held()==false, and
// UnvalidatedBoundaries names exactly the failing one — EXT-012's own rule
// against a single security_passed boolean, checked at this stage's actual
// granularity.
func TestPIPE037_VerifySecurityAgainstThreatModelCombinesBothHalves(t *testing.T) {
	model := requireThreatModel(t, true)
	material := []DeclaredSecretMaterial{{Name: "fixture-secret", Value: []byte(fixtureSecretValue)}}
	symbols := []BoundarySourceSymbols{{
		InputName:            "repository-instruction-text",
		UntrustedInputSymbol: "repositoryInstructionText",
		ValidatorSymbol:      "ExtractApprovedRepositoryInstruction",
	}}
	channels := []CapturedChannel{{Name: "stdout", Text: "clean output, no secret here"}}

	report, err := VerifySecurityAgainstThreatModel(
		model, material, symbols, "fixture.go", repositoryTextFixtureSource(false), channels)
	if err != nil {
		t.Fatalf("VerifySecurityAgainstThreatModel: %v", err)
	}
	if !report.Secrets.Held() {
		t.Fatal("no secret was placed in the channel; Secrets half should hold")
	}
	if report.Held() {
		t.Fatal("the boundary half is unvalidated; the combined report must not hold")
	}
	unvalidated := report.UnvalidatedBoundaries()
	if len(unvalidated) != 1 || unvalidated[0].Input != "repository-instruction-text" {
		t.Fatalf("UnvalidatedBoundaries() = %+v, want exactly repository-instruction-text", unvalidated)
	}
}
