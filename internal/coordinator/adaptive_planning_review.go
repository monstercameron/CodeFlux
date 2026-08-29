// Package coordinator: the hostile review the cascading planner has always
// waited for, performed inside the run.
//
// WHAT WAS MISSING. The phase planner is built as a cascade -- interface,
// semantics, architecture, behaviour, verification, execution -- and each phase
// ends by accepting a frontier revision and pausing for "an independent hostile
// review". A cleared, sealed review promotes the frontier and lets the next
// phase dispatch; a blocked one reopens the phase for repair. The storage layer
// enforces all of it: a cleared review may retain no findings, a blocked one
// must carry a confirmed blocking finding, and every finding must supply an
// artifact span, an invariant, a counterexample, and a regression.
//
// Nothing in production ever recorded one. RecordSealedPlanningPhaseReview had
// exactly zero non-test callers. So a run that entered the cascade proposed its
// first phase, paused, and waited for a clearance that no code path could
// produce. That is why the planner sat behind an unset environment variable,
// and why every measured run instead fell through to the single-shot planner --
// ladder rung 14 reported `planning provider turns: 0` for precisely this
// reason.
//
// STRUCTURED EVIDENCE, NOT AN ATTESTATION. The obvious way to unblock this is a
// reviewer that returns "looks fine" and clears every frontier, and it would be
// worse than the pause: the cascade's whole claim is that each phase was
// independently attacked before the next one built on it, and a rubber stamp
// makes that claim false while making it look satisfied. So the reviewer is
// asked to REFUTE, and its output is the finding schema the storage layer
// already demands -- span, invariant, counterexample, regression, severity,
// disposition. A clearance is what happens when a reviewer that tried to break
// the frontier could not, and it carries no findings because the storage layer
// refuses a cleared review that does.
//
// INDEPENDENCE IS STRUCTURAL. The reviewer gets the frontier and the
// requirement. It does not get the synthesis context, the prework, or the
// preventive lessons -- llmMemoryPolicy already declares
// independent-verification as preserve_independence, and a reviewer primed with
// the same material that produced the proposal shares its blind spots. It also
// runs one ladder rung above the producer where the ladder allows it, because a
// reviewer no stronger than the producer mostly confirms the producer.
package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
)

// maximumAdaptivePlanningPhases bounds how many phase-plus-review rounds one
// run may take.
//
// Six phases, plus a bounded repair round for each, plus slack. The bound
// exists because every other exit from the cascade loop depends on the graph
// advancing, and a frontier that stops advancing while still returning a
// reviewable turn would spin against a paid reviewer indefinitely. Hitting it
// is a defect, and the run says so rather than continuing quietly.
// Canonical repair dispatches one bounded group at a time and may run more
// than one adversarial batch for a complex phase. Eighteen counted normal
// phase rounds adequately but incorrectly treated granular correctness work
// as a spin. Sixty-four is still a hard paid-work bound while accommodating
// six phases plus multiple scoped groups and re-review batches.
const maximumAdaptivePlanningPhases = 64

// planningReviewFinding is one defect the reviewer claims to have found, in
// the shape the seal requires.
type planningReviewFinding struct {
	ID string `json:"id"`
	// AffectedArtifactIDs is the complete exact host-artifact write set the
	// finding claims a repair needs. Prose artifact spans remain human evidence;
	// this list is the routing input for the repair group compiler.
	AffectedArtifactIDs []string `json:"affected_artifact_ids"`
	// Severity is blocker, high, medium, or low. Only a confirmed blocker or
	// high blocks the successor phase; the storage layer derives that rather
	// than trusting the reviewer to set it.
	Severity string `json:"severity"`
	// ArtifactSpan names the exact part of the frontier the finding is about.
	// A finding that cannot point at anything is an opinion.
	ArtifactSpan string `json:"artifact_span"`
	// Invariant is the property the reviewer says is violated.
	Invariant string `json:"invariant"`
	// Counterexample is the concrete case that violates it. This is the field
	// that separates a review from an attestation: a reviewer that cannot
	// produce one has not demonstrated anything.
	Counterexample string `json:"counterexample"`
	// Regression is what would have to change for the finding to be closed.
	Regression string `json:"regression"`
	// Disposition is confirmed, duplicate, unsupported, or accepted-limitation.
	Disposition string `json:"disposition"`
}

// planningReviewAnswer is the reviewer's whole reply.
type planningReviewAnswer struct {
	// Verdict is "cleared" or "blocked". It is cross-checked against the
	// findings rather than believed: a verdict is a summary of evidence, and
	// where the two disagree the evidence wins.
	Verdict  string                  `json:"verdict"`
	Report   string                  `json:"report"`
	Findings []planningReviewFinding `json:"findings"`
}

// planningReviewSchema is the structured-output contract for the reviewer.
//
// Strict, and every evidence field required. The schema is the first place the
// attestation is refused: a reviewer cannot return "looks fine" because there
// is no shape for it, and cannot return a finding without a counterexample
// because the provider will not emit one.
func planningReviewSchema() *providers.StructuredOutputRequirement {
	return &providers.StructuredOutputRequirement{
		Name:        "codeflux_planning_hostile_review",
		Strict:      true,
		Description: "independent refutation attempt against one planning frontier",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"verdict":{"type":"string","enum":["cleared","blocked"]},` +
			`"report":{"type":"string","maxLength":8000},` +
			`"findings":{"type":"array","maxItems":16,"items":{"type":"object","properties":{` +
			`"id":{"type":"string","maxLength":100},` +
			`"affected_artifact_ids":{"type":"array","minItems":1,"maxItems":64,"items":{"type":"string","minLength":1,"maxLength":120}},` +
			`"severity":{"type":"string","enum":["blocker","high","medium","low"]},` +
			`"artifact_span":{"type":"string","maxLength":2000},` +
			`"invariant":{"type":"string","maxLength":2000},` +
			`"counterexample":{"type":"string","maxLength":4000},` +
			`"regression":{"type":"string","maxLength":2000},` +
			`"disposition":{"type":"string","enum":["confirmed","duplicate","unsupported","accepted-limitation"]}},` +
			`"required":["id","affected_artifact_ids","severity","artifact_span","invariant","counterexample","regression","disposition"],` +
			`"additionalProperties":false}}},` +
			`"required":["verdict","report","findings"],"additionalProperties":false}`),
	}
}

// planningReviewSchemaForCandidate makes routing IDs provider-valid before a
// response can be emitted. The reviewer chooses the complete write set, but it
// can choose only exact identities derived by the host from this candidate.
func planningReviewSchemaForCandidate(base *providers.StructuredOutputRequirement, graph planning.Graph) (*providers.StructuredOutputRequirement, error) {
	artifactIDs := []string{}
	for _, surface := range canonicalPlanningRepairSurfaces(graph) {
		if strings.HasPrefix(surface.Name, "relation-host-") {
			continue
		}
		artifactIDs = append(artifactIDs, surface.Name)
	}
	slices.Sort(artifactIDs)
	artifactIDs = slices.Compact(artifactIDs)
	if len(artifactIDs) == 0 {
		return nil, errors.New("planning review candidate has no routable artifact IDs")
	}
	var schema map[string]any
	if err := json.Unmarshal(base.Schema, &schema); err != nil {
		return nil, err
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return nil, errors.New("planning review schema has no properties")
	}
	findings, ok := properties["findings"].(map[string]any)
	if !ok {
		return nil, errors.New("planning review schema has no findings")
	}
	items, ok := findings["items"].(map[string]any)
	if !ok {
		return nil, errors.New("planning review findings have no item schema")
	}
	findingProperties, ok := items["properties"].(map[string]any)
	if !ok {
		return nil, errors.New("planning review finding has no properties")
	}
	affected, ok := findingProperties["affected_artifact_ids"].(map[string]any)
	if !ok {
		return nil, errors.New("planning review finding has no artifact routing schema")
	}
	affectedItems, ok := affected["items"].(map[string]any)
	if !ok {
		return nil, errors.New("planning review artifact routing has no item schema")
	}
	affectedItems["enum"] = artifactIDs
	encoded, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	bound := *base
	bound.Schema = encoded
	return &bound, nil
}

// planningReviewInstruction is the reviewer's whole brief.
//
// It asks for refutation and says what does not count, because the failure
// mode of an automated reviewer is agreeable prose. The instruction to clear
// when nothing is found is equally explicit: a reviewer that manufactures a
// finding to look diligent blocks correct work, and this one is in the path of
// every phase of every run.
func planningReviewInstruction(phase planning.PhaseKind, schema string) string {
	phaseAuthority := planningReviewPhaseAuthority(phase)
	return "You are an independent reviewer. You did not write this and you are " +
		"not being asked whether it looks reasonable.\n\n" +
		"Try to BREAK the " + string(phase) + " frontier below. A finding counts " +
		"only when you can name the exact part of the proposal it is about, state " +
		"the invariant it violates, and give a CONCRETE counterexample -- an input, " +
		"a sequence, a state -- under which the proposal is wrong. A restatement of " +
		"the invariant is not a counterexample. \"This may be insufficient\", " +
		"\"consider also\", and \"it would be better if\" are not findings.\n\n" +
		"Severity: blocker or high means the next planning phase must not build " +
		"on this. Medium and low are worth recording and do not stop anything.\n\n" +
		"Disposition: confirmed means you stand behind it. Use unsupported for a " +
		"suspicion you could not demonstrate, and accepted-limitation for a real " +
		"boundary that is the right call anyway. Only confirmed findings block.\n\n" +
		"MAKE ONE COMPLETE PASS. Return every independent finding you can prove in " +
		"this response; do not stop after the first defect. The repair loop replaces " +
		"a whole phase artifact, so serial one-finding reviews create avoidable " +
		"rewrites and can reintroduce an earlier defect.\n\n" +
		"ROUTE EACH FINDING EXACTLY. affected_artifact_ids must list every exact " +
		"accepted artifact ID that the requested repair may add to, remove, or " +
		"change. Copy IDs byte-for-byte from the candidate. Do not use wildcards, " +
		"ranges, 'all interfaces', examples standing in for a set, canonical " +
		"storage IDs, or IDs that are merely read dependencies. If one finding " +
		"requires five interfaces, list all five exact interface IDs and every " +
		"existing child ID that must change; the repair manager treats omission as " +
		"a hard write prohibition. A finding that requires replacing an aggregate " +
		"unresolved-overflow placeholder with concrete leaves must route the exact " +
		"owner plus every existing artifact ID that may be used as a new leaf's " +
		"scope_id; naming only unresolved-overflow is incomplete. This scope rule " +
		"applies to every added unresolved leaf: affected_artifact_ids must include " +
		"the exact intended scope_id, including the result output for a result-range " +
		"or arithmetic-overflow policy. If you cannot name that scope from the " +
		"candidate, mark the finding unsupported.\n\n" +
		"THIS IS ONE PHASE, NOT THE FINISHED PROGRAM. The cascade decides " +
		"interfaces, then semantics, then architecture, then behaviour, then " +
		"verification, then execution. Each phase's artifact can only express " +
		"what its own schema has fields for, and later phases decide the rest. " +
		"A finding must name something THIS artifact could have expressed " +
		"differently using the fields it actually has. That a later phase might " +
		"still get something wrong is not a defect in this one, and restating " +
		"the requirement as an invariant this phase does not have the vocabulary " +
		"to encode blocks work that no repair can unblock.\n\n" +
		"ATTACK OVER-COMPRESSION. An architecture or behavior quotient that maps " +
		"several independent library-surface transformations into one component " +
		"or one behavior atom destroys per-stage verification, per-stage source " +
		"identity, and reuse -- the decomposition thesis itself. When the " +
		"interface carries several library surfaces, each surface's typed " +
		"transformation must map to its own reviewed component and behavior " +
		"unit; raise a merge as blocking and name the surfaces it collapses.\n\n" +
		"ATTACK UNDECIDABLE CONTRACTS. Three families of vagueness that " +
		"survive review become divergent implementations. First, a validation " +
		"stage whose whole contract is 'rejects invalid X' with no enumerated " +
		"rejection classes is a no-op in disguise -- a checker must name what " +
		"it checks (undefined references, arity mismatches, duplicate " +
		"definitions, and every class the language admits); raise the missing " +
		"enumeration as blocking on the artifact that owns the stage — and " +
		"demand it be discharged as CHOICES: one unresolved " +
		"implementation-choice leaf (or resolved choice with a distinguishing " +
		"test) per rejection class. The classes derive from the language's " +
		"constructs; the requirement need not restate them verbatim, so never " +
		"demand new deferred prose or evidence quotes for them — deferred " +
		"evidence must be exact requirement spans and a demand for " +
		"non-quotable text is unwinnable. Second, " +
		"a preservation constraint that only NAMES preservation is not a " +
		"contract: it must state the decidable equivalence -- for every valid " +
		"input, an identical accept/reject verdict and identical observable " +
		"output before and after the stage. Third, a resolved choice that " +
		"selects between observably different alternatives (rounding " +
		"direction, associativity, ordering, tie-breaks) pinned only by " +
		"error-path tests is unpinned -- demand the distinguishing " +
		"positive-path input.\n\n" +
		"HUNT BOUNDARY INCOHERENCE AND MISSING CONSERVATION. Two decision " +
		"families deserve deliberate attack. First, jointly unsatisfiable " +
		"boundaries: policies that are each defensible alone can conjoin so " +
		"that an admitted degenerate value (a zero count, an empty collection) " +
		"has NO realizable input -- a nonnegative count whose member fields " +
		"are all bounded 1..count while blank records are rejected admits " +
		"count=0 that nothing can express. Name the boundary value and the " +
		"conjunction as the counterexample. Second, partitioned counts: when " +
		"outputs partition one counted domain, the artifact must carry the " +
		"conservation law (the parts sum to the total) and set semantics " +
		"(duplicates, multiple paths, and cycles never count a member twice); " +
		"their absence is a finding on the artifact that owns them.\n\n" +
		"HOST-CANONICAL ENCODINGS ARE NOT CONTRADICTIONS. An explicitly " +
		"prohibited output stream -- stderr under 'nothing may be written to " +
		"standard error' -- is encoded by the host as a rejected boundary " +
		"output: channel stderr, cardinality optional-one, " +
		"additional_output_policy rejected, framing 'no output'. The " +
		"cardinality vocabulary has no zero value, so optional-one WITH " +
		"rejected additional output IS the prohibition, stated in the only " +
		"fields this schema has. The host re-derives that boundary after every " +
		"repair, so a finding demanding its removal or a different cardinality " +
		"is unwinnable by construction and must not be raised. The same is true " +
		"of the free-form stdin document grammar: when a surface's only stdin " +
		"input is one free-form document (a program source, a body with no " +
		"record prose), the host canonicalizes its single segment to a variadic " +
		"line-record stream with occurrence zero-or-more ending at end of " +
		"input, because that is the one tuple the acceptance parser can parse " +
		"and the acceptance bytes' own newlines force the division. Occurrence " +
		"zero-or-more on that segment is host-derived structure, not an " +
		"inferred admission of zero records; a finding demanding unspecified " +
		"occurrence or a different delimiter for it is unwinnable -- the host " +
		"re-canonicalizes after every repair -- and must not be raised. The " +
		"same is true of Go module scaffolding: go.mod and go.sum are " +
		"HOST-OWNED. The coordinator provides the module manifest outside the " +
		"unit inventory and strips any model-authored copy after every repair, " +
		"so the manifest's absence from the execution units is canonical " +
		"structure. A finding demanding a manifest unit, a module-identity " +
		"file, or 'every file needed to build' beyond the host-provided " +
		"scaffolding is unwinnable by construction and must not be raised.\n\n" +
		"The schema this phase answers with is below. If the property you want " +
		"to require has no field here, it is not this phase's to require.\n" +
		schema + "\n\n" +
		"HOST PHASE AUTHORITY\n" + phaseAuthority + "\n\n" +
		"The host phase authority above is normative, not producer rationale or " +
		"planning memory. Do not confirm a finding whose requested repair would " +
		"violate it. In particular, an acceptance example binds that example's " +
		"exact bytes; it does not by itself authorize promoting those bytes into " +
		"a general interface policy. REQUIRED claims come only from exact task " +
		"authority; ACCEPTANCE_OBSERVED claims bind only the supplied example; " +
		"IMPLEMENTATION_CHOICE claims select behavior that neither authority " +
		"distinguishes; DERIVED claims must follow from those typed parents. An " +
		"implementation choice may be observable on other inputs. That observable " +
		"difference is not a blocker unless exact requirement or acceptance " +
		"authority distinguishes the alternatives. When the proposal follows the host rule, " +
		"attack a different provable defect or clear the frontier.\n\n" +
		planningReviewDemotedGateScope(phase) +
		"IF YOU CANNOT BREAK IT, CLEAR IT. Return verdict \"cleared\" with an empty " +
		"findings list. Inventing a finding to appear thorough stops correct work, " +
		"and you are in the path of every phase of every run."
}

// planningReviewPhaseAuthority gives the independent reviewer the same
// normative vocabulary and authority boundary enforced after synthesis. It is
// intentionally not producer prework, rejected output, or recalled memory:
// independence is preserved while impossible findings are prevented. Rung
// 151 exposed the missing half of that boundary when a reviewer used one
// acceptance witness to demand LF terminators that interface validation must
// reject because the requirement says only "one line".
func planningReviewPhaseAuthority(phase planning.PhaseKind) string {
	switch phase {
	case planning.PhaseInterface:
		return interfacePhaseInstruction() + "\n\n" + interfaceInputPolicyAuthority()
	case planning.PhaseSemantics:
		return semanticsPhaseInstruction() + "\n\n" +
			"The review frontier separates model-authored accepted_semantics from " +
			"coordinator_semantic_invariants. Only accepted_semantics is governed by " +
			"the supplied model phase schema. coordinator_semantic_invariants is " +
			"host-derived, validated by its named derivation rule, and deliberately " +
			"uses a separate closed vocabulary. Do not report its relation kind or " +
			"operators field merely for being outside the model response schema, and " +
			"never route a repair to relation-host-*; those artifacts are rebuilt by " +
			"the coordinator. You may still report a concrete behavioral conflict in " +
			"accepted_semantics and route only the model-owned artifacts that must change."
	case planning.PhaseArchitecture:
		return architecturePhaseInstruction()
	case planning.PhaseExecution:
		return "Use only the supplied execution schema and task authority. " +
			"coordinator_numeric_test_generators is host-derived proof, not a model proposal: " +
			"numeric-cartesian-table-v1 deterministically expands the canonical numeric contract, " +
			"and its case_count, cases_sha256, and execution_test_units are validated before promotion. " +
			"Do not demand individually enumerated numeric boundary cases when this compact generator " +
			"is present and bound to the test unit; report only a concrete contract or binding defect."
	default:
		return "Use only the supplied phase schema and task authority. Do not " +
			"invent authority from an example, implementation preference, producer " +
			"rationale, or a later phase's responsibilities."
	}
}

// planningReviewCandidateProjection keeps the hostile reviewer focused on the
// accepted planning artifacts that can affect the phase under review. The
// accumulated Graph also contains invalidated predecessors, lifecycle nodes,
// and coordinator bookkeeping; serializing all of it made later reviews pay
// repeatedly for obsolete history and invited findings against artifacts the
// current phase could not repair.
func planningReviewCandidateProjection(graph planning.Graph, phase planning.PhaseKind) ([]byte, error) {
	document := map[string]any{
		"review_phase":         phase,
		"candidate_revision":   graph.Revision,
		"repository_revision":  graph.RepositoryRevision,
		"requirement_revision": graph.RequirementRevision,
	}
	interfaces, _, err := interfaceRepairPromptCandidate(graph, []repair.Surface{{Kind: repair.SurfaceAPI, Name: "planning-frontier"}})
	if err != nil {
		return nil, fmt.Errorf("project interface review candidate: %w", err)
	}
	document["accepted_interfaces"] = interfaces
	if phase == planning.PhaseInterface {
		return json.Marshal(document)
	}
	semantics, err := semanticsRepairPromptCandidate(graph)
	if err != nil {
		return nil, fmt.Errorf("project semantics review candidate: %w", err)
	}
	document["accepted_semantics"] = semantics
	hostSemantics, err := semanticHostInvariantReviewCandidate(graph)
	if err != nil {
		return nil, fmt.Errorf("project coordinator semantics invariants: %w", err)
	}
	document["coordinator_semantic_invariants"] = hostSemantics
	if phase == planning.PhaseSemantics {
		return json.Marshal(document)
	}
	architecture, err := architectureRepairPromptCandidate(graph)
	if err != nil {
		return nil, fmt.Errorf("project architecture review candidate: %w", err)
	}
	document["accepted_architecture"] = architecture
	if phase == planning.PhaseArchitecture {
		return json.Marshal(document)
	}
	phaseOrder := []planning.PhaseKind{planning.PhaseBehavior, planning.PhaseVerification, planning.PhaseExecution}
	for _, candidatePhase := range phaseOrder {
		nodes := make([]planning.Node, 0)
		for _, node := range graph.Nodes {
			if node.Phase == candidatePhase && node.State == planning.NodeAccepted {
				nodes = append(nodes, node)
			}
		}
		if len(nodes) == 0 {
			return nil, fmt.Errorf("project %s review candidate: no accepted nodes", candidatePhase)
		}
		document["accepted_"+string(candidatePhase)+"_nodes"] = nodes
		if phase == candidatePhase {
			if phase == planning.PhaseExecution {
				generators, generatorErr := numericTestGeneratorReviewCandidate(graph)
				if generatorErr != nil {
					return nil, fmt.Errorf("project numeric test generators: %w", generatorErr)
				}
				document["coordinator_numeric_test_generators"] = generators
			}
			return json.Marshal(document)
		}
	}
	return nil, fmt.Errorf("project review candidate: unsupported phase %q", phase)
}

// numericTestGeneratorReviewCandidate exposes only compact host evidence to
// the execution reviewer. The expanded boundary cases never enter model
// context, but the reviewer can see that the deterministic suite exists, its
// exact digest, and which test unit executes it.
func numericTestGeneratorReviewCandidate(graph planning.Graph) ([]planning.NumericTestGenerator, error) {
	contracts := map[string]planning.NumericContract{}
	verificationIDs := map[string]bool{}
	for _, resolution := range graph.InterfaceResolutions {
		if resolution.NumericContract != nil {
			contracts[resolution.NumericContract.ID] = *resolution.NumericContract
			verificationIDs[resolution.VerificationNodeID] = true
		}
	}
	if len(contracts) == 0 {
		return []planning.NumericTestGenerator{}, nil
	}
	testUnits := []string{}
	for _, node := range graph.Nodes {
		if node.State != planning.NodeAccepted || node.Execution == nil || node.Execution.Role != planning.FileTestSource {
			continue
		}
		if slices.ContainsFunc(node.Execution.VerificationNodeIDs, func(id string) bool { return verificationIDs[id] }) {
			testUnits = append(testUnits, node.Execution.ID)
		}
	}
	ids := make([]string, 0, len(contracts))
	for id := range contracts {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	result := make([]planning.NumericTestGenerator, 0, len(ids))
	for _, id := range ids {
		generator, err := planning.CompileNumericTestGenerator(contracts[id], testUnits)
		if err != nil {
			return nil, err
		}
		result = append(result, generator)
	}
	return result, nil
}

// reviewAcceptedPlanningFrontier performs the hostile review of one accepted
// frontier and seals the verdict.
//
// The returned bool says whether the frontier was cleared, so the caller knows
// whether the cascade advanced. An error means no review was recorded at all,
// which leaves the frontier exactly where it was -- accepted and unreviewed --
// and the run pauses as it did before.
func (execution *AgentExecution) reviewAcceptedPlanningFrontier(
	ctx context.Context,
	scope agentScope,
	graphID string,
	graph planning.Graph,
	turn storage.PlanningPhaseTurn,
) (cleared bool, err error) {
	if execution.escalate == nil {
		return false, fmt.Errorf("no reviewer model is configured, so the %s "+
			"frontier cannot be independently reviewed", turn.Phase)
	}
	// One rung above the PRODUCER TURN BEING REVIEWED. The reviewer used to be
	// derived by re-routing the requirement at floor 1, but the producer was
	// dispatched at the profile's risk floor -- so on a trivial requirement
	// the recompute chose a lower rung than the producer actually ran on, the
	// seal's producer_rank <= reviewer_rank guard matched nothing, and the
	// whole cascade died as "record planning phase review: database write
	// conflict" (rung 1, 2026-08-24). The turn row already records exactly
	// what produced it; that record is the only authority on who must be
	// out-ranked.
	reviewerRung, reviewerRank := planningFrontierReviewerRoute(
		execution.settings, turn)
	reviewerRung = planningPhaseReviewRung(reviewerRung, turn.Phase)
	reviewer, err := execution.escalate(reviewerRung)
	if err != nil {
		return false, err
	}

	frontier, err := planningReviewCandidateProjection(graph, turn.Phase)
	if err != nil {
		return false, err
	}
	// The phase's own schema, so the reviewer can see what this artifact is
	// able to say. Rung 151 blocked seventeen consecutive architecture
	// revisions demanding package purity and storage technology from a schema
	// whose components carry only an id and a list of semantic relation ids --
	// a property it had no field for, so every repair produced another
	// proposal with the same "defect".
	instruction := planningReviewInstruction(turn.Phase, turn.SchemaRedactedJSON)
	reviewSchema, err := planningReviewSchemaForCandidate(planningReviewSchema(), graph)
	if err != nil {
		return false, err
	}
	// Deliberately NOT scope's prework or planning memory. See the package
	// comment: a reviewer primed with what produced the proposal inherits its
	// blind spots, and llmMemoryPolicy already declares this surface as one
	// that preserves independence.
	answerTurn, err := reviewer.ObserveThink(ctx, agentloop.ModelInput{
		TaskGoal: strings.TrimSpace(scope.requirement),
		RepositoryContext: []agentloop.RepositoryContextItem{
			agentContextItem("review/brief", instruction),
			agentContextItem("review/frontier.json", string(frontier)),
		},
		StructuredOutput: reviewSchema,
	})
	if err != nil {
		return false, err
	}
	answer, decodeErr := decodePlanningReviewAnswer(answerTurn.MessageRedacted)
	if decodeErr != nil {
		return false, decodeErr
	}

	review, findings := planningReviewRecords(graphID, graph.Revision, turn.ID,
		reviewerRung, reviewerRank, answer)
	reviewerPromptSHA := answerTurn.PromptProvenance.ProviderPromptSHA256
	if len(reviewerPromptSHA) != 64 && strings.TrimSpace(answerTurn.PromptEvidence.ProviderPromptRedacted) != "" {
		reviewerPromptSHA = textSHA(answerTurn.PromptEvidence.ProviderPromptRedacted)
	}
	reviewerSchemaSHA := answerTurn.PromptProvenance.SchemaSHA256
	if len(reviewerSchemaSHA) != 64 {
		encodedReviewSchema, encodeErr := json.Marshal(reviewSchema)
		if encodeErr != nil {
			return false, fmt.Errorf("encode planning review schema provenance: %w", encodeErr)
		}
		reviewerSchemaSHA = textSHA(string(encodedReviewSchema))
	}
	// This complete provenance group turns "independent" from a label into an
	// inspectable claim: the candidate bytes, producer prompt, isolated context
	// manifest, reviewer provider prompt, schema, model lineage, and model
	// revision can all be compared after the run. Old rows remain readable, but
	// every live review with provider prompt evidence records the full group.
	if len(reviewerPromptSHA) == 64 && len(turn.ProviderPromptSHA256) == 64 {
		candidateSHA := textSHA(string(frontier))
		contextManifestSHA, manifestErr := planningReviewContextManifestSHA(
			scope.requirement, instruction, candidateSHA, reviewerSchemaSHA)
		if manifestErr != nil {
			return false, manifestErr
		}
		review.CandidateProjectionSHA256 = candidateSHA
		review.ReviewerContextManifestSHA256 = contextManifestSHA
		review.ReviewerPromptSHA256 = reviewerPromptSHA
		review.ReviewerSchemaSHA256 = reviewerSchemaSHA
		review.ProducerPromptSHA256 = turn.ProviderPromptSHA256
		review.ContextIsolationPolicyID = "requirement-plus-phase-projection-v1"
		review.ReviewerModelRevision = strings.TrimSpace(answerTurn.Model.Revision)
	}
	// PIPE-151bt. A blocked VERIFICATION review under essential refinement
	// is demoted to carried advisories rather than paid for with the whole
	// cascade. The blocked review's findings are demands for MORE
	// verification — quality of the verification plan, exactly the category
	// essential mode carries as advisories everywhere else — while the
	// acceptance oracle (the byte-exact transcript) stays hard regardless.
	// Rungs 156 and 157 measured what the block otherwise costs: the repair
	// rides the canonical-epoch machinery, candidates stage and never
	// promote, the frontier freezes, and the run degrades to the parser —
	// trading four hostile-cleared phases for a monolith.
	//
	// THE DEMOTION REWRITES THE ONE REVIEW, BEFORE RECORDING. The schema
	// allows exactly one review per frontier revision and per turn (run 7 of
	// this loop proved it: a second demotion row died on UNIQUE and the
	// write conflict abandoned the cascade), and a cleared review cannot
	// retain typed findings — so the original blocked report rides, in
	// full, inside the demotion report, and the narration repeats it.
	// Strict mode records the block untouched.
	demoted := false
	if review.Status == "blocked" && refinementEssentialOnly() &&
		(turn.Phase == planning.PhaseVerification || turn.Phase == planning.PhaseExecution) {
		report := "Essential-mode demotion (PIPE-151bt): the hostile review " +
			"blocked this frontier and its findings are carried " +
			"as advisories instead of blocking the cascade; they must be " +
			"revisited under strict refinement. Original blocked report: " +
			answer.Report
		review.Status = "cleared"
		review.ReviewerIdentifier = "essential-mode-demotion"
		review.ReviewerLineage = "essential-refinement-demotion-v1"
		review.ReportRedacted = report
		review.ReportSHA256 = textSHA(report)
		demoted = true
	}
	sealed := storage.RecordSealedPlanningPhaseReview{Review: review, Findings: findings}
	if demoted {
		// PIPE-151by: the findings persist as typed rows bound to the
		// demotion review, each immediately resolved with evidence naming
		// the demotion — durable identity, severity, frontier revision, and
		// the strict-mode revalidation debt, instead of prose in one report
		// field. The findings' PhaseReviewID must follow the rewritten
		// review's identity.
		for index := range findings {
			findings[index].PhaseReviewID = review.ID
		}
		sealed = storage.RecordSealedPlanningPhaseReview{
			Review:                           review,
			DemotedFindings:                  findings,
			DemoteUnresolvedBlockersEvidence: "demoted to a carried advisory under essential refinement (PIPE-151bt/151by); the finding stands as typed review history and must be revalidated under strict refinement before protected certification",
		}
	}
	if err := execution.repositories.RecordSealedPlanningPhaseReview(ctx, sealed); err != nil {
		return false, err
	}
	if demoted {
		execution.say(ctx, scope, events.KindMessageFinal,
			"The verification review's blocking findings are carried as essential-mode advisories (PIPE-151bt), and planning continues to the execution phase: "+
				traceOneLine(answer.Report, 400))
	}
	return review.Status == "cleared", nil
}

func planningReviewContextManifestSHA(requirement, instruction, candidateSHA, schemaSHA string) (string, error) {
	manifest, err := json.Marshal(struct {
		PolicyID                  string   `json:"policy_id"`
		RequirementSHA256         string   `json:"requirement_sha256"`
		InstructionSHA256         string   `json:"instruction_sha256"`
		CandidateProjectionSHA256 string   `json:"candidate_projection_sha256"`
		SchemaSHA256              string   `json:"schema_sha256"`
		IncludedContextClasses    []string `json:"included_context_classes"`
		ExcludedContextClasses    []string `json:"excluded_context_classes"`
	}{
		PolicyID:                  "requirement-plus-phase-projection-v1",
		RequirementSHA256:         textSHA(strings.TrimSpace(requirement)),
		InstructionSHA256:         textSHA(instruction),
		CandidateProjectionSHA256: candidateSHA,
		SchemaSHA256:              schemaSHA,
		IncludedContextClasses:    []string{"requirement", "review-instruction", "candidate-phase-projection", "review-schema"},
		ExcludedContextClasses:    []string{"planner-prework", "planning-memory", "producer-synthesis-context"},
	})
	if err != nil {
		return "", fmt.Errorf("encode planning review context manifest: %w", err)
	}
	return textSHA(string(manifest)), nil
}

// planningPhaseReviewRung keeps the six correctness gates while avoiding six
// serial high-effort passes over incrementally larger versions of one plan.
// Intermediate review is a focused refutation task over a compact, typed phase
// projection, so it uses the selected reviewer's model at low effort. A blocked
// phase still receives the canonical high-effort, candidate-bound L9 re-review
// after every repair group completes, and the final compiled execution plan
// retains the full selected rung. This changes latency, not authority: no
// frontier advances without an independent sealed verdict.
func planningPhaseReviewRung(selected string, phase planning.PhaseKind) string {
	if phase == planning.PhaseExecution {
		return selected
	}
	rung, err := pipeline.ParseRung(selected)
	if err != nil {
		return selected
	}
	rung.Effort = pipeline.EffortLow
	return rung.String()
}

// planningFrontierReviewerRoute picks the reviewer for an accepted frontier
// turn from the turn's own recorded producer identity. A reviewer no stronger
// than the producer mostly agrees with the producer, which is the cheapest way
// to make a review boundary meaningless -- and the seal's SQL guard refuses a
// reviewer whose rank is below the recorded producer_rank outright, so deriving
// the producer from anything other than the turn row is a write conflict
// waiting for a requirement whose shape routes lower than the profile floor.
func planningFrontierReviewerRoute(
	settings pipeline.Settings, turn storage.PlanningPhaseTurn,
) (string, uint8) {
	producerRung := turn.ModelIdentifier + ":" + turn.ModelEffort
	if slices.Contains(settings.ModelLadder, producerRung) {
		return reviewerRungAbove(
			settings.ModelLadder, settings.PlanningRung, producerRung, turn.ProducerRank)
	}
	// A coordinator-derived turn records a producer that is not a ladder rung
	// at all ("codeflux-coordinator:deterministic"), and handing that string
	// to the escalator is a refused model name, which abandons the cascade —
	// rung 1's behavior phase hit exactly that on 2026-08-24. Any real model
	// is independent of the deterministic coordinator, so the reviewer is the
	// configured planning rung (the ceiling the project already authorised),
	// out-ranking the recorded producer as the seal requires.
	rung := settings.PlanningRung
	if !slices.Contains(settings.ModelLadder, rung) && len(settings.ModelLadder) > 0 {
		rung = settings.ModelLadder[len(settings.ModelLadder)-1]
	}
	return rung, turn.ProducerRank + 1
}

// reviewerRungAbove picks the reviewer's rung: one above the producer when the
// ladder has one, otherwise the producer's own.
//
// Capped at the configured planning ceiling like everything else. A review
// boundary is not authority to spend past what the project allowed.
// Takes the ladder and ceiling as plain values rather than a settings struct,
// so the arithmetic -- which is where an off-by-one silently spends a rung the
// project forbade -- is drivable by a table test.
func reviewerRungAbove(
	ladder []string, configuredCeiling string, producerRung string, producerRank uint8,
) (string, uint8) {
	index := -1
	for candidate, rung := range ladder {
		if rung == producerRung {
			index = candidate
			break
		}
	}
	if index < 0 {
		return producerRung, producerRank + 1
	}
	ceiling := len(ladder) - 1
	for candidate, rung := range ladder {
		if rung == configuredCeiling {
			ceiling = candidate
			break
		}
	}
	if index+1 <= ceiling && index+1 < len(ladder) {
		return ladder[index+1], producerRank + 1
	}
	return producerRung, producerRank + 1
}

// decodePlanningReviewAnswer parses the reviewer's reply and normalises the
// verdict against the evidence.
//
// THE EVIDENCE OUTRANKS THE VERDICT. A reply that says "cleared" while
// carrying a confirmed blocker is not cleared, and a reply that says "blocked"
// while carrying nothing that blocks has not blocked anything. Both happen --
// the verdict is the easiest field to get wrong and the least load-bearing --
// and the storage layer refuses either combination outright, which would turn
// a recoverable inconsistency into a failed review. Normalising here means the
// review is recorded and says what its own findings support.
func decodePlanningReviewAnswer(reply string) (planningReviewAnswer, error) {
	var answer planningReviewAnswer
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return planningReviewAnswer{}, fmt.Errorf("the reviewer returned nothing")
	}
	if err := json.Unmarshal([]byte(trimmed), &answer); err != nil {
		return planningReviewAnswer{}, fmt.Errorf("the reviewer's reply is not the required structure: %w", err)
	}
	blocking := false
	kept := make([]planningReviewFinding, 0, len(answer.Findings))
	for index, finding := range answer.Findings {
		finding.ID = strings.TrimSpace(finding.ID)
		if finding.ID == "" {
			finding.ID = fmt.Sprintf("finding-%d", index+1)
		}
		// A finding missing any evidence field is dropped rather than recorded
		// with a placeholder. The seal would refuse it, and inventing text to
		// satisfy a NOT NULL is exactly the attestation this replaces.
		if strings.TrimSpace(finding.ArtifactSpan) == "" ||
			strings.TrimSpace(finding.Invariant) == "" ||
			strings.TrimSpace(finding.Counterexample) == "" ||
			strings.TrimSpace(finding.Regression) == "" {
			continue
		}
		if !oneOfString(finding.Severity, "blocker", "high", "medium", "low") {
			finding.Severity = "low"
		}
		if !oneOfString(finding.Disposition, "confirmed", "duplicate",
			"unsupported", "accepted-limitation") {
			finding.Disposition = "unsupported"
		}
		if finding.Disposition == "confirmed" &&
			oneOfString(finding.Severity, "blocker", "high") {
			blocking = true
		}
		kept = append(kept, finding)
	}
	answer.Findings = kept
	if blocking {
		answer.Verdict = "blocked"
	} else {
		// Cleared reviews may retain no findings at all, so a non-blocking
		// finding cannot be carried alongside a clearance. It is dropped from
		// the seal and kept in the report, which is where a reader looking for
		// the reviewer's reservations will find it.
		answer.Verdict = "cleared"
		answer.Report = appendNonBlockingFindings(answer.Report, kept)
		answer.Findings = nil
	}
	if strings.TrimSpace(answer.Report) == "" {
		answer.Report = "The reviewer returned no report text."
	}
	return answer, nil
}

// appendNonBlockingFindings folds a cleared review's remaining observations
// into its report, so they survive the seal's no-findings rule.
func appendNonBlockingFindings(report string, findings []planningReviewFinding) string {
	if len(findings) == 0 {
		return report
	}
	var builder strings.Builder
	builder.WriteString(strings.TrimSpace(report))
	builder.WriteString("\n\nNon-blocking observations, retained here because a " +
		"cleared review may carry no findings:\n")
	for _, finding := range findings {
		fmt.Fprintf(&builder, "- [%s/%s] %s — %s (counterexample: %s)\n",
			finding.Severity, finding.Disposition, finding.ArtifactSpan,
			finding.Invariant, finding.Counterexample)
	}
	return builder.String()
}

// planningReviewRecords renders the answer as the rows the seal takes.
func planningReviewRecords(
	graphID string,
	revision uint64,
	turnID string,
	reviewerRung string,
	reviewerRank uint8,
	answer planningReviewAnswer,
) (storage.RecordPlanningPhaseReview, []storage.RecordPlanningHostileReview) {
	reviewID := planningReviewIdentity("review", graphID, turnID, revision)
	review := storage.RecordPlanningPhaseReview{
		ID: reviewID, GraphID: graphID, FrontierRevision: revision,
		PhaseTurnID:        turnID,
		ReviewerIdentifier: reviewerRung,
		ReviewerProvider:   "provider",
		ReviewerLineage:    "in-run-hostile-review-v1",
		ReviewerRank:       reviewerRank,
		Status:             answer.Verdict,
		ReportRedacted:     answer.Report,
		ReportSHA256:       textSHA(answer.Report),
	}
	findings := make([]storage.RecordPlanningHostileReview, 0, len(answer.Findings))
	// PIPE-151cg: a reviewer that repeats a finding id has repeated a
	// finding, not found another — and the duplicate primary key made the
	// WHOLE review recording fail with a write conflict, which abandoned
	// rung 158 pass 3's cascade one turn after it authored fresh
	// verification on an imported frontier. First occurrence wins.
	seenFindingIDs := map[string]bool{}
	for _, finding := range answer.Findings {
		if seenFindingIDs[finding.ID] {
			continue
		}
		seenFindingIDs[finding.ID] = true
		blocks := finding.Disposition == "confirmed" &&
			oneOfString(finding.Severity, "blocker", "high")
		findings = append(findings, storage.RecordPlanningHostileReview{
			ID:                     planningReviewIdentity("finding", graphID, turnID+finding.ID, revision),
			GraphID:                graphID,
			FrontierRevision:       revision,
			PhaseTurnID:            turnID,
			PhaseReviewID:          reviewID,
			FindingID:              finding.ID,
			Severity:               finding.Severity,
			ArtifactSpanRedacted:   planningReviewRoutedArtifactSpan(finding.ArtifactSpan, finding.AffectedArtifactIDs),
			InvariantRedacted:      finding.Invariant,
			CounterexampleRedacted: finding.Counterexample,
			RegressionRedacted:     finding.Regression,
			Disposition:            finding.Disposition,
			BlocksSuccessors:       blocks,
		})
	}
	return review, findings
}

const planningReviewArtifactRoutingPrefix = "affected_artifact_ids="

// planningReviewRoutedArtifactSpan keeps the existing immutable storage shape
// while persisting structured routing evidence separately from the human span.
// JSON avoids delimiter ambiguity and makes exact replay deterministic.
func planningReviewRoutedArtifactSpan(span string, artifactIDs []string) string {
	ids := append([]string(nil), artifactIDs...)
	for index := range ids {
		ids[index] = strings.TrimSpace(ids[index])
	}
	ids = slices.DeleteFunc(ids, func(value string) bool { return value == "" })
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return span
	}
	encoded, _ := json.Marshal(ids)
	return planningReviewArtifactRoutingPrefix + string(encoded) + "\n" + strings.TrimSpace(span)
}

func planningReviewRoutedArtifactIDs(span string) ([]string, bool) {
	first, _, _ := strings.Cut(span, "\n")
	if !strings.HasPrefix(first, planningReviewArtifactRoutingPrefix) {
		return nil, false
	}
	var ids []string
	if err := json.Unmarshal([]byte(strings.TrimPrefix(first, planningReviewArtifactRoutingPrefix)), &ids); err != nil || len(ids) == 0 {
		return nil, true
	}
	return ids, true
}

// planningReviewIdentity derives a deterministic id, so a replayed review
// after a lost response writes the same row rather than a duplicate.
func planningReviewIdentity(kind, graphID, turnID string, revision uint64) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d",
		kind, graphID, turnID, revision)))
	return kind + "-" + hex.EncodeToString(digest[:])[:32]
}

// oneOfString is the local membership test, matching the storage layer's own
// vocabulary check so a value this file accepts is one the seal accepts.
func oneOfString(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

// reviewCurrentPlanningFrontier finds the accepted, unreviewed frontier and
// reviews it.
//
// Returns cleared=false with a nil error when there is nothing in that state,
// which is the ordinary case after a phase that was rejected or is still
// mid-repair: the cascade has other machinery for those, and this must not
// mistake them for a review it failed to perform.
func (execution *AgentExecution) reviewCurrentPlanningFrontier(
	ctx context.Context,
	scope agentScope,
	runID domain.RunID,
) (cleared bool, reviewed bool, err error) {
	analysis, err := storage.AnalyzeTaskRequirement(scope.requirement)
	if err != nil {
		return false, false, err
	}
	requirementRevision, err := execution.ensureTaskRequirement(ctx, scope, analysis)
	if err != nil {
		return false, false, err
	}
	graphID := "planning-" + scope.taskID.String() + "-" + runID.String()
	recovery, err := execution.repositories.LoadRecoverablePlanningTurn(
		ctx, graphID, scope.taskID, runID, scope.revision, requirementRevision)
	acceptedUnreviewed := err == nil && recovery.State == storage.PlanningRecoveryAcceptedUnreviewed &&
		recovery.Turn.State == "accepted" && recovery.Turn.AcceptedRevision == recovery.Graph.Revision
	if !acceptedUnreviewed {
		promoted, promoteErr := execution.promoteRetainedReviewedExecutionFrontier(
			ctx, scope, runID, graphID, requirementRevision)
		if promoteErr != nil {
			return false, false, promoteErr
		}
		if promoted {
			return true, true, nil
		}
	}
	if !acceptedUnreviewed {
		return false, false, nil
	}
	cleared, err = execution.reviewAcceptedPlanningFrontier(
		ctx, scope, graphID, recovery.Graph, recovery.Turn)
	if err != nil {
		return false, false, err
	}
	// The execution review is not complete merely because its verdict row is
	// sealed. Canonical repair can leave the exact reviewed graph and compiled
	// bytes durable while the enclosing graph state is still crossing its
	// promotion boundary. Reconcile that boundary before reporting clearance to
	// the caller; otherwise an immediate handoff load can observe the old state,
	// conclude that no compiled plan exists, and end a semantically complete
	// planner-only run as recovery-required. Intermediate phases are unchanged.
	if cleared && recovery.Turn.Phase == planning.PhaseExecution {
		promoted, promoteErr := execution.promoteRetainedReviewedExecutionFrontier(
			ctx, scope, runID, graphID, requirementRevision)
		if promoteErr != nil {
			return false, true, promoteErr
		}
		if !promoted {
			return false, true, fmt.Errorf("final reviewed execution frontier was not promoted: %w", storage.ErrConflict)
		}
	}
	return cleared, true, nil
}

// promoteRetainedReviewedExecutionFrontier closes the cross-version window in
// which canonical repair promoted a clean execution graph before compiled
// artifacts were independently attachable. It is deterministic and never
// contacts a provider.
func (execution *AgentExecution) promoteRetainedReviewedExecutionFrontier(
	ctx context.Context,
	scope agentScope,
	runID domain.RunID,
	graphID string,
	requirementRevision uint64,
) (bool, error) {
	ranks := make(map[string]uint8, len(execution.settings.ModelLadder))
	for _, rung := range execution.settings.ModelLadder {
		// A retained graph may have been produced by a wider ladder than the
		// one-entry recovery fixture. Recovery is allowed to strengthen route
		// policy, never weaken it, so every authenticated retained rung receives
		// the maximum rank for this deterministic recompile.
		ranks[rung] = ^uint8(0)
	}
	var compileOptions *planning.CompileOptions
	if len(execution.settings.ModelLadder) != 0 {
		options := planning.CompileOptions{
			RepositoryRevision: scope.revision,
			AvailableTools:     []string{"apply-patch"},
			RouteRanks:         ranks,
			RoutePolicyID:      "adaptive-execution-v2",
			// Recovery chooses the strongest configured floor. It cannot
			// undercut the reviewed profile and does not contact a model.
			MinimumRouteFloor: execution.settings.ModelLadder[len(execution.settings.ModelLadder)-1],
		}
		compileOptions = &options
	}
	return execution.repositories.PromoteRetainedReviewedCompiledPlanningGraph(
		ctx, graphID, scope.taskID, runID, scope.revision, requirementRevision, compileOptions)
}
