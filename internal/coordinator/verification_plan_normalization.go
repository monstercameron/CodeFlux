package coordinator

import (
	"fmt"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/planning"
)

// Host normalization of the model-authored verification plan (PIPE-149d).
//
// The verification phase asks a model for assertions that bind exact
// obligation and artifact IDs out of a sealed input. Binding an ID that is not
// in that input refused the WHOLE plan -- every sound assertion in it -- and
// bought another provider turn. Rung 151's 2026-08-22 pass 1 lost one attempt
// to a single assertion naming `verify-address-unique-index`, an artifact the
// sealed graph did not contain, while the other assertions in the same
// response were bound correctly.
//
// An ID that does not exist carries no meaning to preserve, so the host
// removes it. An assertion left with no obligations or no artifacts after
// pruning asserts nothing about anything and is removed whole. Both are
// recorded. What survives is exactly what the model wrote, minus references to
// things that are not there.
//
// This does not weaken the scope rule it serves. An assertion that reaches the
// graph still binds only real IDs -- that property is now established by
// construction rather than by refusal, which is the same trade
// applyMechanicalInterfaceCorrections already makes.
//
// Like the interface corrections, it runs only on initial generations. An
// atomic repair holds a lease on named artifacts and must not have unrelated
// assertions rewritten underneath it.

// normalizeVerificationAssertions prunes unknown IDs and drops assertions that
// do not survive the pruning, returning what changed.
func normalizeVerificationAssertions(
	answer verificationPhaseAnswer,
	obligations map[string]bool,
	artifacts map[string]bool,
) (verificationPhaseAnswer, []interfaceGateAnnotation) {
	var annotations []interfaceGateAnnotation
	kept := make([]verificationRequirementAssertionAnswer, 0, len(answer.RequirementAssertions))
	for _, assertion := range answer.RequirementAssertions {
		obligationIDs, droppedObligations := knownIDsOnly(assertion.ObligationIDs, obligations)
		artifactIDs, droppedArtifacts := knownIDsOnly(assertion.ArtifactIDs, artifacts)
		if len(obligationIDs) == 0 || len(artifactIDs) == 0 {
			annotations = append(annotations, interfaceGateAnnotation{
				Gate:     "verification-assertion-unbound",
				Class:    interfaceGateAdvisoryAnnotate,
				TargetID: assertion.ID,
				Field:    "requirement_assertions",
				Before:   assertionDescription(assertion),
				After:    "",
				Note: fmt.Sprintf(
					"every obligation or every artifact this assertion named is absent from the sealed input (obligations %v, artifacts %v), so it bound nothing and was dropped",
					droppedObligations, droppedArtifacts),
			})
			continue
		}
		if len(droppedObligations) > 0 {
			annotations = append(annotations, interfaceGateAnnotation{
				Gate:     "verification-unknown-obligation",
				Class:    interfaceGateMechanicalCorrectable,
				TargetID: assertion.ID,
				Field:    "obligation_ids",
				Before:   strings.Join(assertion.ObligationIDs, ","),
				After:    strings.Join(obligationIDs, ","),
				Note:     "the assertion named obligations absent from the sealed input; the host removed those references and kept the assertion",
			})
			assertion.ObligationIDs = obligationIDs
		}
		if len(droppedArtifacts) > 0 {
			annotations = append(annotations, interfaceGateAnnotation{
				Gate:     "verification-unknown-artifact",
				Class:    interfaceGateMechanicalCorrectable,
				TargetID: assertion.ID,
				Field:    "artifact_ids",
				Before:   strings.Join(assertion.ArtifactIDs, ","),
				After:    strings.Join(artifactIDs, ","),
				Note:     "the assertion named artifacts absent from the sealed input; the host removed those references and kept the assertion",
			})
			assertion.ArtifactIDs = artifactIDs
		}
		kept = append(kept, assertion)
	}
	answer.RequirementAssertions = kept
	return answer, annotations
}

// knownIDsOnly splits a list into the IDs the universe contains and the ones
// it does not, preserving order and removing duplicates the pruning creates.
func knownIDsOnly(ids []string, universe map[string]bool) ([]string, []string) {
	known := make([]string, 0, len(ids))
	var unknown []string
	seen := map[string]bool{}
	for _, id := range ids {
		switch {
		case !universe[id]:
			unknown = append(unknown, id)
		case seen[id]:
		default:
			seen[id] = true
			known = append(known, id)
		}
	}
	return known, unknown
}

// annotateVerificationCoverageShortfall records the obligations the accepted
// plan owes and does not assert (PIPE-149d).
//
// The graph validator no longer refuses under-coverage. It must therefore be
// visible somewhere, or the demotion would trade a stall for a silence -- and
// a silence is the worse of the two, because a reader cannot tell an
// under-covered plan from a complete one.
func annotateVerificationCoverageShortfall(
	nodeID string,
	assertions []planning.VerificationRequirementAssertion,
	inputObligations []string,
) []interfaceGateAnnotation {
	missing := planning.VerificationCoverageShortfall(assertions, inputObligations)
	if len(missing) == 0 {
		return nil
	}
	return []interfaceGateAnnotation{{
		Gate:     "verification-coverage-shortfall",
		Class:    interfaceGateAdvisoryAnnotate,
		TargetID: nodeID,
		Field:    "obligation_coverage",
		Before:   strings.Join(sortedCopy(inputObligations), ","),
		After:    strings.Join(missing, ","),
		Note: "the verification plan asserts nothing about these owed obligation(s); " +
			"the phase was accepted anyway and the gap is left to the independent " +
			"hostile review that follows it",
	}}
}

func sortedCopy(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return out
}

func assertionDescription(assertion verificationRequirementAssertionAnswer) string {
	return fmt.Sprintf("%s kind=%s obligations=%v artifacts=%v",
		assertion.ID, assertion.Kind, assertion.ObligationIDs, assertion.ArtifactIDs)
}
