package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// Every rung requirement in the ladder must mint feasible semantic
// obligations for the canonical answer shape the interface prompt instructs
// the model to produce: one command surface, one logical output per
// acceptance record grounded by exactly that record's line, and one deferred
// semantic carrying the requirement's own opening clause. Rung 150 spent
// four paid cold runs discovering one-per-run compositions the rules could
// not express; this sweep is the anti-overfitting regression -- a claim over
// the whole 250-rung family, not another per-rung fixture -- and a new rung
// or a new completeness rule that starves any member fails here for free.
func TestEveryLadderRungMintsFeasibleSemanticObligations(t *testing.T) {
	for _, program := range ladderRungs() {
		t.Run(program.name, func(t *testing.T) {
			requirement := program.requirement + program.acceptanceBlock()
			seed, err := planning.NewSeed(planning.SeedInput{GraphID: "family-feasibility", RepositoryRevision: "repo", RequirementRevision: 1, RequirementBody: requirement, RequirementSHA256: textSHA(requirement)})
			if err != nil {
				t.Fatal(err)
			}
			updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
			for index := range updates {
				updates[index].State, updates[index].Screened, updates[index].Confidence = planning.EvidenceAbsent, true, 100
				updates[index].Evidence, updates[index].ContentSHA256, updates[index].RuleVersion = "family sweep screening", textSHA("family sweep screening"), "family-sweep-v1"
			}
			frontier, err := planning.ApplyTrustedScreenings(seed, updates)
			if err != nil {
				t.Fatal(err)
			}
			answer := normalizeInterfaceUncertainty(requirement, canonicalRungAnswer(program))
			proposed, err := applyInterfacePhaseAnswer(frontier, answer)
			if err != nil {
				t.Fatalf("canonical interface for %q is not admissible: %v", program.name, err)
			}
			node := proposed.Nodes[len(proposed.Nodes)-1]
			if node.Interface == nil {
				t.Fatalf("canonical interface node missing for %q", program.name)
			}
			catalog := planning.InterfaceSemanticCatalog(node.ID, *node.Interface)
			if starved := planning.SemanticObligationInfeasibilities(catalog); len(starved) > 0 {
				t.Fatalf("rung %q mints unsatisfiable semantic obligations: %s", program.name, strings.Join(starved, "; "))
			}
		})
	}
}

// canonicalRungAnswer is the minimal well-formed interface the prompts
// instruct: per-record stdout outputs grounded by their own acceptance
// record lines (collapsing to one transcript output when records repeat),
// and one deferred semantic quoting the requirement's opening sentence so an
// inputless command still has an authenticated fact to flow from.
func canonicalRungAnswer(program generatedProgram) interfacePhaseAnswer {
	records := strings.Split(strings.ReplaceAll(strings.TrimRight(program.expected, "\n"), "\r\n", "\n"), "\n")
	unique := map[string]bool{}
	distinct := true
	for _, record := range records {
		distinct = distinct && !unique[record] && record != ""
		unique[record] = true
	}
	opening := program.requirement
	if cut := strings.IndexAny(opening, ".!?"); cut > 0 {
		opening = opening[:cut+1]
	}
	surface := interfaceAnswer{ID: "if-command", Kind: "cli"}
	for index := range program.arguments {
		surface.Inputs = append(surface.Inputs, interfaceInputAnswer{
			ID: "in-arg-" + string(rune('a'+index%26)) + string(rune('a'+(index/26)%26)), Name: "argument", Transport: "argv", Position: int32(index),
			Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
			Evidence: []string{opening},
		})
	}
	if program.stdin != "" {
		surface.Inputs = append(surface.Inputs, interfaceInputAnswer{
			ID: "in-stdin-line", Name: "input line", Transport: "stdin", Position: -1,
			Cardinality: "variadic", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
			Evidence: []string{opening},
		})
		surface.Grammars = []interfaceGrammarAnswer{{
			ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", FinalTerminatorPolicy: "unspecified",
			Evidence: []string{opening},
			Segments: []interfaceGrammarSegmentAnswer{{
				ID: "segment-lines", Order: 0, Cardinality: "variadic", OccurrencePolicy: "zero-or-more",
				InputIDs: []string{"in-stdin-line"}, FieldDelimiter: "none", RecordDelimiter: "line",
				Termination: "eof", Evidence: []string{opening},
			}},
		}}
	}
	if distinct && len(records) > 1 {
		for index, record := range records {
			surface.Outputs = append(surface.Outputs, interfaceOutputAnswer{
				ID: "out-record-" + string(rune('a'+index%26)) + string(rune('a'+(index/26)%26)), Channel: "stdout", Domain: "opaque-string",
				Cardinality: "required-one", Framing: "single-line", Condition: "step outcome",
				AdditionalOutputPolicy: "unspecified", TerminatorPolicy: "unspecified", Evidence: []string{record},
			})
		}
	} else {
		surface.Outputs = append(surface.Outputs, interfaceOutputAnswer{
			ID: "out-transcript", Channel: "stdout", Domain: "opaque-string",
			Cardinality: "required-one", Framing: "process transcript", Condition: "success",
			AdditionalOutputPolicy: "unspecified", TerminatorPolicy: "unspecified", Evidence: []string{program.expected},
		})
	}
	surface.DeferredSemantics = []interfaceDeferredSemanticAnswer{{
		ID: "semantic-command-contract", Statement: "the command's requested behavior", Evidence: []string{opening},
	}}
	return interfacePhaseAnswer{Evidence: opening, Interfaces: []interfaceAnswer{surface}}
}
