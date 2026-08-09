package coordinator

import (
	"context"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/retrieval/recallkey"
	"codeflux.dev/codeflux/internal/storage"
)

// TestPIPE050RegisteredSourceIsAvailableBeforeTheFirstWrite proves the
// pre-work payload is executable source bound by the same exact contract key
// final recall uses, not merely prose saying an atom exists.
func TestPIPE050RegisteredSourceIsAvailableBeforeTheFirstWrite(t *testing.T) {
	artifactID, err := domain.NewArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	source := "package prior\n\n" + declaredAtomComment("Sum", "None: this fixture has no external effect.") +
		"func Sum(values []int) int {\n" +
		"\ttotal := 0\n\tfor _, value := range values { total += value }\n" +
		"\treturn total\n}\n"
	functions, err := parseKnownContracts(source)
	if err != nil || len(functions) != 1 {
		t.Fatalf("parse source: functions=%v err=%v", functions, err)
	}
	semanticIdentity := functions[0].SemanticIdentity
	if semanticIdentity == "" {
		t.Fatal("valid atom documentation produced no semantic identity")
	}
	documentationIdentity := functions[0].DocumentationIdentity
	if documentationIdentity == "" {
		t.Fatal("valid atom documentation produced no normalized document identity")
	}
	hash := recallkey.ComputeContractHash(normalizeWantedContract(functions[0])).String()
	indexed := indexReusableFunctionSources([]storage.Artifact{{
		ID: artifactID, Content: []byte(source),
	}})
	if len(indexed[documentationIdentity]) != 1 {
		t.Fatalf("document identity %s indexed as %#v", documentationIdentity, indexed[documentationIdentity])
	}
	got := indexed[documentationIdentity][0]
	if got.name != "Sum" || got.artifactID != artifactID.String() ||
		got.contractHash != hash || !strings.Contains(got.source, "func Sum(values []int) int") {
		t.Fatalf("reusable source = %#v", got)
	}
	if strings.Contains(got.source, "Codeflux atom documentation") {
		t.Fatalf("reusable implementation repeated its documentation: %q", got.source)
	}
}

// TestPIPE053ReusableSourceReachesPlanningAndImplementationContext keeps the
// preflight from being moved back behind generation: the planner receives the
// same registry-bound context item the implementation loop will receive.
func TestPIPE053ReusableSourceReachesPlanningAndImplementationContext(t *testing.T) {
	flight := memoryPreflight{candidates: 1, presented: []presentedMemory{{
		name: "Sum", purpose: "Sum a sequence of integers.",
		why: "deterministic terms discovered it", applicable: "integer totals",
		avoid: "overflow-sensitive arithmetic", use: "returns the total",
		assurance: "verified", source: "func Sum(values []int) int { return 0 }",
		artifactID: "art_prior", revisionID: "adr_prior",
		contractHash: strings.Repeat("a", 64),
	}}}
	items := flight.contextItems()
	if len(items) != 2 || items[0].Path != "verified-reusable-atoms" ||
		items[1].Path != "atom-influence-reporting" {
		t.Fatalf("preflight context = %#v", items)
	}
	for _, required := range []string{
		"candidates", "exact normalized documentation identity", "func Sum",
		"art_prior", "adr_prior", strings.Repeat("a", 64),
	} {
		if !strings.Contains(items[0].ContentRedacted, required) {
			t.Fatalf("preflight context does not contain %q:\n%s",
				required, items[0].ContentRedacted)
		}
	}

	model := &planningCaptureModel{}
	execution := AgentExecution{
		settings: pipeline.DefaultSettings(),
		escalate: func(string) (agentloop.FixedModel, error) { return model, nil },
	}
	execution.planFromRequirement(context.Background(), "",
		"Create cmd/ok/main.go that prints exactly ok.", items)
	found := false
	for _, item := range model.input.RepositoryContext {
		found = found || item.Path == "verified-reusable-atoms"
	}
	if !found {
		t.Fatalf("planner context omitted verified reusable atoms: %#v",
			model.input.RepositoryContext)
	}
	if !strings.Contains(items[1].ContentRedacted, "codeflux-atom-influence") ||
		!strings.Contains(items[1].ContentRedacted, "adr_prior") {
		t.Fatalf("atom influence instruction is not attributable: %s",
			items[1].ContentRedacted)
	}
	evidence := flight.evidence()
	if evidence["candidates_presented"] != 1 ||
		evidence["advisory_presented"] != 0 {
		t.Fatalf("pre-work evidence = %#v", evidence)
	}
	presented, ok := evidence["presented"].([]map[string]string)
	if !ok || len(presented) != 1 || presented[0]["source_artifact"] != "art_prior" ||
		presented[0]["registry_revision"] != "adr_prior" {
		t.Fatalf("durable presented identities = %#v", evidence["presented"])
	}
}

// TestLAD064PreworkRequiresADomainConcept prevents generic purpose prose from
// surfacing an unrelated atom. Rung 30's regex task shared "small" and
// "decide" with a SAT solver, but none of the solver's retrieval concepts.
func TestLAD064PreworkRequiresADomainConcept(t *testing.T) {
	atom := storage.AtomDocumentationDiscoveryText{
		NormalizedInputHash: "normalized-v2",
		Fields: map[string]string{
			"Purpose":            "Decide satisfiability for small formulas.",
			"Retrieval concepts": "CNF SAT exhaustive assignment depth-first search.",
		},
	}
	regexTask := "Compile a small regular expression into an automaton and decide each input line."
	if reason, refused := refuseAtomForTask(atom, regexTask); !refused ||
		!strings.Contains(reason, "retrieval-concept") {
		t.Fatalf("unrelated SAT candidate: refused=%t reason=%q", refused, reason)
	}

	satTask := "Decide whether a CNF formula has a satisfying assignment using exhaustive search."
	if reason, refused := refuseAtomForTask(atom, satTask); refused {
		t.Fatalf("domain-matched SAT candidate refused: %q", reason)
	}

	intervalAtom := storage.AtomDocumentationDiscoveryText{
		NormalizedInputHash: "normalized-interval-v2",
		Fields: map[string]string{
			"Purpose":            "Count closed intervals containing each requested integer.",
			"Retrieval concepts": "Closed intervals, containment counts, integer query evaluation.",
		},
	}
	queensTask := "Count arrangements of queens on a board and print only the count."
	if reason, refused := refuseAtomForTask(intervalAtom, queensTask); !refused ||
		!strings.Contains(reason, "requires 2") {
		t.Fatalf("one-concept interval collision: refused=%t reason=%q", refused, reason)
	}
}
