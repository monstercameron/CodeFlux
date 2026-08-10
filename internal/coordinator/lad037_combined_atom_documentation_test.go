package coordinator

import "testing"

func TestLAD037_ExistingDebtDefersAtomDocumentation(t *testing.T) {
	if documentationRefinementAvailable(true, 0) {
		t.Fatal("documentation must not be bundled into active correctness repair")
	}
	if !documentationRefinementAvailable(false, 0) {
		t.Fatal("documentation fallback must remain available after correctness closes")
	}
}

func TestLAD037_AtomDocumentationRemainsOneTime(t *testing.T) {
	if documentationRefinementAvailable(false, 1) {
		t.Fatal("atom registration documentation must remain limited to one round")
	}
}
