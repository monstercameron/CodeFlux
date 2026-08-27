package coordinator

import (
	"codeflux.dev/codeflux/internal/pipeline"
)

// securityVerificationInput bundles the six caller-supplied values
// pipeline.VerifySecurityAgainstThreatModel takes as separate arguments,
// the same way threatModelDeclaration bundles NewThreatModel's four.
type securityVerificationInput struct {
	Model    pipeline.ThreatModel
	Material []pipeline.DeclaredSecretMaterial
	Symbols  []pipeline.BoundarySourceSymbols
	Filename string
	Source   []byte
	Channels []pipeline.CapturedChannel
}

// checkSecurityVerification is stage 59's (security-verification, PIPE-037)
// coordinator performer.
//
// pipeline.VerifySecurityAgainstThreatModel is real, directly tested, and
// pure over a caller-supplied ThreatModel, already-captured channel texts,
// and already-produced source (pipeline/pipe037_security_verification.go).
// This wrapper closes the same narrow gap the earlier declaration-shaped
// wrappers do: the Performer named the pipeline-package decision function
// itself, which does not resolve against internal/coordinator's own
// declarations.
//
// declared distinguishes a run that actually gathered its threat model,
// captured output channels, and produced source from one that has not.
// VerifySecurityAgainstThreatModel's own doc comment is explicit that "a
// ThreatModel declaring zero trust boundaries, zero untrusted inputs, and
// zero secrets reports Held honestly" -- exactly why this wrapper cannot
// infer absence from a zero-value securityVerificationInput: doing so would
// either report a genuinely declaration-free run held, or evaluate a
// never-gathered input and report a fabricated pass.
//
// The call site that gathers a run's actual threat model, captured output
// channels, and produced source remains Unestablished (PIPE-037's own
// checks.go entry): agent_execution.go is reserved for the single wiring
// packet and is not touched here.
// Interface (PIPE-163l).
//
// Population: the secrets and never-emit values stage 46 declared, checked
// against captured output channels and produced source. Upstream facts: that
// same threatModelDeclaration, never a second reading of the source.
// Outputs: held when nothing declared leaked and every boundary validated,
// broke naming the unvalidated boundaries, or -- through
// securityVerificationStageOutcome -- a typed skip when the declaration
// carries nothing that could leak. That skip names the deriver as its basis,
// because no secret derivation exists and crediting a scan for the emptiness
// would report a fact about this program that nothing established
// (PIPE-163c).
//
// Shared invariant: this stage skips exactly when stage 46 declares no secret
// and no never-emit value, and stage 60 probes for a secret exactly when it
// does. Pinned in pipe163c_interface_test.go.
func checkSecurityVerification(input securityVerificationInput, declared bool) stageOutcome {
	if !declared {
		return skippedWith(
			"stage 59's security verification has not been gathered for "+
				"this run yet: nothing adapts a run's actual threat model, "+
				"captured output channels, and produced source into "+
				"pipeline.VerifySecurityAgainstThreatModel's inputs, so "+
				"there is nothing this stage can honestly verify",
			map[string]any{"reason": "no security verification input was supplied"})
	}
	report, err := pipeline.VerifySecurityAgainstThreatModel(
		input.Model, input.Material, input.Symbols, input.Filename, input.Source, input.Channels)
	if err != nil {
		return broke(
			"security verification could not run: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	if report.Held() {
		return held("no declared secret leaked and every trust boundary validated", nil)
	}
	unvalidated := report.UnvalidatedBoundaries()
	names := make([]string, 0, len(unvalidated))
	for _, finding := range unvalidated {
		names = append(names, finding.Input)
	}
	return broke(
		"security verification failed",
		map[string]any{
			"secrets_held":           report.Secrets.Held(),
			"unvalidated_boundaries": names,
		})
}
