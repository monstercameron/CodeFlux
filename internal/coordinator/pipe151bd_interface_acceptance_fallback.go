package coordinator

import (
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/planning"
)

// The interface-frontier acceptance fallback (PIPE-151bd).
//
// Rung 157's planner audit reproduced the rung-154 failure in isolation:
// three sol interface inventories in a row — two HTTP-API shaped, one CLI
// with stdout outputs, each individually plausible — were rejected with the
// same unactionable sentence, "acceptance 1 matches 0 interface surfaces;
// exact typed compatibility must select one", and the identical-rejection
// breaker then abandoned the cascade. Two defects compound there:
//
//  1. OVER-STRICTNESS AGAINST THE CODE'S OWN CONTRACT. acceptanceCandidate
//     refuses a surface outright when the TYPED output bindings cannot be
//     derived (record split, grounding, framing ordinals), yet the graph's
//     own validator accepts a vector carrying only the raw stdout oracle —
//     and the matcher's own comment says the raw bytes ARE the oracle and
//     typed bindings only explain them. A transcript that cannot be typed
//     is a reason to keep the raw oracle, not to reject the phase.
//
//  2. AN UNACTIONABLE REJECTION. The model was told a count, not a cause.
//     It cannot know whether to add a stdout output, drop a second grammar,
//     or renumber argv positions, so every retry is a fresh guess — which
//     is exactly the shape the breaker exists to stop paying for.
//
// The strict typed pass stays first and unchanged: when typed bindings can
// be derived they are, and every deliberate strictness its tests pin still
// holds. Only when it selects NOTHING does the fallback run, and only the
// checks that guard the ORACLE itself (input compatibility, a stdout
// output, a parseable stdin grammar) guard the fallback.

// rawOracleAcceptanceCandidates builds raw-oracle-only vectors for the
// surfaces whose oracle-bearing shape matches the example, skipping typed
// output bindings entirely. A vector with RawOutput and no OutputBindings
// is first-class downstream (planning.Graph validation accepts it), so a
// fallback selection promotes with the same authority — the acceptance is
// still judged over the exact transcript bytes.
func rawOracleAcceptanceCandidates(
	example acceptanceExample,
	interfaces []interfaceAnswer,
) []planning.InterfaceAcceptanceVector {
	var candidates []planning.InterfaceAcceptanceVector
	for _, item := range interfaces {
		vector, ok := rawOracleAcceptanceCandidate(example, item)
		if ok {
			candidates = append(candidates, vector)
		}
	}
	return candidates
}

// rawOracleAcceptanceCandidate is one surface's fallback check: everything
// acceptanceCandidate requires of the oracle, nothing it requires of the
// typed explanation.
func rawOracleAcceptanceCandidate(
	example acceptanceExample,
	item interfaceAnswer,
) (planning.InterfaceAcceptanceVector, bool) {
	vector := planning.InterfaceAcceptanceVector{SurfaceID: item.ID}
	if !acceptanceInputCompatible(example, item) {
		return planning.InterfaceAcceptanceVector{}, false
	}
	appendArgvBindings(&vector, example, item)
	if example.Stdin != "" {
		if len(item.Grammars) != 1 {
			return planning.InterfaceAcceptanceVector{}, false
		}
		records, err := parseStdinAcceptance(example.Stdin, item)
		if err != nil {
			return planning.InterfaceAcceptanceVector{}, false
		}
		vector.RawInput = &planning.InterfaceAcceptanceRawInput{
			Transport: planning.TransportStdin, GrammarID: item.Grammars[0].ID,
			Value: example.Stdin, FullyConsumed: true, Records: records,
		}
	}
	hasStdout := false
	for _, output := range item.Outputs {
		if output.Channel == "stdout" {
			hasStdout = true
			break
		}
	}
	if !hasStdout {
		return planning.InterfaceAcceptanceVector{}, false
	}
	expectedBytes, expectedTerminator := acceptanceExpectedBytes(example)
	vector.RawOutput = &planning.InterfaceAcceptanceRawOutput{Channel: "stdout", Value: example.Expected,
		Bytes: expectedBytes, Terminator: expectedTerminator, ExactOracle: true}
	return vector, true
}

// acceptanceMatchDiagnosis names, per surface, the first check that
// excluded it — so a rejected turn tells the model what to CHANGE rather
// than how many things failed. Three identical guesses under the old
// sentence cost three provider turns and the whole cascade.
func acceptanceMatchDiagnosis(
	example acceptanceExample,
	interfaces []interfaceAnswer,
) string {
	if len(interfaces) == 0 {
		return "no interface surfaces were declared at all; declare the one surface the acceptance example exercises"
	}
	var lines []string
	for _, item := range interfaces {
		lines = append(lines, "- "+item.ID+": "+acceptanceSurfaceExclusion(example, item))
	}
	return strings.Join(lines, "\n")
}

// acceptanceSurfaceExclusion explains one surface's exclusion, or states
// that it matched.
func acceptanceSurfaceExclusion(example acceptanceExample, item interfaceAnswer) string {
	if _, ok := acceptanceCandidate(example, item); ok {
		return "matches; if another surface also matches, exactly one must remain compatible with this example"
	}
	if !acceptanceInputCompatible(example, item) {
		// The compatibility probe ends by parsing the example's stdin under
		// the declared grammar, so a grammar-level parse failure used to be
		// reported as an argv/stdin ALIGNMENT problem -- run 2 of the first
		// live rung-5 cascade (2026-08-27) alternated on exactly that masked
		// message. When the stdin half is present, name the parse error.
		if example.Stdin != "" && len(item.Grammars) == 1 {
			if _, err := parseStdinAcceptance(example.Stdin, item); err != nil {
				return "the example's stdin does not parse under the declared grammar: " + err.Error()
			}
		}
		return fmt.Sprintf(
			"its declared inputs are incompatible with the example (%d argv argument(s), stdin present: %v); align argv positions and stdin declarations with how the example invokes the program",
			len(example.Arguments), example.Stdin != "")
	}
	if example.Stdin != "" && len(item.Grammars) != 1 {
		return fmt.Sprintf(
			"the example supplies stdin but the surface declares %d grammar(s); declare exactly one stdin grammar",
			len(item.Grammars))
	}
	if example.Stdin != "" {
		if _, err := parseStdinAcceptance(example.Stdin, item); err != nil {
			return "the example's stdin does not parse under the declared grammar: " + err.Error()
		}
	}
	stdout := 0
	for _, output := range item.Outputs {
		if output.Channel == "stdout" {
			stdout++
		}
	}
	if stdout == 0 {
		return "it declares no stdout output, and the acceptance transcript is stdout; declare the stdout output(s) the program prints"
	}
	return fmt.Sprintf(
		"the expected transcript could not be typed against its %d stdout output(s) (record split, grounding, or value shape); the raw transcript remains the oracle, so this surface is eligible for raw-oracle selection when no typed match exists",
		stdout)
}
