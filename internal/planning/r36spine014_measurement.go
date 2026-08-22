// R36-SPINE-014's ticket text is explicit that measurement is the
// deliverable: it cites a hard baseline of 106,281 uncached planning input
// tokens across five provider turns at R36, and asks for a comparable
// before/after figure on the same kind of fixture.
//
// This file's fixture and measurement are CONSTRUCTION-SIDE: they count
// bytes and an estimated token count on prompts this package constructs
// locally, via internal/planning's own deterministic renderer
// (RenderPromptProjection / RenderColdStartPrompt). They are NOT a billed
// figure from a real provider call -- run-live is denied for this ticket
// (it spends money) and internal/providers' Usage/ValidateUsage/
// ReconcileUsage accounting in accounting.go is reserved for exactly that
// real, provider-reported number (see R39-ECON-001's one-logical-request,
// one-settlement model in that file's doc comments). MeasureColdStart's
// result reports both the byte and the estimated-token figure and is
// explicit, in its own doc comment and field names, about only ever being
// a construction-side estimate: comparable in kind and order of magnitude
// to the R36 baseline, not a reproduction of the exact billed number.
//
// The fixture graph and the naive comparison intentionally live in this
// package (internal/planning) rather than the excluded
// internal/coordinator/adaptive_planning*.go call site: that file is where
// the real per-turn prompts are assembled today (see this file's own
// package doc reference to it), and it is off limits for this ticket. This
// measurement demonstrates the reduction the mechanism produces on a
// graph shaped like that call site's; wiring BuildColdStartProjection into
// the actual call site is the blocked follow-up this ticket reports.
package planning

import (
	"encoding/json"
	"fmt"
)

// r36spine014ColdStartTurn names one of the five phases the R36 baseline's
// "five provider turns" covers. PhaseIntent is excluded because the intent
// phase is seeded locally rather than dispatched to a provider, and
// PhaseExecution is excluded because it is derived deterministically (see
// this package's callers in the excluded adaptive_planning*.go file, which
// this ticket may read but not edit) -- neither is a provider turn to
// begin with, so neither belongs in a cold-start reduction measurement.
var r36spine014ColdStartTurns = []PhaseKind{
	PhaseInterface, PhaseSemantics, PhaseArchitecture, PhaseBehavior, PhaseVerification,
}

// r36spine014Preamble is the fixed system preamble every turn's cold-start
// Prefix begins with. It is a package-level constant precisely so it can
// never itself become a source of prefix instability (a rebuilt string,
// map-iteration-order text, or an embedded timestamp) the way an ad hoc
// per-call preamble could.
const r36spine014Preamble = "You are the layered planner's phase synthesizer. Consume only the authenticated ancestor artifacts below; do not assume any other planning state exists."

// r36spine014ColdStartFixture returns a single valid Graph shaped like the
// R36 baseline's five-turn cold start: one accepted node per phase from
// Intent through Verification, each carrying a realistically sized Subject
// so the measured byte/token figures are comparable in kind to a real
// planning turn's prompt, chained by InputObligationIDs/
// ProducedObligationIDs and DispositionSpecialized dispositions exactly
// like graph_test.go's own validPlanningGraph() fixture (which this
// extends rather than duplicating the pattern of).
func r36spine014ColdStartFixture() (Graph, error) {
	profile, err := ConservativePlanningProfile("r36spine014-fixture", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	if err != nil {
		return Graph{}, fmt.Errorf("r36spine014 fixture: build profile: %w", err)
	}

	graph := Graph{
		SchemaVersion: GraphSchemaVersion, ID: "r36spine014-plan", Revision: 1,
		RepositoryRevision: "repo-r36spine014", RequirementRevision: 1,
		MaxPhaseNodes: profile.PhaseNodeBudget, Profile: &profile,
		Nodes: []Node{
			{
				ID: "n-intent", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted,
				Authority: AuthorityUser, Claim: ClaimIntent, RepositoryRevision: "repo-r36spine014",
				Subject:               r36spine014Subject("intent", "the requirement as the user stated it, including every explicit constraint, the acceptance boundary, and the exact interaction surface the requester named, with no paraphrase that could silently narrow or widen it"),
				ProducedObligationIDs: []string{"o-intent"},
			},
			{
				ID: "n-interface", Kind: NodeArtifact, Phase: PhaseInterface, State: NodeAccepted,
				Authority: AuthorityModel, Claim: ClaimInterface, RepositoryRevision: "repo-r36spine014",
				Subject:               r36spine014Subject("interface", "the input transport, cardinality, domain, missing/malformed policy, success and failure channels, and status policy this program's boundary commits to, derived only from the intent obligation and nothing else"),
				InputObligationIDs:    []string{"o-intent"},
				ProducedObligationIDs: []string{"o-interface"},
				Interface: &InterfaceSpecification{
					Transport: TransportArgv, Cardinality: CardinalityRequiredOne,
					Domain: DomainOpaqueString, MissingPolicy: PolicyRejected,
					MalformedPolicy: PolicyNotApplicable, SuccessChannel: "stdout",
					FailureChannel: "stderr", StatusPolicy: "nonzero-on-failure",
					EvidenceIDs: []string{"o-intent"},
				},
			},
			{
				ID: "n-semantics", Kind: NodeArtifact, Phase: PhaseSemantics, State: NodeAccepted,
				Authority: AuthorityCoordinator, Claim: ClaimState, RepositoryRevision: "repo-r36spine014",
				Subject:               r36spine014Subject("semantics", "the state entities, transitions, and effects the interface boundary implies, derived only from the accepted interface obligation, with every read and write named against a concrete entity"),
				InputObligationIDs:    []string{"o-interface"},
				ProducedObligationIDs: []string{"o-semantics"},
			},
			{
				ID: "n-architecture", Kind: NodeArtifact, Phase: PhaseArchitecture, State: NodeAccepted,
				Authority: AuthorityCoordinator, Claim: ClaimArchitecture, RepositoryRevision: "repo-r36spine014",
				Subject:               r36spine014Subject("architecture", "the component decomposition and boundaries the semantics obligation requires, derived only from the accepted semantics obligation, with every component's responsibility stated as a single sentence"),
				InputObligationIDs:    []string{"o-semantics"},
				ProducedObligationIDs: []string{"o-architecture"},
				Architecture:          &ArchitectureSpecification{Components: []ArchitectureComponent{{ID: "component-core"}}},
			},
			{
				ID: "n-behavior", Kind: NodeArtifact, Phase: PhaseBehavior, State: NodeAccepted,
				Authority: AuthorityCoordinator, Claim: ClaimBehavior, RepositoryRevision: "repo-r36spine014",
				Subject:               r36spine014Subject("behavior", "the observable behavior units the architecture's components must exhibit, derived only from the accepted architecture obligation, with every unit's contract traceable to exactly one component"),
				InputObligationIDs:    []string{"o-architecture"},
				ProducedObligationIDs: []string{"o-behavior"},
				Behavior:              &BehaviorSpecification{ActionKind: ActionCompute, ContractObligationIDs: []string{"o-architecture"}},
			},
			{
				ID: "n-verification", Kind: NodeArtifact, Phase: PhaseVerification, State: NodeAccepted,
				Authority: AuthorityCoordinator, Claim: ClaimVerification, RepositoryRevision: "repo-r36spine014",
				Subject:               r36spine014Subject("verification", "the acceptance oracle deciding whether the behavior units hold, derived only from the accepted behavior obligation, with every assertion traceable to exactly one behavior unit"),
				InputObligationIDs:    []string{"o-behavior"},
				ProducedObligationIDs: []string{"o-verification"},
			},
		},
		Edges: []Edge{
			{From: "n-intent", To: "n-interface", Kind: EdgeGroundedIn},
			{From: "n-intent", To: "n-interface", Kind: EdgeRefines},
			{From: "n-interface", To: "n-semantics", Kind: EdgeRefines},
			{From: "n-semantics", To: "n-architecture", Kind: EdgeRefines},
			{From: "n-architecture", To: "n-behavior", Kind: EdgeRefines},
			{From: "n-behavior", To: "n-verification", Kind: EdgeRefines},
		},
		Obligations: []Obligation{
			{ID: "o-intent", Claim: ClaimIntent, Statement: "print exactly ok", Authority: AuthorityUser, SourceNodeID: "n-intent", State: ObligationActive},
			{ID: "o-interface", Claim: ClaimInterface, Statement: "write exactly ok to stdout", Authority: AuthorityModel, SourceNodeID: "n-interface", State: ObligationActive},
			{ID: "o-semantics", Claim: ClaimState, Statement: "the stdout write is the sole observable state transition", Authority: AuthorityCoordinator, SourceNodeID: "n-semantics", State: ObligationActive},
			{ID: "o-architecture", Claim: ClaimArchitecture, Statement: "a single component owns the stdout write", Authority: AuthorityCoordinator, SourceNodeID: "n-architecture", State: ObligationActive},
			{ID: "o-behavior", Claim: ClaimBehavior, Statement: "the component emits exactly ok on stdout and exits zero", Authority: AuthorityCoordinator, SourceNodeID: "n-behavior", State: ObligationActive},
			{ID: "o-verification", Claim: ClaimVerification, Statement: "an acceptance run observes exactly ok on stdout and a zero exit code", Authority: AuthorityCoordinator, SourceNodeID: "n-verification", State: ObligationActive},
		},
		Dispositions: []Disposition{
			{PhaseNodeID: "n-interface", InputObligationID: "o-intent", Kind: DispositionSpecialized, OutputObligationIDs: []string{"o-interface"}, Evidence: "stdout is the explicitly requested interaction boundary"},
			{PhaseNodeID: "n-semantics", InputObligationID: "o-interface", Kind: DispositionSpecialized, OutputObligationIDs: []string{"o-semantics"}, Evidence: "the interface boundary implies exactly one state transition"},
			{PhaseNodeID: "n-architecture", InputObligationID: "o-semantics", Kind: DispositionSpecialized, OutputObligationIDs: []string{"o-architecture"}, Evidence: "one component is sufficient and necessary for one state transition"},
			{PhaseNodeID: "n-behavior", InputObligationID: "o-architecture", Kind: DispositionSpecialized, OutputObligationIDs: []string{"o-behavior"}, Evidence: "the component's behavior is exactly its architectural responsibility"},
			{PhaseNodeID: "n-verification", InputObligationID: "o-behavior", Kind: DispositionSpecialized, OutputObligationIDs: []string{"o-verification"}, Evidence: "the behavior contract is exactly what an acceptance run must observe"},
		},
	}
	if err := graph.Validate(); err != nil {
		return Graph{}, fmt.Errorf("r36spine014 fixture: %w", err)
	}
	return graph, nil
}

// r36spine014Subject builds a deterministic, realistically sized artifact
// Subject string for phase, so the fixture's per-node content is
// comparable in scale to a real specification paragraph rather than a
// one-line placeholder, without hand-typing a large literal per node.
func r36spine014Subject(phase, body string) string {
	return fmt.Sprintf(
		"[%s specification] %s. This artifact is the authoritative record for the %s phase of the R36 cold-start measurement fixture and is repeated across turns only to the extent each turn's authority actually authorizes reading it.",
		phase, body, phase,
	)
}

// r36spine014NaiveTurnPrompt renders the NAIVE, unfiltered cold-start
// prompt for a turn: the fixed preamble followed by the complete
// accumulated graph -- every node and obligation from every phase,
// regardless of whether the turn's own phase is authorized to read it.
// This models the "whole accumulated planning state" the ticket names as
// today's cold-start cost, since nothing upstream of this measurement
// filters by phase authority; PhaseKind is unused (the naive prompt is
// deliberately identical for every phase) and is accepted only so the
// caller's per-turn loop reads symmetrically against the authenticated
// side.
func r36spine014NaiveTurnPrompt(graph Graph) (string, error) {
	body, err := json.MarshalIndent(struct {
		Nodes       []Node
		Obligations []Obligation
	}{Nodes: graph.Nodes, Obligations: graph.Obligations}, "", "  ")
	if err != nil {
		return "", fmt.Errorf("r36spine014 naive prompt: %w", err)
	}
	return r36spine014Preamble + "\n\n" + string(body), nil
}

// EstimateTokensFromBytes approximates a token count from UTF-8 byte
// length using the widely cited ~4-bytes-per-token heuristic for
// English/JSON-shaped text. It exists ONLY to give this ticket's
// before/after comparison a token-shaped figure to report alongside the
// byte count; it is not a provider tokenizer and must never be confused
// with internal/providers' billed Usage figures.
func EstimateTokensFromBytes(rendered string) int64 {
	if len(rendered) == 0 {
		return 0
	}
	return int64((len(rendered) + 3) / 4)
}

// R36SPINE014TurnMeasurement is one phase turn's before/after comparison.
type R36SPINE014TurnMeasurement struct {
	Phase       PhaseKind
	NaiveBytes  int
	NaiveTokens int64
	AfterBytes  int
	AfterTokens int64
}

// R36SPINE014Measurement is the full five-turn comparison this ticket's
// TESTS clause requires: a before/after figure recorded against the R36
// baseline of 106,281 uncached planning input tokens, explicit that both
// totals are construction-side (bytes/estimated-tokens on a locally
// rendered prompt), not a billed provider figure.
type R36SPINE014Measurement struct {
	Turns            []R36SPINE014TurnMeasurement
	TotalNaiveBytes  int
	TotalNaiveTokens int64
	TotalAfterBytes  int
	TotalAfterTokens int64
	BaselineTokens   int64 // the R36 ticket's own cited baseline: 106,281
}

// MeasureColdStart builds r36spine014ColdStartFixture once and measures,
// per turn in r36spine014ColdStartTurns, both the naive whole-graph
// cold-start prompt and the authenticated-ancestors-only cold-start prompt
// this ticket produces (BuildColdStartProjection + RenderColdStartPrompt),
// returning both per-turn and total byte/estimated-token figures.
func MeasureColdStart() (R36SPINE014Measurement, error) {
	graph, err := r36spine014ColdStartFixture()
	if err != nil {
		return R36SPINE014Measurement{}, err
	}

	predecessor := map[PhaseKind]string{
		PhaseInterface:    "n-intent",
		PhaseSemantics:    "n-interface",
		PhaseArchitecture: "n-semantics",
		PhaseBehavior:     "n-architecture",
		PhaseVerification: "n-behavior",
	}

	result := R36SPINE014Measurement{BaselineTokens: 106281}
	for _, phase := range r36spine014ColdStartTurns {
		naivePrompt, err := r36spine014NaiveTurnPrompt(graph)
		if err != nil {
			return R36SPINE014Measurement{}, err
		}

		projection, err := BuildColdStartProjection(graph, phase, []string{predecessor[phase]})
		if err != nil {
			return R36SPINE014Measurement{}, fmt.Errorf("r36spine014 measurement: phase %q: %w", phase, err)
		}
		coldStart, err := RenderColdStartPrompt(r36spine014Preamble, projection)
		if err != nil {
			return R36SPINE014Measurement{}, fmt.Errorf("r36spine014 measurement: phase %q: %w", phase, err)
		}

		turn := R36SPINE014TurnMeasurement{
			Phase:       phase,
			NaiveBytes:  len(naivePrompt),
			NaiveTokens: EstimateTokensFromBytes(naivePrompt),
			AfterBytes:  len(coldStart.Prefix),
			AfterTokens: EstimateTokensFromBytes(coldStart.Prefix),
		}
		result.Turns = append(result.Turns, turn)
		result.TotalNaiveBytes += turn.NaiveBytes
		result.TotalNaiveTokens += turn.NaiveTokens
		result.TotalAfterBytes += turn.AfterBytes
		result.TotalAfterTokens += turn.AfterTokens
	}
	return result, nil
}
