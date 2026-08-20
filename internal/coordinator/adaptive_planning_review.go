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
	"fmt"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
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
const maximumAdaptivePlanningPhases = 18

// planningReviewFinding is one defect the reviewer claims to have found, in
// the shape the seal requires.
type planningReviewFinding struct {
	ID string `json:"id"`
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
			`"severity":{"type":"string","enum":["blocker","high","medium","low"]},` +
			`"artifact_span":{"type":"string","maxLength":2000},` +
			`"invariant":{"type":"string","maxLength":2000},` +
			`"counterexample":{"type":"string","maxLength":4000},` +
			`"regression":{"type":"string","maxLength":2000},` +
			`"disposition":{"type":"string","enum":["confirmed","duplicate","unsupported","accepted-limitation"]}},` +
			`"required":["id","severity","artifact_span","invariant","counterexample","regression","disposition"],` +
			`"additionalProperties":false}}},` +
			`"required":["verdict","report","findings"],"additionalProperties":false}`),
	}
}

// planningReviewInstruction is the reviewer's whole brief.
//
// It asks for refutation and says what does not count, because the failure
// mode of an automated reviewer is agreeable prose. The instruction to clear
// when nothing is found is equally explicit: a reviewer that manufactures a
// finding to look diligent blocks correct work, and this one is in the path of
// every phase of every run.
func planningReviewInstruction(phase planning.PhaseKind, schema string) string {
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
		"THIS IS ONE PHASE, NOT THE FINISHED PROGRAM. The cascade decides " +
		"interfaces, then semantics, then architecture, then behaviour, then " +
		"verification, then execution. Each phase's artifact can only express " +
		"what its own schema has fields for, and later phases decide the rest. " +
		"A finding must name something THIS artifact could have expressed " +
		"differently using the fields it actually has. That a later phase might " +
		"still get something wrong is not a defect in this one, and restating " +
		"the requirement as an invariant this phase does not have the vocabulary " +
		"to encode blocks work that no repair can unblock.\n\n" +
		"The schema this phase answers with is below. If the property you want " +
		"to require has no field here, it is not this phase's to require.\n" +
		schema + "\n\n" +
		"IF YOU CANNOT BREAK IT, CLEAR IT. Return verdict \"cleared\" with an empty " +
		"findings list. Inventing a finding to appear thorough stops correct work, " +
		"and you are in the path of every phase of every run."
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
	route, producerRank, err := adaptivePlanningRoute(
		execution.settings, scope.requirement, 1)
	if err != nil {
		return false, err
	}
	// One rung above the producer where the ladder allows it. A reviewer no
	// stronger than the producer mostly agrees with the producer, which is the
	// cheapest way to make a review boundary meaningless.
	reviewerRung, reviewerRank := reviewerRungAbove(
		execution.settings.ModelLadder, execution.settings.PlanningRung,
		route.Rung, producerRank)
	reviewer, err := execution.escalate(reviewerRung)
	if err != nil {
		return false, err
	}

	frontier, err := json.Marshal(graph)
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
		StructuredOutput: planningReviewSchema(),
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
	if err := execution.repositories.RecordSealedPlanningPhaseReview(ctx,
		storage.RecordSealedPlanningPhaseReview{Review: review, Findings: findings},
	); err != nil {
		return false, err
	}
	return review.Status == "cleared", nil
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
	for _, finding := range answer.Findings {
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
			ArtifactSpanRedacted:   finding.ArtifactSpan,
			InvariantRedacted:      finding.Invariant,
			CounterexampleRedacted: finding.Counterexample,
			RegressionRedacted:     finding.Regression,
			Disposition:            finding.Disposition,
			BlocksSuccessors:       blocks,
		})
	}
	return review, findings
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
	if err != nil || recovery.State != storage.PlanningRecoveryAcceptedUnreviewed ||
		recovery.Turn.State != "accepted" ||
		recovery.Turn.AcceptedRevision != recovery.Graph.Revision {
		return false, false, nil
	}
	cleared, err = execution.reviewAcceptedPlanningFrontier(
		ctx, scope, graphID, recovery.Graph, recovery.Turn)
	if err != nil {
		return false, false, err
	}
	return cleared, true, nil
}
