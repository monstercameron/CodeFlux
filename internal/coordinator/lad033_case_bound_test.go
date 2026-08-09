package coordinator

import "testing"

func TestLAD033_CasesAreBoundedToOnePerClass(t *testing.T) {
	cases := append(casesForType("string"), casesForType("int")...)
	bounded := boundedCasesPerFunction(cases)
	if len(bounded) > 6 {
		t.Fatalf("bounded cases = %d, want at most 6", len(bounded))
	}
	seen := map[caseClass]bool{}
	for _, candidate := range bounded {
		if seen[candidate.Class] {
			t.Fatalf("class %s appears more than once: %v", candidate.Class, bounded)
		}
		seen[candidate.Class] = true
	}
}

func TestLAD033_BranchRelevantExtremeClassRemains(t *testing.T) {
	bounded := boundedCasesPerFunction(casesForType("int"))
	for _, candidate := range bounded {
		if candidate.Class == casePathological {
			return
		}
	}
	t.Fatal("the bounded integer ladder lost its pathological boundary class")
}
