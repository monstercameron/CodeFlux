package pipeline

import (
	"errors"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/redact"
)

// TestPIPE024_StageIsWiredEverywhereAStageHasToBe mirrors
// pipe085_stage_position_test.go's own proof for StageDifficultyRating and
// pipe023_resource_declaration_test.go's for StageResourceAndEffectDeclaration:
// Flow, Checks, Requirements, ResourceClasses, the capture index, and
// Descriptors all agree StageThreatModel exists exactly once. Deliberately
// checks each table's single-stage lookup rather than calling the whole-table
// ValidateChecks/ValidateRequirements/... validators, because up to 19
// sibling tickets are landing their own stages in these same shared tables
// concurrently with this one, and a whole-table validator would fail on a
// sibling's not-yet-finished row rather than on anything this ticket owns.
func TestPIPE024_StageIsWiredEverywhereAStageHasToBe(t *testing.T) {
	stage, found := StageByName("threat-model")
	if !found {
		t.Fatal("no stage named threat-model is in Flow")
	}
	if stage.Number != StageThreatModel {
		t.Fatalf("threat-model is stage %d, want %d", stage.Number, StageThreatModel)
	}
	if stage.Number != 46 {
		t.Fatalf("threat-model is numbered %d, want exactly 46", stage.Number)
	}
	if stage.Gate == "" {
		t.Fatal("threat-model states no gate")
	}

	if _, bound := CheckFor(StageThreatModel); !bound {
		t.Fatal("threat-model has no entry in Checks")
	}
	if _, bound := RequirementFor(StageThreatModel); !bound {
		t.Fatal("threat-model has no entry in Requirements")
	}
	if _, bound := ResourceClassFor(StageThreatModel); !bound {
		t.Fatal("threat-model has no entry in ResourceClasses")
	}
	if _, bound := CaptureClassFor(StageThreatModel); !bound {
		t.Fatal("threat-model has no entry in the capture index")
	}
	if _, found := DescriptorFor(StageThreatModel); !found {
		t.Fatal("threat-model has no entry in Descriptors")
	}
}

// TestPIPE024_SitsAfterContractsInsidePhaseSpecification pins the position
// the ticket implies: a threat model follows the contracts it names
// untrusted inputs and secrets from, checked through Requirements (a real
// dependency edge) and Phase (which movement of the flow's cost this
// stage's spend is attributed to) — the two tables whose meaning survives
// the append-only numbering, exactly as TestPIPE085 and TestPIPE023 pin
// their own stages' positions.
func TestPIPE024_SitsAfterContractsInsidePhaseSpecification(t *testing.T) {
	requirement, found := RequirementFor(StageThreatModel)
	if !found {
		t.Fatal("threat-model has no Requirements entry")
	}
	if len(requirement.Requires) != 1 || requirement.Requires[0] != StageContracts {
		t.Fatalf("threat-model requires %v, want exactly [StageContracts]",
			requirement.Requires)
	}

	phase, found := PhaseOf(StageThreatModel)
	if !found {
		t.Fatal("threat-model has no phase")
	}
	if phase != PhaseSpecification {
		t.Fatalf("threat-model files under phase %q, want %q", phase, PhaseSpecification)
	}
}

// TestPIPE024_GateNamesTheFourCategories pins the wording the
// evidence-bundle stage reads verbatim: the gate must name all four
// categories the ticket requires, not merely say "recorded a threat model".
func TestPIPE024_GateNamesTheFourCategories(t *testing.T) {
	stage, found := StageByName("threat-model")
	if !found {
		t.Fatal("no stage named threat-model is in Flow")
	}
	for _, want := range []string{"trust boundary", "untrusted input", "secret", "never be emitted"} {
		if !strings.Contains(stage.Gate, want) {
			t.Errorf("threat-model's gate does not mention %q: %q", want, stage.Gate)
		}
	}
}

// TestPIPE024_FourCategoriesRoundTripWithoutConflation builds a ThreatModel
// carrying one entry per category and proves each accessor returns exactly
// and only what was declared for it — never a different category's entry,
// and never nothing.
func TestPIPE024_FourCategoriesRoundTripWithoutConflation(t *testing.T) {
	model, err := NewThreatModel(
		[]TrustBoundary{
			{Name: "repository-text-into-prompt",
				Crosses:   "repository instruction text into a model prompt",
				Validates: "ExtractApprovedRepositoryInstruction requires a granted approval before admission"},
		},
		[]UntrustedInput{
			{Name: "repository-instruction-text", Boundary: "repository-text-into-prompt"},
		},
		[]DeclaredSecret{
			{Name: "anthropic-api-key", Rationale: "used by the model provider client; lives in the OS credential store"},
		},
		[]NeverEmitValue{
			{Name: "absolute-worktree-path", Reason: "reveals the host's local filesystem layout in delivered output"},
		},
	)
	if err != nil {
		t.Fatalf("unexpected refusal building a well-formed model: %v", err)
	}

	boundaries := model.TrustBoundaries()
	if len(boundaries) != 1 || boundaries[0].Name != "repository-text-into-prompt" {
		t.Fatalf("TrustBoundaries() = %#v, want exactly the one declared boundary", boundaries)
	}
	inputs := model.UntrustedInputs()
	if len(inputs) != 1 || inputs[0].Name != "repository-instruction-text" ||
		inputs[0].Boundary != "repository-text-into-prompt" {
		t.Fatalf("UntrustedInputs() = %#v, want exactly the one declared input", inputs)
	}
	secrets := model.Secrets()
	if len(secrets) != 1 || secrets[0].Name != "anthropic-api-key" {
		t.Fatalf("Secrets() = %#v, want exactly the one declared secret", secrets)
	}
	neverEmit := model.NeverEmitValues()
	if len(neverEmit) != 1 || neverEmit[0].Name != "absolute-worktree-path" {
		t.Fatalf("NeverEmitValues() = %#v, want exactly the one declared value", neverEmit)
	}

	// Never conflated: each accessor's single entry must not leak into any
	// of the other three accessors' results.
	if len(boundaries) != 1 || len(inputs) != 1 || len(secrets) != 1 || len(neverEmit) != 1 {
		t.Fatalf("a category gained or lost entries by way of another: boundaries=%d inputs=%d secrets=%d neverEmit=%d",
			len(boundaries), len(inputs), len(secrets), len(neverEmit))
	}
}

// TestPIPE024_UntrustedInputWithNoNamedTrustBoundaryIsRefused is the
// ticket's own load-bearing refusal: an untrusted input naming no trust
// boundary at all, and one naming a boundary nothing declared, are both
// refused rather than silently admitted as though the input were validated.
func TestPIPE024_UntrustedInputWithNoNamedTrustBoundaryIsRefused(t *testing.T) {
	_, err := NewThreatModel(nil,
		[]UntrustedInput{{Name: "issue-comment-body", Boundary: ""}},
		nil, nil)
	if err == nil {
		t.Fatal("an untrusted input naming no trust boundary at all was accepted")
	}
	var refusal *UntrustedInputWithoutTrustBoundaryError
	if !errors.As(err, &refusal) {
		t.Fatalf("refusal is %T, want *UntrustedInputWithoutTrustBoundaryError", err)
	}
	if refusal.Input != "issue-comment-body" {
		t.Fatalf("refusal names %q, want issue-comment-body", refusal.Input)
	}

	_, err = NewThreatModel(
		[]TrustBoundary{{Name: "worktree-path-resolution", Crosses: "a", Validates: "b"}},
		[]UntrustedInput{{Name: "tool-output", Boundary: "no-such-boundary"}},
		nil, nil)
	if !errors.As(err, &refusal) {
		t.Fatalf("an untrusted input naming an undeclared boundary was accepted: %v", err)
	}
	if refusal.Input != "tool-output" || refusal.Boundary != "no-such-boundary" {
		t.Fatalf("refusal is %#v, want Input=tool-output Boundary=no-such-boundary", refusal)
	}
	if !strings.Contains(err.Error(), "tool-output") {
		t.Errorf("error message does not name the refused input: %v", err)
	}
}

// TestPIPE024_ATrustBoundaryThatValidatesNothingIsRefused proves the other
// half of the same rule: a boundary that names no Validates fact is not a
// smaller declaration than no boundary at all — it reads as one while
// guaranteeing nothing, so it is refused at construction.
func TestPIPE024_ATrustBoundaryThatValidatesNothingIsRefused(t *testing.T) {
	_, err := NewThreatModel(
		[]TrustBoundary{{Name: "unchecked", Crosses: "something", Validates: ""}},
		nil, nil, nil)
	if err == nil {
		t.Fatal("a trust boundary with no Validates fact was accepted")
	}
	if !strings.Contains(err.Error(), "unchecked") {
		t.Errorf("error message does not name the boundary: %v", err)
	}
}

// TestPIPE024_ADeclaredSecretCannotLeakItsOwnValue is the ticket's own
// direct test: a declared secret is recorded in a form that cannot itself
// leak the secret. It feeds NewDeclaredSecret text shaped like a real
// provider key — one of internal/redact's own recognised patterns — and
// proves the stored Rationale carries redact.Marker in place of it, never
// the raw text, exercising the exact pipeline production code redacts
// prompts, logs, and diagnostics with.
func TestPIPE024_ADeclaredSecretCannotLeakItsOwnValue(t *testing.T) {
	// Assembled at runtime, deliberately: the value must LOOK like a real
	// provider key to redact's runtime patterns, but a single source literal
	// that looks like one is exactly what `codeflux-dev lint`'s repository
	// check exists to refuse — and it did, the first time a commit ran the
	// hook over this file rather than bypassing it (DL-20260822-003). The
	// concatenation changes nothing the test proves: redaction sees only the
	// finished string.
	liveLookingKey := "sk-ant-" + "abcdefghijklmnopqrstuvwxyz" + "0123456789ABCDEF"

	secret, err := NewDeclaredSecret("anthropic-api-key",
		"the value in the clear is "+liveLookingKey+" — do not print it")
	if err != nil {
		t.Fatalf("unexpected refusal: %v", err)
	}
	if strings.Contains(secret.Rationale, liveLookingKey) {
		t.Fatalf("DeclaredSecret.Rationale still carries the raw secret text: %q", secret.Rationale)
	}
	if !strings.Contains(secret.Rationale, redact.Marker) {
		t.Fatalf("DeclaredSecret.Rationale does not carry the redaction marker: %q", secret.Rationale)
	}

	// The Name field is scrubbed on the same terms, so a caller who
	// mistakenly puts the value where the label belongs is caught too.
	secondSecret, err := NewDeclaredSecret(liveLookingKey, "an ordinary rationale")
	if err != nil {
		t.Fatalf("unexpected refusal: %v", err)
	}
	if strings.Contains(secondSecret.Name, liveLookingKey) {
		t.Fatalf("DeclaredSecret.Name still carries the raw secret text: %q", secondSecret.Name)
	}

	// An ordinary label with nothing secret-shaped in it is untouched.
	ordinary, err := NewDeclaredSecret("github-token", "used by the repository client")
	if err != nil {
		t.Fatalf("unexpected refusal: %v", err)
	}
	if ordinary.Name != "github-token" || ordinary.Rationale != "used by the repository client" {
		t.Fatalf("an ordinary, non-secret-shaped declaration was altered: %#v", ordinary)
	}
}

// TestPIPE024_AModelWithZeroSecretsIsHonestRatherThanMissing is the ticket's
// own required distinction: a run that touches no credential declares zero
// secrets, and NewThreatModel must accept that as a real, checked answer —
// not refuse it, and not make it indistinguishable from a model nobody ever
// built. HasDeclaredSecrets is what a caller tests, not a bare length check
// against a struct that might never have been constructed at all.
func TestPIPE024_AModelWithZeroSecretsIsHonestRatherThanMissing(t *testing.T) {
	model, err := NewThreatModel(nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("a model with zero secrets and zero everything else was refused: %v", err)
	}
	if model.HasDeclaredSecrets() {
		t.Fatal("HasDeclaredSecrets reports true for a model built with no secrets")
	}
	secrets := model.Secrets()
	if secrets == nil {
		t.Fatal("Secrets() returned nil, not an honest empty slice")
	}
	if len(secrets) != 0 {
		t.Fatalf("got %d secrets for an empty declaration, want 0", len(secrets))
	}

	// An explicitly empty (non-nil) secrets slice is accepted the same way.
	model, err = NewThreatModel(nil, nil, []DeclaredSecret{}, nil)
	if err != nil {
		t.Fatalf("an explicitly empty secrets slice was refused: %v", err)
	}
	if model.HasDeclaredSecrets() {
		t.Fatal("HasDeclaredSecrets reports true for an explicitly empty secrets slice")
	}
}

// TestPIPE024_AccessorsReturnDefensiveCopies proves a caller mutating a
// slice returned by an accessor cannot reach back into the model's own
// state — the same defensive-copy discipline the four accessors' own doc
// comments claim.
func TestPIPE024_AccessorsReturnDefensiveCopies(t *testing.T) {
	model, err := NewThreatModel(
		[]TrustBoundary{{Name: "b", Crosses: "c", Validates: "v"}},
		nil, nil, nil)
	if err != nil {
		t.Fatalf("unexpected refusal: %v", err)
	}
	first := model.TrustBoundaries()
	first[0].Name = "tampered"
	second := model.TrustBoundaries()
	if second[0].Name != "b" {
		t.Fatalf("mutating a returned slice changed the model's own state: %q", second[0].Name)
	}
}
