package transport

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-051. The renderers are where a half-wired kind shows up as "Memory
// artifact" and an empty detail panel: both switches have a default arm, so a
// kind missing from them compiles and stores and then reads as nothing.

func newKindContents(t *testing.T) map[string]domain.MemoryArtifactContent {
	t.Helper()
	repository, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	origin, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	rule, err := domain.NewMechanicalRuleMemoryContent(domain.MechanicalRuleContent{
		Repository: repository, PredicateKind: "repository-match",
		PredicateJSON:     `{"path_glob":"migrations/**"}`,
		StatementRedacted: "A rebuilt table recreates every trigger it dropped.",
		Mode:              domain.MechanicalRuleModeWarn,
		Binding:           domain.RevisionBinding{Known: true, ExactRevision: "0123456789abcdef"},
	})
	if err != nil {
		t.Fatal(err)
	}
	routing, err := domain.NewRoutingEvidenceMemoryContent(domain.RoutingEvidenceContent{
		Repository: repository, RoutingKey: "schema-widening/medium",
		ProjectionVersion: "v1", RungObserved: "rung-2",
		ReachedBy: domain.RoutingEvidenceClimbed, Attempts: 2, Accepted: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	pattern, err := domain.NewAdvisoryPatternMemoryContent(domain.AdvisoryPatternContent{
		Repository: repository, IndexedGate: "end-to-end-tests",
		StatementRedacted: "An empty input is the case the example never covers.",
		OriginHypothesis:  origin,
		PromotedVia:       domain.AdvisoryPatternPromotedByCorroboration,
	})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]domain.MemoryArtifactContent{
		"mechanical rule": rule, "routing evidence": routing, "advisory pattern": pattern,
	}
}

// TestMEM051_EveryNewKindSummarizesAsItself.
func TestMEM051_EveryNewKindSummarizesAsItself(t *testing.T) {
	for name, content := range newKindContents(t) {
		summary := SummarizeMemoryArtifactContent(content)
		if summary == "" || summary == "Memory artifact" {
			t.Errorf("%s: summary = %q, which is the fallback for a kind nobody wired", name, summary)
		}
	}
}

// TestMEM051_EveryNewKindDescribesItself.
func TestMEM051_EveryNewKindDescribesItself(t *testing.T) {
	for name, content := range newKindContents(t) {
		fields := DescribeMemoryArtifactContent(content)
		if len(fields) == 0 {
			t.Errorf("%s: no fields, so the detail panel renders empty", name)
		}
	}
}

// TestMEM051_AMechanicalRuleNeverRendersItsModeWithoutTheEvidence.
//
// "enforce" on its own reads as a decision somebody made. Shown beside the
// replay counters it reads as what it is -- a threshold that was cleared -- and
// a reader can tell the difference between a rule that earned it and one that
// was configured.
func TestMEM051_AMechanicalRuleNeverRendersItsModeWithoutTheEvidence(t *testing.T) {
	content := newKindContents(t)["mechanical rule"]
	fields := DescribeMemoryArtifactContent(content)
	var sawMode, sawReplays bool
	for _, field := range fields {
		switch field.Label {
		case "Mode":
			sawMode = true
		case "Replayed against":
			sawReplays = true
		}
	}
	if sawMode && !sawReplays {
		t.Fatal("the mode is rendered with nothing beside it to show what earned it")
	}
	if !sawMode {
		t.Fatal("a mechanical rule renders without its mode")
	}
}

// TestMEM051_RoutingEvidenceNamesItsProjectionVersionToAReader.
//
// Without it a reader comparing two observations cannot tell whether they are
// comparable at all, which is the exact mistake MEM-023 refuses to make in code.
func TestMEM051_RoutingEvidenceNamesItsProjectionVersionToAReader(t *testing.T) {
	fields := DescribeMemoryArtifactContent(newKindContents(t)["routing evidence"])
	rendered := make([]string, 0, len(fields))
	for _, field := range fields {
		rendered = append(rendered, field.Label+"="+field.Value)
	}
	joined := strings.Join(rendered, " ")
	if !strings.Contains(joined, "Projection version") {
		t.Fatalf("routing evidence rendered without its projection version: %s", joined)
	}
}
