package coordinator

import "testing"

func TestLAD054_LadderSelectorUsesAnExactRungNumber(t *testing.T) {
	rung, selected, err := parseLadderOnlyRung("20", 250)
	if err != nil || !selected || rung != 20 {
		t.Fatalf("exact rung selection = (%d, %t, %v)", rung, selected, err)
	}
	if _, selected, err := parseLadderOnlyRung("", 250); err != nil || selected {
		t.Fatalf("empty selection = (%t, %v), want whole ladder", selected, err)
	}
	for _, invalid := range []string{"0", "251", "20_", "rung-20"} {
		if _, _, err := parseLadderOnlyRung(invalid, 250); err == nil {
			t.Errorf("selector %q was accepted", invalid)
		}
	}
}
