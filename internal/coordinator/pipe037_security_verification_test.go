package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func requireSecurityVerificationThreatModel(t *testing.T) pipeline.ThreatModel {
	t.Helper()
	model, err := pipeline.NewThreatModel(
		[]pipeline.TrustBoundary{{
			Name:      "repository-text-into-prompt",
			Crosses:   "repository instruction text",
			Validates: "resolved against a durable approval identity before use",
		}},
		[]pipeline.UntrustedInput{{
			Name:     "repository-instruction-text",
			Boundary: "repository-text-into-prompt",
		}},
		[]pipeline.DeclaredSecret{{Name: "fixture-secret", Rationale: "test material for checkSecurityVerification"}},
		nil,
	)
	if err != nil {
		t.Fatalf("construct fixture ThreatModel: %v", err)
	}
	return model
}

const securityVerificationValidatedSource = `package sample

func handle(repositoryInstructionText string) {
	validate(repositoryInstructionText)
}
`

const securityVerificationUnvalidatedSource = `package sample

func handle(repositoryInstructionText string) {
	_ = repositoryInstructionText
}
`

// TestPIPE037_CheckSecurityVerificationMapsOutcomes proves
// checkSecurityVerification maps
// pipeline.VerifySecurityAgainstThreatModel's own outcomes onto
// stageOutcome correctly, including the case its required input has not
// been supplied, which must report skipped, never held.
func TestPIPE037_CheckSecurityVerificationMapsOutcomes(t *testing.T) {
	model := requireSecurityVerificationThreatModel(t)
	symbols := []pipeline.BoundarySourceSymbols{{
		InputName:            "repository-instruction-text",
		UntrustedInputSymbol: "repositoryInstructionText",
		ValidatorSymbol:      "validate",
	}}

	t.Run("not declared reports skipped, not held", func(t *testing.T) {
		outcome := checkSecurityVerification(securityVerificationInput{}, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkSecurityVerification(zero, declared=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been gathered") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("declared, boundary validated and no secret leak holds", func(t *testing.T) {
		input := securityVerificationInput{
			Model:    model,
			Material: []pipeline.DeclaredSecretMaterial{{Name: "fixture-secret", Value: []byte("codeflux-fixture-secret-value")}},
			Symbols:  symbols,
			Filename: "sample.go",
			Source:   []byte(securityVerificationValidatedSource),
			Channels: []pipeline.CapturedChannel{{Name: "stdout", Text: "nothing sensitive here"}},
		}
		outcome := checkSecurityVerification(input, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkSecurityVerification(validated, declared=true) = %+v, want Held true", outcome)
		}
	})

	t.Run("declared, boundary unvalidated breaks", func(t *testing.T) {
		input := securityVerificationInput{
			Model:    model,
			Material: []pipeline.DeclaredSecretMaterial{{Name: "fixture-secret", Value: []byte("codeflux-fixture-secret-value")}},
			Symbols:  symbols,
			Filename: "sample.go",
			Source:   []byte(securityVerificationUnvalidatedSource),
			Channels: []pipeline.CapturedChannel{{Name: "stdout", Text: "nothing sensitive here"}},
		}
		outcome := checkSecurityVerification(input, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkSecurityVerification(unvalidated, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
	})

	t.Run("declared, leaked secret breaks", func(t *testing.T) {
		secretValue := "codeflux-fixture-secret-value"
		input := securityVerificationInput{
			Model:    model,
			Material: []pipeline.DeclaredSecretMaterial{{Name: "fixture-secret", Value: []byte(secretValue)}},
			Symbols:  symbols,
			Filename: "sample.go",
			Source:   []byte(securityVerificationValidatedSource),
			Channels: []pipeline.CapturedChannel{{Name: "stdout", Text: "leaked: " + secretValue}},
		}
		outcome := checkSecurityVerification(input, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkSecurityVerification(leaked, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
	})
}
