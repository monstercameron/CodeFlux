package coordinator

// PIPE-148z, the assembly half. final_evidence_report.go holds the pieces that
// transcribe one kind of provenance; this file joins them into the report and
// is the one place that decides a run HAS enough to be reported on.
//
// It performs no I/O on purpose. Every value arrives in finalEvidenceProvenance
// already read from a durable record, which is what makes "did the run really
// hold this" a question with one answer per field instead of a question about
// what a repository returned on a bad day. The caller does the reading; this
// decides whether what was read is a report.

import (
	"fmt"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
)

// finalEvidenceProvenance is exactly what a run must hold for a report to
// exist. Nothing here has a default: a zero value is a missing fact, and a
// missing fact is a refusal rather than a substitution.
type finalEvidenceProvenance struct {
	TaskID               domain.TaskID
	RequirementRevision  uint64
	AcceptedPlanRevision uint64
	// PlanApprovalRequired is the accepted plan revision's own
	// approval_required. When false, PlanApproval may legitimately be zero:
	// a routine-risk plan proceeds under its risk classification.
	PlanApprovalRequired       bool
	PlanApproval               reportevidence.ApprovalUse
	AdditionalApprovals        []reportevidence.ApprovalUse
	BaseRevision               string
	DiffIdentity               string
	RiskClassificationRevision uint64
	Risk                       domain.RiskLevel
	RiskExplanation            string
	GraphRevisionID            domain.GraphRevisionID
	GraphNodeIDs               []domain.NodeID
	Validation                 agentloop.ValidationReport
	// CitableValidationRuns holds the validation identities proven to have an
	// authoritative intent and result row. Empty is the live case today: the
	// production completion path records plan validation attributions and
	// creates no validation_run_intent, so nothing it produces is citable.
	CitableValidationRuns map[string]bool
	ChangedFiles          []reportevidence.ChangedFile
	Versions              []reportevidence.VersionBinding
	Metrics               reportevidence.ForecastActual
}

// assembleFinalEvidenceReport builds the report, or refuses naming the first
// piece of provenance the run does not hold.
//
// The order of the checks is the order a reader would ask the questions in --
// whose task, against which requirement and plan, on whose authority, over
// which tree, at what risk, against which graph -- so a refusal reads as the
// first unanswerable question rather than as an arbitrary field name.
//
// CreatedAt is deliberately left zero: RecordFinalEvidenceReport assigns it
// and refuses a report that arrives with one already set, because the seal
// time is the repository's fact, not the caller's.
func assembleFinalEvidenceReport(
	provenance finalEvidenceProvenance,
) (reportevidence.Report, error) {
	if provenance.TaskID.IsZero() {
		return reportevidence.Report{}, missingProvenance("task_id",
			"the completion carries no task identity")
	}
	if provenance.RequirementRevision == 0 {
		return reportevidence.Report{}, missingProvenance("requirement_revision",
			"no accepted requirement revision was recorded for this task")
	}
	if provenance.AcceptedPlanRevision == 0 {
		return reportevidence.Report{}, missingProvenance("accepted_plan_revision",
			"no accepted plan revision was recorded for this run")
	}
	if provenance.PlanApproval.ApprovalID.IsZero() && provenance.PlanApprovalRequired {
		return reportevidence.Report{}, missingProvenance("plan_approval_id",
			"the plan required approval and none was recorded for this task")
	}
	// Validate() requires a CITED plan approval to be GRANTED and present in
	// the report. A pending or denied approval is a real state, and a report
	// that listed it as the authority the work proceeded under would be
	// claiming permission that was never given. A plan that required no
	// approval cites none and this rule has nothing to check.
	if !provenance.PlanApproval.ApprovalID.IsZero() &&
		provenance.PlanApproval.State != domain.ApprovalRequestStateGranted {
		return reportevidence.Report{}, missingProvenance("plan_approval_id",
			fmt.Sprintf("the plan approval is %q rather than granted, so there "+
				"is no authority for this work to be reported under",
				provenance.PlanApproval.State))
	}
	if !lowerHexOfLength(provenance.BaseRevision, 40) &&
		!lowerHexOfLength(provenance.BaseRevision, 64) {
		return reportevidence.Report{}, missingProvenance("base_revision",
			"the run's worktree binding carries no Git base revision")
	}
	if !lowerHexOfLength(provenance.DiffIdentity, 64) {
		return reportevidence.Report{}, missingProvenance("diff_identity",
			"the run's produced tree has no computed diff identity")
	}
	if provenance.RiskClassificationRevision == 0 || !provenance.Risk.IsValid() {
		return reportevidence.Report{}, missingProvenance("risk",
			"no risk classification revision was persisted for this task")
	}
	// Validate() requires a non-empty, trimmed risk explanation and the table
	// enforces it again as a CHECK. Refusing here names the missing record --
	// the classification carried no explanation -- instead of surfacing as a
	// complaint about the report's text bounds.
	if strings.TrimSpace(provenance.RiskExplanation) == "" {
		return reportevidence.Report{}, missingProvenance("risk_explanation",
			"the persisted risk classification carries no explanation text")
	}
	if provenance.GraphRevisionID.IsZero() {
		return reportevidence.Report{}, missingProvenance("graph_revision_id",
			"no sealed task graph revision was recorded for this task")
	}

	checks, err := validationChecksFromReport(
		provenance.Validation, provenance.DiffIdentity,
		provenance.CitableValidationRuns)
	if err != nil {
		return reportevidence.Report{}, err
	}
	if err := requireEveryVersionKind(provenance.Versions); err != nil {
		return reportevidence.Report{}, err
	}
	claim, err := completionClaim(provenance, checks)
	if err != nil {
		return reportevidence.Report{}, err
	}

	approvals := append([]reportevidence.ApprovalUse(nil), provenance.AdditionalApprovals...)
	if !provenance.PlanApproval.ApprovalID.IsZero() {
		approvals = append([]reportevidence.ApprovalUse{provenance.PlanApproval},
			provenance.AdditionalApprovals...)
	}
	runIDs := make([]string, 0, len(checks))
	for _, check := range checks {
		if check.ValidationRunID != "" {
			runIDs = append(runIDs, check.ValidationRunID)
		}
	}

	report := reportevidence.Report{
		ID: finalEvidenceReportID(provenance.TaskID, provenance.DiffIdentity,
			provenance.AcceptedPlanRevision, runIDs),
		TaskID:                     provenance.TaskID,
		RequirementRevision:        provenance.RequirementRevision,
		AcceptedPlanRevision:       provenance.AcceptedPlanRevision,
		PlanApprovalRequired:       provenance.PlanApprovalRequired,
		PlanApprovalID:             provenance.PlanApproval.ApprovalID,
		BaseRevision:               provenance.BaseRevision,
		DiffIdentity:               provenance.DiffIdentity,
		RiskClassificationRevision: provenance.RiskClassificationRevision,
		Risk:                       provenance.Risk,
		RiskExplanation:            boundedReportText(provenance.RiskExplanation),
		GraphRevisionID:            provenance.GraphRevisionID,
		Metrics:                    provenance.Metrics,
		ChangedFiles:               provenance.ChangedFiles,
		Validations:                checks,
		Approvals:                  approvals,
		Versions:                   provenance.Versions,
		Claims:                     []reportevidence.Claim{claim},
		IdempotencyKey: finalEvidenceIdempotencyKey(
			provenance.DiffIdentity, provenance.AcceptedPlanRevision),
	}
	report.Limitations = completionLimitations(checks)
	// The file list's own imprecision travels with the report rather than
	// living in this package's comments: added and modified are not separable
	// from a numstat diff, and a reviewer reading "modified" deserves to know
	// which part of that is read and which is inferred.
	if inferred := changedFileStatusLimitation(report.ChangedFiles); inferred != "" {
		report.Limitations = append(report.Limitations, inferred)
	}
	return report, nil
}

// requireEveryVersionKind enforces the report's own rule that model, provider,
// tool and policy are each named.
//
// The rule is worth having because the alternative is a report that silently
// omits the binding that later explains a regression. A binding whose value is
// genuinely unknown is representable -- Known false with a reason -- so the
// caller is never forced to invent a version to satisfy this; it is forced to
// say which of the four it could not determine, and why.
func requireEveryVersionKind(versions []reportevidence.VersionBinding) error {
	present := map[reportevidence.VersionKind]bool{}
	for _, version := range versions {
		present[version.Kind] = true
	}
	for _, required := range []reportevidence.VersionKind{
		reportevidence.VersionModel, reportevidence.VersionProvider,
		reportevidence.VersionTool, reportevidence.VersionPolicy,
	} {
		if !present[required] {
			return missingProvenance("versions", fmt.Sprintf(
				"the run recorded no %s version binding, and the report may "+
					"not omit one of the four", required))
		}
	}
	return nil
}

// completionClaim states the one thing a completed run has actually
// established, at the strongest guarantee its provenance supports and no
// stronger.
//
// The guarantee is chosen from what can be CITED, not from how the run felt:
//
//   - contract-checked, when passed validation runs are citable by durable
//     identity. Validate() enforces that this level cite validation
//     provenance, and the repository independently re-verifies each cited run
//     is passed, current, and exact-bound to this diff.
//   - runtime-only otherwise. The commands did run and their outcomes are
//     recorded, but with no durable validation-run row to cite, claiming a
//     checked contract would assert provenance a reviewer cannot follow.
//
// The second case is the live one today: the production completion path
// records plan validation attributions and never creates validation_run_intent
// rows, so nothing a real run holds can be cited. Recording that as
// runtime-only is the honest reading, and it keeps the report writable instead
// of blocking every real task on provenance the pipeline does not yet produce.
func completionClaim(
	provenance finalEvidenceProvenance, checks []reportevidence.ValidationCheck,
) (reportevidence.Claim, error) {
	if len(provenance.GraphNodeIDs) == 0 {
		return reportevidence.Claim{}, missingProvenance("claims.links",
			"the task graph revision names no node this claim could be "+
				"attributed to, so the claim would carry no provenance")
	}
	nodes := provenance.GraphNodeIDs
	if len(nodes) > reportevidence.MaximumLinksPerClaim {
		nodes = nodes[:reportevidence.MaximumLinksPerClaim]
	}

	var citable []string
	for _, check := range checks {
		if check.ValidationRunID != "" &&
			check.Status == reportevidence.ValidationPassed {
			citable = append(citable, check.ValidationRunID)
		}
	}
	if len(citable) > reportevidence.MaximumLinksPerClaim {
		citable = citable[:reportevidence.MaximumLinksPerClaim]
	}

	required, passed := 0, 0
	for _, check := range checks {
		if !check.Required {
			continue
		}
		required++
		if check.Status == reportevidence.ValidationPassed {
			passed++
		}
	}

	claim := reportevidence.Claim{
		ID: "completion-validation",
		Statement: fmt.Sprintf(
			"%d of %d required validation command(s) in this run's profile "+
				"completed as passed against the reported diff.",
			passed, required),
		Scope:        "the run's own produced change at the reported diff identity",
		Boundary:     reportevidence.BoundaryInternal,
		GraphNodeIDs: nodes,
	}
	// Contract-checked is bounded by the REQUIRED gates, not merely by what
	// happens to be citable. Deciding it from the citable set alone lets a run
	// with one required check failed and another passed and citable carry the
	// strongest level this file has, because the failed check simply never
	// enters the citable set. The prose Statement would still read "1 of 2
	// required validation command(s) ... completed as passed" and be true --
	// but Guarantee is the typed field a gate is written against, and a
	// consumer reading it rather than parsing the sentence would accept a
	// completion the run did not earn. Fails closed, which is the repository's
	// standing rule for a derived property.
	if len(citable) > 0 && passed == required {
		claim.Guarantee = domain.AssuranceLevelContractChecked
		claim.GuaranteeReason = "every cited validation run is recorded as " +
			"passed and exact-bound to this diff."
		claim.ValidationRunIDs = citable
		return claim, nil
	}
	if passed != required {
		// The citations stay: they are true provenance for what did run, and a
		// runtime-only claim is permitted to cite them. Dropping them would
		// lose evidence to report a weaker level, which is the opposite trade.
		claim.Guarantee = domain.AssuranceLevelRuntimeOnly
		claim.GuaranteeReason = fmt.Sprintf(
			"%d of %d required validation command(s) did not complete as "+
				"passed, so the recorded outcomes evidence what this run did "+
				"rather than a satisfied contract.", required-passed, required)
		claim.ValidationRunIDs = citable
		return claim, nil
	}
	claim.Guarantee = domain.AssuranceLevelRuntimeOnly
	claim.GuaranteeReason = "the validation commands were executed and their " +
		"outcomes recorded, but no durable validation-run identity is " +
		"citable for them, so this is an observed-runtime result rather " +
		"than a checked contract."
	return claim, nil
}

// completionLimitations states, in the report itself, what a reviewer must not
// read into it. Every entry is a fact about this report, not boilerplate.
func completionLimitations(
	checks []reportevidence.ValidationCheck,
) []string {
	var limitations []string
	uncitable := 0
	for _, check := range checks {
		if check.ValidationRunID == "" {
			uncitable++
		}
	}
	if uncitable > 0 {
		limitations = append(limitations, boundedReportText(fmt.Sprintf(
			"%d validation check(s) carry no durable validation-run identity, "+
				"so their outcomes are reported without a run a reviewer can "+
				"independently re-read.", uncitable)))
	}
	var unsettled []string
	for _, check := range checks {
		if check.Status != reportevidence.ValidationPassed {
			unsettled = append(unsettled, check.CheckID)
		}
	}
	if len(unsettled) > 0 {
		limitations = append(limitations, boundedReportText(
			"the following checks did not pass: "+
				strings.Join(unsettled, ", ")))
	}
	return limitations
}

// lowerHexOfLength is the report's own identity shape, restated here so a
// refusal can name the field before Validate() names the format.
func lowerHexOfLength(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for index := 0; index < len(value); index++ {
		character := value[index]
		if (character < '0' || character > '9') &&
			(character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}
