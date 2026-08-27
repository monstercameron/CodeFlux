package coordinator

// Stage 65's round driver (PIPE-043): a reviewer with no hand in writing the
// code evaluates the produced change against the SPECIFICATION — the
// requirement and its acceptance examples — round by round, resolving open
// findings that do not survive re-examination and raising confirmed new
// ones, until every finding is resolved or a round closes nothing.
// RunIndependentReviewRounds owns the loop discipline; this file supplies
// the one thing checks.go's Unestablished marker said was missing: a real
// pipeline.IndependentReviewRoundFunc over a real run's change and
// specification, driven by an actual model turn per round.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
)

// independentReviewFinding is one open finding across rounds. The reviewer
// must anchor every finding to the specification clause it violates — a
// finding that cannot name its clause is judging the implementation against
// taste, which is exactly what PIPE-043's basis rule exists to refuse.
type independentReviewFinding struct {
	ID                  string `json:"id"`
	SpecificationClause string `json:"specification_clause"`
	Claim               string `json:"claim"`
	Severity            string `json:"severity"`
	Where               string `json:"where"`
}

type independentReviewAnswer struct {
	Resolved []struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	} `json:"resolved"`
	Raised []independentReviewFinding `json:"raised"`
}

// SchemaFlux adoption (PIPE-165c): RECORD, not adopt.
//
// Three blockers, the first two categorical across every consumer site:
//
//  1. THERE IS NO IMPORTABLE SURFACE. SchemaFlux's schema construction is
//     internal/ops/jsonschema.go's jsonSchemaFor -- unexported, and inside
//     internal/, so Go's own rule keeps it out of this module. Of the 191
//     exported functions in the root package, none builds a schema and none
//     decodes a reply; they are provider-CALLING operations (Extract,
//     Generate, Classify) plus error classification and control-flow sugar.
//  2. THE SCHEMA BYTES MAY NOT MOVE (non-negotiable (b)). Every planning
//     dispatch stores SchemaSHA256 over exactly these bytes, and two sites
//     revalidate a stored turn against freshly rendered ones, so a generator
//     emitting equivalent-but-reordered JSON would invalidate stored turns
//     and break resume. pipe165c_schema_bytes_test.go pins this.
//  3. REJECTION AUTHORITY STAYS HERE (their 19.2.5). SchemaFlux cannot yet
//     observe contract-level degradation, so decode-rejection semantics
//     remain CodeFlux's -- adopting their decode would weaken the rejection
//     machinery rung 6 was fixed with.
//
// Site-specific: static schema, so again blocker 2 is what binds. The reply
// is decoded straight into this stage's own typed answer and judged by the
// review's own rules; there is no schema-conformance step for SchemaFlux to
// take over that our decode does not already own.
func independentReviewSchema() *providers.StructuredOutputRequirement {
	return &providers.StructuredOutputRequirement{
		Name: "codeflux_independent_review", Strict: true,
		Description: "one round of specification-basis independent review",
		Schema: json.RawMessage(`{"type":"object","properties":{
			"resolved":{"type":"array","maxItems":16,"items":{"type":"object","properties":{
				"id":{"type":"string","maxLength":80},
				"reason":{"type":"string","minLength":1,"maxLength":600}},
				"required":["id","reason"],"additionalProperties":false}},
			"raised":{"type":"array","maxItems":8,"items":{"type":"object","properties":{
				"id":{"type":"string","minLength":1,"maxLength":80},
				"specification_clause":{"type":"string","minLength":1,"maxLength":600},
				"claim":{"type":"string","minLength":1,"maxLength":800},
				"severity":{"type":"string","enum":["blocker","major"]},
				"where":{"type":"string","maxLength":200}},
				"required":["id","specification_clause","claim","severity","where"],
				"additionalProperties":false}}},
			"required":["resolved","raised"],"additionalProperties":false}`),
	}
}

// independentReviewChangeText renders the run's own change set for the
// reviewer: every attributed file's full content, bounded so one huge file
// cannot starve the rest of the prompt.
func independentReviewChangeText(
	worktree string, attribution changeAttribution,
) (string, error) {
	files := attributionFiles(attribution)
	if len(files) == 0 {
		produced, err := producedGoFiles(worktree)
		if err != nil {
			return "", err
		}
		files = produced
	}
	sort.Strings(files)
	const perFileCap = 24_000
	const totalCap = 96_000
	var builder strings.Builder
	for _, file := range files {
		content, err := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(file)))
		if err != nil {
			continue
		}
		text := string(content)
		if len(text) > perFileCap {
			text = text[:perFileCap] + "\n... (truncated)"
		}
		fmt.Fprintf(&builder, "--- %s ---\n%s\n", file, text)
		if builder.Len() > totalCap {
			builder.WriteString("... (further files truncated)\n")
			break
		}
	}
	if builder.Len() == 0 {
		return "", fmt.Errorf("the run's change set is empty; there is no diff to review")
	}
	return builder.String(), nil
}

const independentReviewBrief = "You are an independent critic who had no " +
	"hand in writing this change. Judge the change ONLY against the " +
	"specification below — the requirement text and its acceptance " +
	"examples — never against the implementation's own comments, naming, " +
	"or your stylistic preferences. Raise a finding only for a genuine " +
	"violation of the specification: behaviour the specification demands " +
	"that the change does not deliver, behaviour the specification forbids " +
	"that the change performs, or an acceptance example the change cannot " +
	"satisfy. Every finding must quote the exact specification clause it " +
	"violates. Style, verbosity, alternative designs, and improvements the " +
	"specification does not require are NOT findings. For each currently " +
	"open finding, re-examine it: resolve it (with the reason) if it is " +
	"factually wrong, judges taste rather than the specification, or the " +
	"change in fact satisfies the clause it cites; keep it open only if it " +
	"still stands. Then raise any new confirmed finding, at most a handful. " +
	"An empty raised list and every open finding resolved is the correct " +
	"answer for a change that satisfies its specification."

// independentReviewRounds builds the per-round driver over this run's
// specification and change set. Round state — the open findings — lives in
// the closure; RunIndependentReviewRounds owns when to stop.
func (execution *AgentExecution) independentReviewRounds(
	ctx context.Context, scope agentScope, changeText string,
) (pipeline.IndependentReviewRoundFunc, func() []independentReviewFinding) {
	open := map[string]independentReviewFinding{}
	openFindings := func() []independentReviewFinding {
		remaining := make([]independentReviewFinding, 0, len(open))
		for _, finding := range open {
			remaining = append(remaining, finding)
		}
		sort.Slice(remaining, func(i, j int) bool { return remaining[i].ID < remaining[j].ID })
		return remaining
	}
	return func(round int) (pipeline.IndependentReviewRoundResult, error) {
		// The configured planning rung's model at low effort where the ladder
		// carries that rung — the same latency judgment planningPhaseReviewRung
		// makes for the cascade's own intermediate reviews.
		reviewerRung := execution.settings.PlanningRung
		if rung, err := pipeline.ParseRung(reviewerRung); err == nil {
			rung.Effort = pipeline.EffortLow
			for _, candidate := range execution.settings.ModelLadder {
				if candidate == rung.String() {
					reviewerRung = candidate
				}
			}
		}
		reviewer, err := execution.escalate(reviewerRung)
		if err != nil {
			return pipeline.IndependentReviewRoundResult{}, err
		}
		openList := make([]independentReviewFinding, 0, len(open))
		for _, finding := range open {
			openList = append(openList, finding)
		}
		sort.Slice(openList, func(i, j int) bool { return openList[i].ID < openList[j].ID })
		openJSON, _ := json.Marshal(openList)
		turn, err := reviewer.ObserveThink(ctx, agentloop.ModelInput{
			TaskGoal: strings.TrimSpace(scope.requirement),
			RepositoryContext: []agentloop.RepositoryContextItem{
				agentContextItem("independent-review/brief", independentReviewBrief),
				agentContextItem("independent-review/change.txt", changeText),
				agentContextItem("independent-review/open-findings.json", string(openJSON)),
				agentContextItem("independent-review/round",
					fmt.Sprintf("This is round %d.", round)),
			},
			StructuredOutput: independentReviewSchema(),
		})
		if err != nil {
			return pipeline.IndependentReviewRoundResult{}, err
		}
		var answer independentReviewAnswer
		if decodeErr := json.Unmarshal(
			[]byte(turn.MessageRedacted), &answer); decodeErr != nil {
			return pipeline.IndependentReviewRoundResult{}, fmt.Errorf(
				"the reviewer's answer did not decode: %w", decodeErr)
		}
		for _, resolved := range answer.Resolved {
			delete(open, resolved.ID)
		}
		raised := 0
		for _, finding := range answer.Raised {
			if _, exists := open[finding.ID]; exists {
				// A reviewer that re-raises an open finding has repeated it,
				// not found another (the PIPE-151cg lesson, applied here).
				continue
			}
			open[finding.ID] = finding
			raised++
		}
		return pipeline.IndependentReviewRoundResult{
			StillOpen: len(open), Raised: raised,
		}, nil
	}, openFindings
}
