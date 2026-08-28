package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

func TestRung50ScreeningSelectsComplexAlgorithmDepthWithoutPersistence(t *testing.T) {
	body := "Write a command-line program that reads a count N, then N patterns one per line, then a line holding a single question mark, then one line of text. Build an Aho-Corasick automaton with failure links and scan the text once."
	analysis, err := AnalyzeTaskRequirement(body)
	if err != nil {
		t.Fatal(err)
	}
	facts := deterministicRequirementRiskFacts(body, analysis)
	for _, dimension := range []planning.RiskDimension{planning.RiskState, planning.RiskInteraction, planning.RiskPerformance, planning.RiskNovelAlgorithm} {
		if !facts[dimension] {
			t.Fatalf("Rung 50 did not establish %s", dimension)
		}
	}
	for _, dimension := range []planning.RiskDimension{planning.RiskPersistence, planning.RiskEffects, planning.RiskConcurrency, planning.RiskSecurity} {
		if facts[dimension] {
			t.Fatalf("Rung 50 spuriously established %s", dimension)
		}
	}
}
