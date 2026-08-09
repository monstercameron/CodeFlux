package coordinator

import "testing"

func TestLAD037_ExistingDebtDoesNotSuppressOneTimeAtomDocumentation(t *testing.T) {
	if !documentationRefinementAvailable(true, 0) {
		t.Fatal("ordinary deterministic debt must not force a documentation-only attempt")
	}
}

func TestLAD037_AtomDocumentationRemainsOneTime(t *testing.T) {
	if documentationRefinementAvailable(false, 1) {
		t.Fatal("atom registration documentation must remain limited to one round")
	}
}
