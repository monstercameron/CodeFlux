package coordinator

import "testing"

func TestLAD025_UnrelatedExitDoesNotHandleDiscardedStdout(t *testing.T) {
	main := producedFunction{
		Name:             "main",
		Effects:          []string{"fmt.Println", "os.Exit"},
		DiscardedEffects: []string{"fmt.Println", "os.Exit"},
	}
	findings := mainReportsAndExits(main, nil)
	if len(findings) != 1 {
		t.Fatalf("findings = %v, want one discarded-stdout defect", findings)
	}
}

func TestLAD025_CheckedStdoutResultIsNotFlagged(t *testing.T) {
	main := producedFunction{
		Name: "main", Effects: []string{"fmt.Println", "os.Exit"},
		DiscardedEffects: []string{"os.Exit"},
	}
	if findings := mainReportsAndExits(main, nil); len(findings) != 0 {
		t.Fatalf("checked stdout write was flagged: %v", findings)
	}
}
