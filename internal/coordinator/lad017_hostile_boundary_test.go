package coordinator

import (
	"strings"
	"testing"
)

func TestLAD017_HostileRepairPreservesDecidedHelperContracts(t *testing.T) {
	instruction := hostileInputInstruction([]string{
		"./cmd/tool given an unintended value: accepted it, printed nothing, and exited 0",
	}, true)
	for _, wanted := range []string{
		"obligation of the built command",
		"preserve that helper contract",
		"executable boundary",
		"Run the whole suite",
	} {
		if !strings.Contains(instruction, wanted) {
			t.Errorf("hostile repair does not say %q:\n%s", wanted, instruction)
		}
	}
	for _, forbidden := range []string{"CSV", "empty input", "csvstats", "execute"} {
		if strings.Contains(instruction, forbidden) {
			t.Errorf("hostile repair overfits the observed rung with %q:\n%s",
				forbidden, instruction)
		}
	}
}
