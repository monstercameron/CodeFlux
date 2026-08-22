package coordinator

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// reviewedIdentityMutatedFixtureSource is atomRegistrationFixtureSource
// (agent_stage_registration_test.go) with its Purpose field's opening verb
// changed -- "Hold" to "Reserve" -- everything else, including the
// declaration itself, held identical. It stands in for
// enrichVerifiedWork/deriveAtomDocumentationFromPlan
// (atom_documentation_derive.go) writing a //codeflux:atom comment to the
// worktree between one caller's read and another's: a single word changed
// inside the reviewed documentation, nothing about the Go declaration
// itself.
const reviewedIdentityMutatedFixtureSource = `package reserve

// ReserveFundsForCheckout reserves an amount against an account without
// capturing it.
//
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     Reserve a requested amount against an account balance so it cannot be
//     spent by a second concurrent operation before capture.
//   Use when:
//     A caller needs a short-lived hold before payment capture completes.
//   Do not use when:
//     The caller wants a permanent balance decrement; capture the hold
//     instead once the amount is actually charged.
//   Semantics:
//     Reserves the requested amount atomically and returns a reservation
//     identity; an uncaptured reservation expires after its configured
//     lifetime.
//   Inputs:
//     - Amount is the requested hold amount in the account's minor unit; it
//       must be a positive integer.
//   Outputs:
//     - The reservation identity, required by the matching capture or
//       release call.
//   Preconditions:
//     - The account must exist and hold sufficient available balance.
//   Postconditions:
//     - On success, the reserved amount is subtracted from the available
//       balance until released, captured, or expired.
//   Effects:
//     - None: pure atom for this fixture's purposes.
//   Failure semantics:
//     - Insufficient balance is a safe, retryable outcome.
//   Determinism:
//     Deterministic given the same account state; the generated
//     reservation identity is not deterministic across retries.
//   Idempotency and retry:
//     Logical identity is the account and amount pair; a retry with the
//     same pair returns the existing hold for its configured key lifetime.
//   Reconciliation and compensation:
//     An expired, uncaptured hold is released automatically; no manual
//     compensation step exists for this atom.
//   Security and privacy:
//     The account identity is a capability-scoped reference and is never
//     logged alongside balance details.
//   Dependencies and bindings:
//     None: this fixture depends on nothing external.
//   Complexity and limits:
//     Bounded to one hold per call; no loop, no recursion.
//   Examples:
//     - Reserving 500 minor units against an account with sufficient
//       balance is the representative use.
//     - Reserving zero is a non-example; the caller must request at least
//       one minor unit.
//   Verification:
//     Covered by a real-storage integration test asserting exactly one
//     hold row per account under concurrent reservation attempts.
//   Retrieval concepts:
//     Funds hold, balance reservation, checkout lock.
func ReserveFundsForCheckout(amount int) (string, error) {
	return "reservation", nil
}
`

func findProducedFunctionNamed(t *testing.T, functions []producedFunction, name string) producedFunction {
	t.Helper()
	for _, function := range functions {
		if function.Name == name {
			return function
		}
	}
	t.Fatalf("no produced function named %q among %d parsed", name, len(functions))
	return producedFunction{}
}

// TestR38SPINE003_VerificationAndRegistrationConsumeTheSameReviewedIdentity
// drives the exact production parse both paths use --
// readProducedFunctions, which agent_stage_recall.go's
// recallKnownAtomsWithCandidates calls for registration and which
// agent_stage_completeness.go/agent_stage_delivery.go's contract checks
// call (through producedFunctionCache) for verification -- as two
// independent invocations over an unchanged worktree, and asserts
// AssertSameReviewedIdentity holds: the SemanticIdentity,
// DocumentationIdentity, and atomdoc.ContractHash either path would compute
// for the same declaration are bit-for-bit equal, not merely assumed to be.
func TestR38SPINE003_VerificationAndRegistrationConsumeTheSameReviewedIdentity(t *testing.T) {
	worktree := recallWorktree(t, atomRegistrationFixtureSource)

	verificationParse, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("verification-side parse: %v", err)
	}
	registrationParse, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("registration-side parse: %v", err)
	}

	verificationFunction := findProducedFunctionNamed(t, verificationParse, "ReserveFundsForCheckout")
	registrationFunction := findProducedFunctionNamed(t, registrationParse, "ReserveFundsForCheckout")

	if verificationFunction.SemanticIdentity == "" {
		t.Fatal("the fixture's schema-v1 atom comment should have produced a non-empty SemanticIdentity")
	}

	if err := AssertSameReviewedIdentity(
		"ReserveFundsForCheckout", verificationFunction, registrationFunction,
	); err != nil {
		t.Fatalf("verification and registration must consume the same reviewed identity over an "+
			"unchanged worktree, got: %v", err)
	}

	// The strongest form of "same identity": the actual hashes, not just the
	// two producedFunction values, are asserted equal.
	verificationHash := reviewedContractIdentityOf(verificationFunction).ContractHash
	registrationHash := reviewedContractIdentityOf(registrationFunction).ContractHash
	if verificationHash.IsZero() {
		t.Fatal("a documented atom must not yield a zero contract hash")
	}
	if verificationHash != registrationHash {
		t.Fatalf("contract hash diverged: verification=%s registration=%s",
			verificationHash.String(), registrationHash.String())
	}
}

// TestR38SPINE003_DivergentWorktreeReadBetweenTheTwoPathsIsCaught is the
// PROVE DISCRIMINATION half: it reads the worktree once (standing in for
// verification's parse), then overwrites the same declaration's
// //codeflux:atom comment -- only the Purpose field's wording changes, the
// declaration itself does not -- and reads again (standing in for
// registration's later parse, after a write like enrichVerifiedWork's has
// landed between the two). AssertSameReviewedIdentity must refuse, naming
// semantic_identity, rather than silently accept two different reviewed
// identities for what registration would still call the same atom.
func TestR38SPINE003_DivergentWorktreeReadBetweenTheTwoPathsIsCaught(t *testing.T) {
	worktree := recallWorktree(t, atomRegistrationFixtureSource)

	verificationParse, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("verification-side parse: %v", err)
	}
	verificationFunction := findProducedFunctionNamed(t, verificationParse, "ReserveFundsForCheckout")

	// A write lands between the two reads, exactly as enrichVerifiedWork
	// (atom_documentation_derive.go) writes the reviewed //codeflux:atom
	// comment after the checkpoint verification, and before a later parse
	// sees it.
	if err := os.WriteFile(
		filepath.Join(worktree, "reserve", "funds.go"),
		[]byte(reviewedIdentityMutatedFixtureSource), 0o600,
	); err != nil {
		t.Fatal(err)
	}

	registrationParse, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("registration-side parse: %v", err)
	}
	registrationFunction := findProducedFunctionNamed(t, registrationParse, "ReserveFundsForCheckout")

	if verificationFunction.SemanticIdentity == registrationFunction.SemanticIdentity {
		t.Fatal("the fixture mutation must change SemanticIdentity, or this test proves nothing")
	}

	err = AssertSameReviewedIdentity("ReserveFundsForCheckout", verificationFunction, registrationFunction)
	var mismatch *ReviewedIdentityMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("expected a ReviewedIdentityMismatchError once the two reads straddle a comment "+
			"rewrite, got: %v", err)
	}
	if mismatch.Field != "semantic_identity" {
		t.Fatalf("expected the semantic_identity field to be named first, got %q (%v)", mismatch.Field, mismatch)
	}
	if mismatch.VerificationValue == mismatch.RegistrationValue {
		t.Fatalf("mismatch error must carry the two different values, got identical %q", mismatch.VerificationValue)
	}
}
