package coordinator

import (
	"fmt"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/retrieval/recallkey"
)

// R38-SPINE-003 (first half). TODOS.md: "Make contract verification and
// atom/molecule registration consume the same reviewed semantic identity."
//
// Both halves already read a produced declaration's identity through the
// same underlying computation: documentedDeclarationIdentities
// (agent_stage_structure.go) parses one //codeflux:atom comment once and
// derives SemanticIdentity via recallkey.ComputeSemanticIdentity and
// DocumentationIdentity via atomdoc.ComputeNormalizedDocumentationInputHash;
// registration's normalizeWantedContract (agent_stage_recall.go) folds
// SemanticIdentity into the recallkey.NormalizedContract that
// recallkey.ComputeContractHash reduces to the atom's registry key
// (agent_stage_registration.go's prepareProducedDeclaration).
//
// The risk this file guards against is not a second, divergent
// implementation of that computation -- there is only one, and there should
// only ever be one. It is that "verification" (the structure/contracts
// checks examineStructureWithCorrection shares through
// producedFunctionCache, agent_stage_completeness.go and
// agent_stage_delivery.go's describeContractsWithPlan) and "registration"
// (recallKnownAtomsWithCandidates -> registerAndRecordProducedDeclarations,
// agent_stage_recall.go / agent_stage_registration.go) call
// readProducedFunctions / parseProducedFunctions as two textually separate
// re-parses of the worktree rather than sharing one producedFunction value.
// Two independent, deterministic re-parses of an unchanged worktree agree by
// construction; two re-parses that straddle a worktree write -- for example
// enrichVerifiedWork (atom_documentation_derive.go) inserting the very
// //codeflux:atom comment SemanticIdentity is computed from, between the two
// calls -- do not, and nothing before this file made that divergence
// checkable rather than merely assumed away by call ordering.
//
// AssertSameReviewedIdentity is the seam: given the producedFunction each
// path independently obtained for the same declaration, it recomputes each
// path's own identity value -- SemanticIdentity, DocumentationIdentity, and
// the exact atomdoc.ContractHash registration keys the atom by -- and
// refuses the moment any of the three disagree, naming exactly which one and
// both sides' values.
//
// Wiring both call sites to invoke this before either treats its own
// identity as authoritative requires editing AgentExecution.Run in
// agent_execution.go, which this wave's fan-out reserves for a single
// wiring packet (AGENTS.md / SHARED2.md wave-2 rules). This file is the
// seam, built and proven against the real production identity computation
// (see reviewed_identity_consistency_test.go); the wiring itself is reported
// blocked rather than attempted here.

// ReviewedContractIdentity is the identity one path (verification or
// registration) computed for a produced declaration, from its own
// independently-obtained producedFunction value.
type ReviewedContractIdentity struct {
	SemanticIdentity      string
	DocumentationIdentity string
	ContractHash          atomdoc.ContractHash
}

// reviewedContractIdentityOf computes ReviewedContractIdentity the one way
// this repository computes it: SemanticIdentity and DocumentationIdentity
// are read directly off function (documentedDeclarationIdentities already
// populated them at parse time), and ContractHash is
// recallkey.ComputeContractHash over exactly the recallkey.NormalizedContract
// agent_stage_registration.go's prepareProducedDeclaration builds via
// normalizeWantedContract.
func reviewedContractIdentityOf(function producedFunction) ReviewedContractIdentity {
	return ReviewedContractIdentity{
		SemanticIdentity:      function.SemanticIdentity,
		DocumentationIdentity: function.DocumentationIdentity,
		ContractHash:          recallkey.ComputeContractHash(normalizeWantedContract(function)),
	}
}

// ReviewedIdentityMismatchError names exactly which identity component
// diverged between the verification path and the registration path for one
// declaration, and both sides' values.
type ReviewedIdentityMismatchError struct {
	FunctionName      string
	Field             string
	VerificationValue string
	RegistrationValue string
}

func (err *ReviewedIdentityMismatchError) Error() string {
	return fmt.Sprintf(
		"reviewed identity mismatch for %q: %s diverges between contract "+
			"verification (%q) and atom/molecule registration (%q); a contract "+
			"verified under one identity must never be registered under another",
		err.FunctionName, err.Field, err.VerificationValue, err.RegistrationValue)
}

// AssertSameReviewedIdentity refuses the moment contract verification's own
// producedFunction and atom/molecule registration's own producedFunction --
// independently obtained for the same declaration name -- disagree about
// the reviewed semantic identity either path would use. See the package doc
// comment above for the exact divergence this guards against and why it is
// not merely assumed away by call ordering.
func AssertSameReviewedIdentity(functionName string, verification, registration producedFunction) error {
	verificationIdentity := reviewedContractIdentityOf(verification)
	registrationIdentity := reviewedContractIdentityOf(registration)

	switch {
	case verificationIdentity.SemanticIdentity != registrationIdentity.SemanticIdentity:
		return &ReviewedIdentityMismatchError{
			FunctionName: functionName, Field: "semantic_identity",
			VerificationValue: verificationIdentity.SemanticIdentity,
			RegistrationValue: registrationIdentity.SemanticIdentity,
		}
	case verificationIdentity.DocumentationIdentity != registrationIdentity.DocumentationIdentity:
		return &ReviewedIdentityMismatchError{
			FunctionName: functionName, Field: "documentation_identity",
			VerificationValue: verificationIdentity.DocumentationIdentity,
			RegistrationValue: registrationIdentity.DocumentationIdentity,
		}
	case verificationIdentity.ContractHash != registrationIdentity.ContractHash:
		return &ReviewedIdentityMismatchError{
			FunctionName: functionName, Field: "contract_hash",
			VerificationValue: verificationIdentity.ContractHash.String(),
			RegistrationValue: registrationIdentity.ContractHash.String(),
		}
	}
	return nil
}
