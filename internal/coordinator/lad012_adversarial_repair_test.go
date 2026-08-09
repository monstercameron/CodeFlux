package coordinator

import "testing"

func TestLAD012_AdversarialFailureRemainsRepairableAfterEarlierRounds(t *testing.T) {
	for rounds := 0; rounds < 10; rounds++ {
		if !shouldAskForAdversarialRepair(rounds) {
			t.Fatalf("adversarial repair disabled after %d earlier ask(s)", rounds)
		}
	}
	if !regressionProneGates["adversarial"] {
		t.Fatal("repeated adversarial regression will not trigger convergence escalation")
	}
}
