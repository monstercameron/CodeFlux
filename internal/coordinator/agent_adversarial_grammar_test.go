package coordinator

import "testing"

func TestOutputGrammarProbeFindsInjectedAndReservedRecords(t *testing.T) {
	hostile := hostileRun{
		name:                  "structured-text control values",
		forbiddenLinePrefixes: []string{"CODEFLUX_INJECTED_LINE"},
		maximumLinePrefixes:   map[string]int{"TOTAL ": 1},
	}
	output := "TOTAL 2\nsafe\nCODEFLUX_INJECTED_LINE 1\nTOTAL 6\n"
	findings := outputGrammarFindings("./report", hostile, output, true)
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want injection and collision: %v", len(findings), findings)
	}
}

func TestOutputGrammarProbeAllowsEscapedDataAndOneSummary(t *testing.T) {
	hostile := hostileRun{
		name:                  "structured-text control values",
		forbiddenLinePrefixes: []string{"CODEFLUX_INJECTED_LINE"},
		maximumLinePrefixes:   map[string]int{"TOTAL ": 1},
	}
	output := `"safe\nCODEFLUX_INJECTED_LINE" 1` + "\nTOTAL 1\n"
	if findings := outputGrammarFindings("./report", hostile, output, true); len(findings) != 0 {
		t.Fatalf("escaped field was rejected: %v", findings)
	}
}
