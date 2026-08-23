package coordinator

import (
	"strings"
	"testing"
)

// --- PIPE-151bd: the raw oracle selects when typing cannot ---
//
// Rung 157's planner audit: three plausible sol interface inventories were
// refused by the typed matcher with one unactionable sentence, the
// identical-rejection breaker fired, and the whole cascade was traded for
// typing polish. These tests pin the fallback's shape: strict typing first,
// raw-oracle selection second, and a rejection that names each surface's
// exclusion.

// rung157ShapedSurface is the shape sol actually produced on the audited
// turn 3: a CLI surface, no inputs, several opaque stdout outputs, against
// a transcript whose lines cannot be typed one-to-one against them.
func rung157ShapedSurface() interfaceAnswer {
	return interfaceAnswer{ID: "if-program-run", Kind: "cli", Outputs: []interfaceOutputAnswer{
		{ID: "out-create-line", Channel: "stdout", Domain: "opaque-string"},
		{ID: "out-rotate-line", Channel: "stdout", Domain: "opaque-string"},
		{ID: "out-revoke-line", Channel: "stdout", Domain: "opaque-string"},
	}}
}

func TestPIPE151bd_RawOracleRescuesAnUntypableTranscript(t *testing.T) {
	example := acceptanceExample{
		Expected: "created k1\nok\nrotated k1\nok\nrevoked k1\ndenied",
	}
	item := rung157ShapedSurface()
	if _, ok := acceptanceCandidate(example, item); ok {
		t.Fatal("the strict typed pass should refuse this transcript; the " +
			"fixture no longer reproduces the rung-157 shape")
	}
	candidates := rawOracleAcceptanceCandidates(example, []interfaceAnswer{item})
	if len(candidates) != 1 {
		t.Fatalf("raw-oracle candidates = %d, want 1", len(candidates))
	}
	vector := candidates[0]
	if vector.RawOutput == nil || !vector.RawOutput.ExactOracle ||
		vector.RawOutput.Value != example.Expected {
		t.Fatalf("the raw oracle must carry the exact transcript: %+v", vector.RawOutput)
	}
	if len(vector.OutputBindings) != 0 {
		t.Fatalf("a fallback vector must not invent typed bindings: %+v",
			vector.OutputBindings)
	}
}

func TestPIPE151bd_TheFallbackStillGuardsTheOracle(t *testing.T) {
	example := acceptanceExample{Expected: "created k1"}
	noStdout := interfaceAnswer{ID: "if-silent", Kind: "cli", Outputs: []interfaceOutputAnswer{
		{ID: "out-log", Channel: "stderr", Domain: "opaque-string"},
	}}
	if got := rawOracleAcceptanceCandidates(example, []interfaceAnswer{noStdout}); len(got) != 0 {
		t.Fatalf("a surface with no stdout output must not carry a stdout oracle: %v", got)
	}
	stdinExample := acceptanceExample{Stdin: "4\n", Expected: "8"}
	noGrammar := rung157ShapedSurface()
	if got := rawOracleAcceptanceCandidates(stdinExample, []interfaceAnswer{noGrammar}); len(got) != 0 {
		t.Fatalf("stdin without exactly one grammar must still exclude: %v", got)
	}
}

func TestPIPE151bd_TheRejectionNamesEverySurfaceExclusion(t *testing.T) {
	example := acceptanceExample{Expected: "created k1"}
	surfaces := []interfaceAnswer{
		{ID: "if-silent", Kind: "cli", Outputs: []interfaceOutputAnswer{
			{ID: "out-log", Channel: "stderr", Domain: "opaque-string"}}},
		rung157ShapedSurface(),
	}
	diagnosis := acceptanceMatchDiagnosis(example, surfaces)
	if !strings.Contains(diagnosis, "if-silent") ||
		!strings.Contains(diagnosis, "no stdout output") {
		t.Fatalf("the stdout-less surface's exclusion is unnamed:\n%s", diagnosis)
	}
	if !strings.Contains(diagnosis, "if-program-run") {
		t.Fatalf("every surface must appear in the diagnosis:\n%s", diagnosis)
	}
	if empty := acceptanceMatchDiagnosis(example, nil); !strings.Contains(empty, "no interface surfaces") {
		t.Fatalf("an empty inventory needs its own instruction: %s", empty)
	}
}

// TestPIPE151bd_TheApplyLoopFallsBackBeforeRejecting walks the source: the
// fallback must sit between the typed pass and the rejection, and the
// rejection must carry the diagnosis. Only the source can hold this
// ordering.
func TestPIPE151bd_TheApplyLoopFallsBackBeforeRejecting(t *testing.T) {
	source := readCoordinatorSource(t, "adaptive_planning.go")
	typed := strings.Index(source, "vector, ok := acceptanceCandidate(example, item)")
	fallback := strings.Index(source, "candidates = rawOracleAcceptanceCandidates(example, answer.Interfaces)")
	diagnosis := strings.Index(source, "acceptanceMatchDiagnosis(example, answer.Interfaces)")
	if typed < 0 || fallback < 0 || diagnosis < 0 {
		t.Fatal("the typed pass, the raw-oracle fallback, or the diagnosis " +
			"is gone from applyInterfacePhaseAnswer (PIPE-151bd)")
	}
	if !(typed < fallback && fallback < diagnosis) {
		t.Fatalf("the fallback must run after the typed pass and before the "+
			"rejection: typed=%d fallback=%d diagnosis=%d", typed, fallback, diagnosis)
	}
}
