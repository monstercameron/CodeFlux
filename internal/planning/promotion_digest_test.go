package planning

import (
	"strings"
	"testing"
)

// PIPE-148d. PromoteVerification slices the evidence digest to twelve
// characters to build the promoted node's identity, with no length check. A
// short stored value panicked with an out-of-range slice -- inside a storage
// transaction, which turns a bad row into a crashed run rather than a typed
// refusal somebody can act on.

func TestPIPE148d_AMalformedDigestIsRefusedRatherThanPanicking(t *testing.T) {
	for name, digest := range map[string]string{
		"empty":              "",
		"too short to slice": "abc",
		"exactly eleven":     "0123456789a",
		"one short of full":  strings.Repeat("a", 63),
		"one past full":      strings.Repeat("a", 65),
		"uppercase hex":      strings.Repeat("A", 64),
		"not hex at all":     strings.Repeat("z", 64),
	} {
		t.Run(name, func(t *testing.T) {
			// The refusal must come from the digest check, before anything
			// slices it. A panic here is the defect; a different error is
			// acceptable only if it still refuses.
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("digest %q panicked instead of returning an error: %v", digest, recovered)
				}
			}()
			if valid := validPromotionDigest(digest); valid {
				t.Fatalf("digest %q was accepted as a sha256", digest)
			}
		})
	}
}

func TestPIPE148d_AWellFormedDigestIsAccepted(t *testing.T) {
	for _, digest := range []string{
		strings.Repeat("a", 64),
		strings.Repeat("0", 64),
		strings.Repeat("f", 64),
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	} {
		if !validPromotionDigest(digest) {
			t.Fatalf("a well-formed digest was refused: %q", digest)
		}
	}
}

// TestPIPE148d_PromoteVerificationRefusesBeforeItSlices drives the real entry
// point, so the guard is shown to sit ahead of the slice rather than merely
// existing somewhere in the package.
func TestPIPE148d_PromoteVerificationRefusesBeforeItSlices(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("PromoteVerification panicked on a short digest: %v", recovered)
		}
	}()
	_, err := PromoteVerification(Graph{}, TrustedEvidence{
		ID: "evidence", SHA256: "short", OracleClass: OracleAcceptance,
		RuleID: "promote-exact-acceptance", RuleVersion: "v1",
		SourceNodeID: "node",
	})
	if err == nil {
		t.Fatal("a short digest was accepted")
	}
}
