package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/retrieval/recallkey"
	"codeflux.dev/codeflux/internal/retrievalgate"
	"codeflux.dev/codeflux/internal/storage"
)

const (
	maximumReusableAtomsInContext = 4
	maximumReusableSourceBytes    = 12_000
)

// memoryPreflight is what the project already knows, gathered before the run
// plans anything.
//
// The order was the defect, not the machinery. Retrieval and registration both
// lived in recallKnownAtoms, which runs after the attempt loop has finished —
// so a run was told what it could have reused at the moment it could no longer
// use it, and the stage's report that the project held no earlier work was
// filed after the work was already rebuilt. Registration was implemented and
// worked; nothing ever read it in time to matter.
//
// Retrieve before planning, register after acceptance, record the influence
// between them. This is the first of those three.
type memoryPreflight struct {
	// candidates is everything the project holds that could conceivably apply,
	// before any gate has looked at it.
	candidates int
	// presented is what survived the gates and is put in front of the run.
	presented []presentedMemory
	// rejected is what did not, each with the reason it did not. A count of
	// zero presented items means one of two very different things — the project
	// holds nothing, or the project holds things this run must not reuse — and
	// a reader cannot tell them apart without the reasons.
	rejected []rejectedMemory
}

// presentedMemory is one reusable item, in the shape a run can act on.
type presentedMemory struct {
	name         string
	purpose      string
	why          string
	applicable   string
	avoid        string
	use          string
	assurance    string
	source       string
	artifactID   string
	revisionID   string
	contractHash string
	disposition  string
}

// rejectedMemory is one candidate that was not presented, and why.
type rejectedMemory struct {
	name   string
	code   string
	reason string
}

// runMemoryPreflight gathers, gates, and shapes what this run should be shown.
//
// Only verified, admitted atoms enter first-attempt context. Observation and
// hypothesis lessons are intentionally absent here: docs/plan.md permits them
// only as advisory material after a relevant gate has failed, never as
// pre-work authority. Keeping those surfaces separate prevents a plausible
// narrative from bypassing evidence maturity.
func (execution *AgentExecution) runMemoryPreflight(
	ctx context.Context,
	scope agentScope,
) memoryPreflight {
	var flight memoryPreflight
	if execution == nil || execution.repositories == nil {
		return flight
	}

	documented, err := execution.repositories.
		ListAtomDocumentationDiscoveryTextByProject(ctx, scope.projectID)
	if err == nil {
		flight.candidates += len(documented)
		artifacts, sourceErr := execution.repositories.
			ListProjectSourceArtifactsExcludingTask(
				ctx, scope.projectID, scope.taskID, 200)
		sources := map[string][]reusableFunctionSource{}
		if sourceErr == nil {
			sources = indexReusableFunctionSources(artifacts)
		}
		type rankedMemory struct {
			item  presentedMemory
			score int
		}
		var ranked []rankedMemory
		for _, atom := range documented {
			purpose := strings.TrimSpace(atom.Fields["Purpose"])
			name := purpose
			if name == "" {
				name = atom.AtomID.String()
			}
			if code, reason, refused := classifyAtomRefusalForTask(atom, scope.requirement); refused {
				flight.rejected = append(flight.rejected,
					rejectedMemory{name: traceOneLine(name, 60), code: code, reason: reason})
				continue
			}
			if len(atom.DependencyBindings) > 0 {
				flight.rejected = append(flight.rejected, rejectedMemory{
					name:   traceOneLine(name, 60),
					code:   "dependency-binding-incompatible",
					reason: "the candidate is a composition with dependencies; pre-work atom reuse currently admits only self-contained leaves",
				})
				continue
			}
			matches := sources[atom.NormalizedInputHash]
			if sourceErr != nil {
				flight.rejected = append(flight.rejected, rejectedMemory{
					name:   traceOneLine(name, 60),
					code:   "source-unavailable",
					reason: "prior source could not be read: " + sourceErr.Error(),
				})
				continue
			}
			if len(matches) == 0 {
				flight.rejected = append(flight.rejected, rejectedMemory{
					name:   traceOneLine(name, 60),
					code:   "implementation-binding-missing",
					reason: "the admitted normalized documentation has no matching prior source artifact",
				})
				continue
			}
			match := matches[0]
			if len(match.source) > maximumReusableSourceBytes {
				flight.rejected = append(flight.rejected, rejectedMemory{
					name:   traceOneLine(name, 60),
					code:   "context-budget-exceeded",
					reason: "the matching implementation is too large for bounded pre-work context",
				})
				continue
			}
			ranked = append(ranked, rankedMemory{score: atomRequirementOverlap(atom, scope.requirement), item: presentedMemory{
				name:         match.name,
				purpose:      traceOneLine(purpose, 240),
				why:          "deterministic requirement terms discovered this candidate; exact contract verification still decides reuse",
				applicable:   atom.Fields["Use when"],
				avoid:        atom.Fields["Do not use when"],
				use:          atom.Fields["Semantics"],
				assurance:    "verified and admitted documentation, bound to source contract " + shortHash(match.contractHash),
				source:       match.source,
				artifactID:   match.artifactID,
				revisionID:   atom.RevisionID,
				contractHash: match.contractHash,
			}})
		}
		sort.SliceStable(ranked, func(i, j int) bool {
			if ranked[i].score != ranked[j].score {
				return ranked[i].score > ranked[j].score
			}
			return ranked[i].item.name < ranked[j].item.name
		})
		for index, candidate := range ranked {
			if index >= maximumReusableAtomsInContext {
				flight.rejected = append(flight.rejected, rejectedMemory{
					name:   candidate.item.name,
					code:   "presentation-rank-limit",
					reason: "ranked below the bounded reusable-atom presentation set",
				})
				continue
			}
			flight.presented = append(flight.presented, candidate.item)
		}
	}

	tracef("memory", "preflight candidates=%d presented=%d rejected=%d",
		flight.candidates, len(flight.presented), len(flight.rejected))
	for _, refused := range flight.rejected {
		tracef("memory", "  rejected %s — %s", refused.name, refused.reason)
	}
	return flight
}

type reusableFunctionSource struct {
	name         string
	path         string
	artifactID   string
	source       string
	contractHash string
}

// indexReusableFunctionSources binds implementation text to the same exact
// contract hash final recall uses. Documentation discovers a candidate; only
// a source artifact whose normalized contract agrees can supply its code.
func indexReusableFunctionSources(
	artifacts []storage.Artifact,
) map[string][]reusableFunctionSource {
	indexed := map[string][]reusableFunctionSource{}
	seen := map[string]bool{}
	for _, artifact := range artifacts {
		content := string(artifact.Content)
		files := token.NewFileSet()
		tree, err := parser.ParseFile(files, "", content, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		documentationIdentities := documentedDeclarationIdentities(files, tree)
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Name == nil {
				continue
			}
			results := fieldNames(function.Type.Results)
			returnsError := false
			for _, result := range results {
				returnsError = returnsError || result == "error"
			}
			identity := documentationIdentities[function.Name.Name]
			if identity.semantic == "" || identity.normalized == "" {
				continue
			}
			contract := recallkey.NormalizedContract{
				Parameters: fieldNames(function.Type.Params), Results: results,
				ReturnsError:     returnsError,
				Effects:          effectsOf(producedFunction{Pure: !callsAnythingImpure(function)}),
				SemanticIdentity: identity.semantic,
			}
			hash := recallkey.ComputeContractHash(contract).String()
			key := identity.normalized + "\x00" + function.Name.Name
			if seen[key] {
				continue
			}
			// The structured registry documentation is already rendered above.
			// Starting at Func excludes the often multi-kilobyte source comment,
			// keeping implementation context focused on code rather than repeating
			// the same retrieval prose twice.
			start := files.Position(function.Type.Func).Offset
			end := files.Position(function.End()).Offset
			if start < 0 || end <= start || end > len(content) {
				continue
			}
			seen[key] = true
			indexed[identity.normalized] = append(indexed[identity.normalized], reusableFunctionSource{
				name: function.Name.Name, path: artifact.Path, artifactID: artifact.ID.String(),
				source: content[start:end], contractHash: hash,
			})
		}
	}
	return indexed
}

func atomRequirementOverlap(
	atom storage.AtomDocumentationDiscoveryText,
	requirement string,
) int {
	wanted := meaningfulWords(requirement)
	score := 0
	for word := range meaningfulWords(
		atom.Fields["Purpose"] + " " + atom.Fields["Retrieval concepts"],
	) {
		if wanted[word] {
			score++
		}
	}
	return score
}

// refuseAtomForTask decides whether a registered atom may be put in front of
// this run, and says why when it may not.
//
// The reasons are kept exact rather than collapsed into "not eligible". A
// reader looking at a run that reused nothing needs to tell "the project holds
// nothing" from "the project holds things this run was right to refuse", and
// one word covering both hides the second case entirely.
func refuseAtomForTask(
	atom storage.AtomDocumentationDiscoveryText, requirement string,
) (string, bool) {
	_, reason, refused := classifyAtomRefusalForTask(atom, requirement)
	return reason, refused
}

func classifyAtomRefusalForTask(
	atom storage.AtomDocumentationDiscoveryText, requirement string,
) (string, string, bool) {
	if strings.TrimSpace(atom.NormalizedInputHash) == "" {
		return "semantic-identity-missing", "no normalized documentation identity, so nothing pins its promised semantics", true
	}
	if strings.TrimSpace(atom.Fields["Purpose"]) == "" {
		return "purpose-missing", "no purpose recorded, so its applicability cannot be stated", true
	}
	// Word overlap, for the same reason the lesson ranking uses it: docs/plan.md
	// §0 holds the vector branch closed until a measured recall failure justifies
	// opening it, and TestAUDIT026 fails the build if production code reaches a
	// vector writer first. This is the measurement that gate is waiting for.
	wanted := meaningfulWords(requirement)
	if len(wanted) == 0 {
		return "", "", false
	}
	overlap := 0
	for word := range meaningfulWords(
		atom.Fields["Purpose"] + " " + atom.Fields["Retrieval concepts"],
	) {
		if wanted[word] {
			overlap++
		}
	}
	minimumOverlap := 2
	if len(wanted) == 1 {
		minimumOverlap = 1
	}
	if overlap < minimumOverlap {
		return "semantic-domain-mismatch", fmt.Sprintf("shares only %d substantive requirement term(s); conservative pre-work reuse requires %d", overlap, minimumOverlap), true
	}
	conceptOverlap := 0
	for word := range meaningfulWords(atom.Fields["Retrieval concepts"]) {
		if wanted[word] {
			conceptOverlap++
		}
	}
	minimumConceptOverlap := 2
	if len(wanted) == 1 {
		minimumConceptOverlap = 1
	}
	if conceptOverlap < minimumConceptOverlap {
		return "retrieval-concept-mismatch", fmt.Sprintf("shares only %d retrieval-concept term(s) with the requirement; conservative pre-work reuse requires %d because generic purpose words cannot establish atom applicability", conceptOverlap, minimumConceptOverlap), true
	}
	return "", "", false
}

// contextItems renders the preflight as something a run can decide about.
//
// Not a dump of the records. A run handed a stored row reads prose and forms an
// opinion; a run handed a named item, the reason it was retrieved, where it
// applies, where it does not, and an explicit instruction to use it unchanged,
// adapt it, or reject it with a reason, makes a decision — and a decision is
// the thing that can be recorded afterwards as influence.
func (flight memoryPreflight) contextItems() []agentloop.RepositoryContextItem {
	if len(flight.presented) == 0 {
		return nil
	}
	var body strings.Builder
	body.WriteString(
		"These are bounded candidates from this project's admitted atom registry, " +
			"each bound to matching prior source by exact normalized documentation identity. " +
			"Conservative documentation overlap discovered them; it does not prove that this task " +
			"needs them. Before writing an equivalent function, use the candidate " +
			"unchanged, adapt it, or reject it for a concrete incompatibility. Current " +
			"tests and final exact-contract verification remain authoritative.\n\n")
	for _, item := range flight.presented {
		fmt.Fprintf(&body, "Reusable item: %s\n", item.name)
		writeIfPresent(&body, "  Purpose", item.purpose)
		fmt.Fprintf(&body, "  Why retrieved: %s\n", item.why)
		writeIfPresent(&body, "  Applicability", item.applicable)
		writeIfPresent(&body, "  Do not use when", item.avoid)
		writeIfPresent(&body, "  Use", item.use)
		fmt.Fprintf(&body, "  Assurance: %s\n\n", item.assurance)
		fmt.Fprintf(&body, "  Registry revision: %s\n", item.revisionID)
		fmt.Fprintf(&body, "  Source artifact: %s\n", item.artifactID)
		fmt.Fprintf(&body, "  Contract hash: %s\n", item.contractHash)
		fmt.Fprintf(&body, "  Source:\n%s\n\n", item.source)
	}
	return []agentloop.RepositoryContextItem{
		agentContextItem("verified-reusable-atoms", body.String()),
		agentContextItem("atom-influence-reporting", flight.reportingInstruction()),
	}
}

func (flight memoryPreflight) reportingInstruction() string {
	var body strings.Builder
	body.WriteString("When you declare the work finished, include exactly one line for each reusable atom candidate shown above. Use this exact prefix followed by one JSON object: codeflux-atom-influence ")
	body.WriteString(`{"revision_id":"ID","action":"used|adapted|rejected","justification":"what you actually did and why"}`)
	body.WriteString(". Use used only when its implementation and contract-bearing behavior were preserved, adapted when it materially informed changed work, and rejected when it was not applicable. Required revision IDs:")
	for _, item := range flight.presented {
		body.WriteString(" ")
		body.WriteString(item.revisionID)
	}
	return body.String()
}

type atomInfluenceReport struct {
	RevisionID    string `json:"revision_id"`
	Action        string `json:"action"`
	Justification string `json:"justification"`
}

// recordReportedAtomInfluence persists only explicit completion-turn reports
// for exact admitted revisions this episode was shown. No disposition is
// inferred from a successful build or a later name/signature resemblance.
func (execution *AgentExecution) recordReportedAtomInfluence(
	ctx context.Context,
	episode storage.Episode,
	flight *memoryPreflight,
	completionMessage string,
) (recorded int, refused int) {
	if execution == nil || execution.repositories == nil || episode.ID.IsZero() || flight == nil {
		if flight == nil {
			return 0, 0
		}
		return 0, len(flight.presented)
	}
	presented := make(map[string]bool, len(flight.presented))
	for _, item := range flight.presented {
		presented[item.revisionID] = true
	}
	reports := map[string]atomInfluenceReport{}
	const prefix = "codeflux-atom-influence "
	for _, line := range strings.Split(completionMessage, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		var report atomInfluenceReport
		if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, prefix))), &report); err != nil {
			continue
		}
		report.RevisionID = strings.TrimSpace(report.RevisionID)
		report.Action = strings.TrimSpace(report.Action)
		report.Justification = strings.TrimSpace(report.Justification)
		if !presented[report.RevisionID] || report.Justification == "" || len(report.Justification) > 2048 {
			continue
		}
		if _, duplicate := reports[report.RevisionID]; duplicate {
			delete(reports, report.RevisionID)
			presented[report.RevisionID] = false
			continue
		}
		reports[report.RevisionID] = report
	}
	for index := range flight.presented {
		item := &flight.presented[index]
		report, ok := reports[item.revisionID]
		if !ok || !presented[item.revisionID] {
			refused++
			continue
		}
		action := retrievalgate.AgentInfluenceAction(report.Action)
		if action != retrievalgate.AgentInfluenceActionUsed &&
			action != retrievalgate.AgentInfluenceActionAdapted &&
			action != retrievalgate.AgentInfluenceActionRejected {
			refused++
			continue
		}
		revisionID, err := atomdoc.ParseDocumentationRevisionID(item.revisionID)
		if err != nil {
			refused++
			continue
		}
		digest := sha256.Sum256([]byte(episode.ID.String() + "\x00" + item.revisionID))
		identity := hex.EncodeToString(digest[:])
		_, err = execution.repositories.RecordAtomReuseInfluence(ctx, storage.RecordAtomReuseInfluence{
			ID: "atom-influence-" + identity, EpisodeID: episode.ID,
			RevisionID: revisionID, Action: action,
			JustificationRedacted: report.Justification,
			IdempotencyKey:        "completion-report-" + identity,
		})
		if err != nil {
			refused++
			continue
		}
		item.disposition = string(action)
		recorded++
	}
	return recorded, refused
}

// summary is the one line a run's record carries about what memory did for it.
func (flight memoryPreflight) summary() string {
	if flight.candidates == 0 {
		return "the project holds nothing earlier to reuse"
	}
	return fmt.Sprintf(
		"%d candidate(s) found, %d presented, %d refused",
		flight.candidates, len(flight.presented), len(flight.rejected))
}

// evidence is the durable, non-prose identity of what pre-work reuse exposed.
// It is written into both planning and final recall rows, so a reviewer can
// compare what was available before the first write with what the produced
// contracts ultimately matched without trusting a model's explanation.
func (flight memoryPreflight) evidence() map[string]any {
	presented := make([]map[string]string, 0, len(flight.presented))
	for _, item := range flight.presented {
		presented = append(presented, map[string]string{
			"name": item.name, "registry_revision": item.revisionID,
			"source_artifact": item.artifactID,
			"contract_hash":   item.contractHash,
			"disposition":     map[bool]string{true: item.disposition, false: "retrieved-only"}[item.disposition != ""],
		})
	}
	refused := make([]map[string]string, 0, len(flight.rejected))
	refusalTaxonomy := map[string]int{}
	for _, item := range flight.rejected {
		code := item.code
		if code == "" {
			code = "unclassified"
		}
		refused = append(refused, map[string]string{
			"name": item.name, "code": code, "reason": item.reason,
		})
		refusalTaxonomy[code]++
	}
	return map[string]any{
		"candidates_considered": flight.candidates,
		"candidates_presented":  len(flight.presented),
		"candidates_refused":    len(flight.rejected),
		"presented":             presented,
		"refused":               refused,
		"refusal_taxonomy":      refusalTaxonomy,
		"advisory_presented":    0,
	}
}

// writeIfPresent skips a field the documentation left empty, rather than
// printing a heading with nothing under it.
func writeIfPresent(body *strings.Builder, label, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	fmt.Fprintf(body, "%s: %s\n", label, strings.TrimSpace(value))
}

// shortHash keeps a contract hash readable in a line a person reads.
func shortHash(hash string) string {
	if len(hash) <= 12 {
		return hash
	}
	return hash[:12]
}
