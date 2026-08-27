package coordinator

// PIPE-148z, the reading half. final_evidence_report_assembly.go decides
// whether a run has enough to be reported on; this file is the only place that
// goes to durable storage to find out.
//
// Split deliberately: the assembly is pure, so "would this run be reported on"
// is answerable in a unit test without a database, and every refusal it can
// produce is reachable by removing one field. What is left here is I/O and the
// one judgement I/O forces -- what to do when a read fails -- which is always
// the same thing: name the field, refuse, and let the caller continue.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/checkpoint"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/storage"
)

// taskDiffReader is the narrow slice of gitwork.Service this file needs, named
// so a test can supply the diff without a Git worktree.
type taskDiffReader interface {
	GetTaskDiff(context.Context, gitwork.TaskDiffQuery) (gitwork.TaskDiff, error)
}

// gatherFinalEvidenceProvenance reads everything the report needs from durable
// records, refusing by name at the first thing this run does not hold.
//
// The validation report is passed in rather than re-read: it is the exact
// evidence this completion is founded on, already in the caller's hand. Every
// other value comes from storage, because the alternative -- carrying them
// down through the call chain -- is how a field ends up sourced from whatever
// was convenient rather than from the record that owns it.
func (execution *AgentExecution) gatherFinalEvidenceProvenance(
	ctx context.Context,
	scope agentScope,
	runID domain.RunID,
	validation agentloop.ValidationReport,
	diffs taskDiffReader,
) (finalEvidenceProvenance, error) {
	taskID := scope.taskID
	provenance := finalEvidenceProvenance{TaskID: taskID, Validation: validation}

	planRevision, err := execution.repositories.GetCurrentPlanRevision(ctx, taskID)
	if err != nil {
		return provenance, missingProvenance("accepted_plan_revision",
			"the task's current plan revision could not be read: "+err.Error())
	}
	provenance.RequirementRevision = planRevision.RequirementRevision
	provenance.AcceptedPlanRevision = planRevision.Revision

	// The plan approval is the authority the work proceeded under. Its
	// identity lives on the plan revision; its STATE does not, and a report
	// may not describe an approval it never read the state of. A routine-risk
	// plan requires no approval by design (agent_plan_repository derives
	// approval_required from the risk level), and for those the absent
	// identity is a fact the report records rather than missing provenance:
	// the authority the work proceeded under is the risk classification this
	// report already carries. A plan that REQUIRED approval and has none is
	// still a refusal.
	provenance.PlanApprovalRequired = planRevision.ApprovalRequired
	if planRevision.ApprovalID == nil || planRevision.ApprovalID.IsZero() {
		if planRevision.ApprovalRequired {
			return provenance, missingProvenance("plan_approval_id",
				"the accepted plan revision required approval but carries no approval identity")
		}
	} else {
		approval, err := execution.repositories.GetApproval(ctx, taskID, *planRevision.ApprovalID)
		if err != nil {
			return provenance, missingProvenance("plan_approval_id",
				"the plan approval could not be read: "+err.Error())
		}
		provenance.PlanApproval = reportevidence.ApprovalUse{
			ApprovalID: approval.ID, State: approval.State,
			Scope: boundedReportText(approval.Scope),
		}
		// AuthorityUsed may only be recorded for a granted approval; the
		// assembly refuses an ungranted one anyway, and setting this only
		// when granted keeps the two rules from disagreeing.
		if approval.State == domain.ApprovalRequestStateGranted {
			provenance.PlanApproval.AuthorityUsed = "accepted plan revision approval"
		}
	}

	// One diff read answers three fields, and answers them the way the
	// acceptance path will later recompute them: ObserveAcceptance compares
	// the sealed report against gitwork's ComputeDiffIdentity, so the report
	// must carry that identity and not some other digest of the same tree.
	diff, err := diffs.GetTaskDiff(ctx, gitwork.TaskDiffQuery{TaskID: taskID})
	if err != nil {
		return provenance, missingProvenance("diff_identity",
			"the task diff could not be computed: "+err.Error())
	}
	provenance.DiffIdentity = diff.Identity
	provenance.BaseRevision = diff.BaseRevision
	provenance.ChangedFiles = changedFilesFromDiff(diff, scope.worktree)

	risk, err := execution.repositories.GetLatestTaskRiskClassification(ctx, taskID)
	if err != nil {
		return provenance, missingProvenance("risk",
			"no risk classification has been persisted for this task: "+err.Error())
	}
	provenance.RiskClassificationRevision = risk.Revision
	provenance.Risk = risk.Classification.SelectedRisk()
	provenance.RiskExplanation = boundedReportText(risk.Classification.Explanation())

	projection, err := execution.repositories.LoadTaskGraphProjection(
		ctx, storage.GraphQueryScope{ProjectID: scope.projectID, TaskID: taskID})
	if err != nil {
		return provenance, missingProvenance("graph_revision_id",
			"the task graph projection could not be loaded: "+err.Error())
	}
	revision, sealed := projection.Revision()
	if !sealed {
		return provenance, missingProvenance("graph_revision_id",
			"the task graph projection carries no committed revision")
	}
	provenance.GraphRevisionID = revision.Metadata().ID()
	for _, node := range revision.Nodes() {
		provenance.GraphNodeIDs = append(provenance.GraphNodeIDs, node.ID())
	}

	runtime, err := execution.repositories.ReadCheckpointRuntimeState(ctx, taskID, runID)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		// No run configuration was ever recorded for this run --
		// RecordRunConfiguration has no production caller today -- and the
		// version schema is built to carry exactly that: four bindings,
		// each honestly unknown with its reason, rather than a refusal to
		// seal over a row nothing writes. Wiring the recorder is the
		// improvement; refusing every report until then was the defect.
		provenance.Versions = versionBindingsFromRuntime(checkpoint.RuntimeState{})
	case err != nil:
		return provenance, missingProvenance("versions",
			"the run's runtime bindings could not be read: "+err.Error())
	default:
		provenance.Versions = versionBindingsFromRuntime(runtime)
	}
	provenance.Metrics = unmeasuredCompletionMetrics()
	provenance.CitableValidationRuns = execution.citableValidationRuns(ctx, validation)
	return provenance, nil
}

// citableValidationRuns asks the database which of this run's validation
// identities it can actually resolve.
//
// PROVEN, NOT ASSUMED, and that is the whole point. The report may cite a
// validation run only if an authoritative intent AND result exist for it --
// RecordFinalEvidenceReport enforces exactly that and refuses the write
// otherwise. Rather than guess, or hard-code today's answer, this asks: every
// identity that resolves is citable, every one that does not is reported
// without a citation and disclosed in the report's limitations.
//
// Today the answer is always "none". The production completion path records
// plan validation attributions, whose ValidationID references the legacy
// validations table, and never creates the validation_run_intents row this
// resolves against -- because validation.Service, the only writer of those
// rows, has no production caller at all. Asking anyway is what makes this
// correct rather than merely currently-true: when that seam is wired, the
// citations and the stronger contract-checked claim appear on their own,
// with no change here.
func (execution *AgentExecution) citableValidationRuns(
	ctx context.Context, validation agentloop.ValidationReport,
) map[string]bool {
	citable := map[string]bool{}
	for _, run := range validation.Executions {
		if run.ValidationID.IsZero() {
			continue
		}
		if _, err := execution.repositories.GetValidationRunIntent(
			ctx, run.ValidationID); err != nil {
			continue
		}
		if _, err := execution.repositories.GetValidationRunResult(
			ctx, run.ValidationID); err != nil {
			continue
		}
		citable[run.ValidationID.String()] = true
	}
	return citable
}

// versionBindingsFromRuntime names all four version kinds the report requires,
// marking a binding unknown-with-a-reason rather than omitting it.
//
// Omission and unknown are different claims. A missing policy binding reads as
// "there was no policy"; Known false with a reason reads as "there was one and
// this run could not name its version", which is the true statement and the
// one that survives being read six months later.
func versionBindingsFromRuntime(
	runtime checkpoint.RuntimeState,
) []reportevidence.VersionBinding {
	return []reportevidence.VersionBinding{
		versionBinding(reportevidence.VersionModel, "coding-model",
			firstNonEmpty(runtime.Provider.ModelRevision, runtime.Provider.Model),
			"the run's checkpoint records no model revision"),
		versionBinding(reportevidence.VersionProvider,
			firstNonEmpty(runtime.Provider.Provider, "provider"),
			firstNonEmpty(runtime.Provider.ProviderVersion, runtime.Provider.AdapterVersion),
			"the run's checkpoint records no provider or adapter version"),
		versionBinding(reportevidence.VersionTool, "tool-catalog",
			runtime.Tools.CatalogSHA256,
			"the run's checkpoint records no approved tool catalog digest"),
		versionBinding(reportevidence.VersionPolicy, "execution-policy",
			firstNonEmpty(runtime.Policy.Version, runtime.Policy.ContentSHA256),
			"the run's checkpoint records no policy version"),
	}
}

// versionBinding builds one binding, known when there is a value and honestly
// unknown when there is not.
func versionBinding(
	kind reportevidence.VersionKind, name, version, unknownReason string,
) reportevidence.VersionBinding {
	if version == "" {
		return reportevidence.VersionBinding{
			Kind: kind, Name: name, Known: false, UnknownReason: unknownReason,
		}
	}
	return reportevidence.VersionBinding{
		Kind: kind, Name: name, Known: true, Version: boundedReportText(version),
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// unmeasuredCompletionMetrics states every forecast and actual as unknown,
// each with the reason it is unknown.
//
// This is the honest shape today, not a placeholder to be filled in later with
// zeros. There is no durable read for a run's actual wall-clock duration at
// all, and the forecast values live only inside an opaque presentation JSON
// blob that this stage does not parse. ForecastActual exists to carry exactly
// that: Validate() refuses a value alongside an unknown flag, so a zero here
// could never be mistaken for a measurement of zero.
func unmeasuredCompletionMetrics() reportevidence.ForecastActual {
	const forecastReason = "the run's forecast is recorded only inside the " +
		"task execution presentation, which this stage does not parse"
	const actualReason = "no durable record carries this run's own measured " +
		"total; usage is accounted per task rather than per run"
	return reportevidence.ForecastActual{
		ForecastDurationUnknownReason: forecastReason,
		ForecastTokensUnknownReason:   forecastReason,
		ForecastCostUnknownReason:     forecastReason,
		ActualDurationUnknownReason:   actualReason,
		ActualTokensUnknownReason:     actualReason,
		ActualCostUnknownReason:       actualReason,
	}
}

// changedFilesFromDiff transcribes the numstat diff into the report's file
// list.
//
// The status is DERIVED, and only as far as the source actually supports:
// `git diff -M` names a rename, and a path absent from the worktree was
// deleted. Added and modified it cannot separate -- numstat carries line
// counts, not a status letter, and a purely additive edit to an existing file
// is indistinguishable from a new one by counts alone. Rather than guess, the
// ambiguous case is reported as modified and the report states the imprecision
// in its own limitations, which is what Limitations is for.
func changedFilesFromDiff(diff gitwork.TaskDiff, worktree string) []reportevidence.ChangedFile {
	if len(diff.Files) > reportevidence.MaximumChangedFiles {
		return nil
	}
	files := make([]reportevidence.ChangedFile, 0, len(diff.Files))
	for _, file := range diff.Files {
		insertions, deletions, ok := nonNegativeLineCounts(file.AddedLines, file.DeletedLines)
		if !ok {
			continue
		}
		entry := reportevidence.ChangedFile{
			Path: file.Path, Insertions: insertions, Deletions: deletions,
			Status: changedFileStatus(file, worktree),
		}
		if entry.Status == reportevidence.FileRenamed {
			entry.PriorPath = file.PreviousPath
		}
		files = append(files, entry)
	}
	return files
}

// changedFileStatus derives one file's status from what the diff and the
// worktree can actually establish.
func changedFileStatus(file gitwork.DiffFile, worktree string) reportevidence.ChangedFileStatus {
	if file.PreviousPath != "" && file.PreviousPath != file.Path {
		return reportevidence.FileRenamed
	}
	if worktree != "" {
		if _, err := os.Stat(filepath.Join(
			worktree, filepath.FromSlash(file.Path))); os.IsNotExist(err) {
			return reportevidence.FileDeleted
		}
	}
	return reportevidence.FileModified
}

// nonNegativeLineCounts converts the diff's signed counts. A negative count
// is a parse failure rather than a fact about the file; a non-negative int
// always converts to uint64 exactly (int is at most 64 bits), so negativity
// is the only refusal (PIPE-171v3 R4: the former upper-bound comparison was
// dead -- no int64 exceeds MaxInt64).
func nonNegativeLineCounts(added, deleted int) (uint64, uint64, bool) {
	if added < 0 || deleted < 0 {
		return 0, 0, false
	}
	return uint64(added), uint64(deleted), true
}

// changedFileStatusLimitation is appended to the report when any file's status
// was derived rather than read, so a reviewer knows which part of the file
// list is exact and which is inferred.
func changedFileStatusLimitation(files []reportevidence.ChangedFile) string {
	inferred := 0
	for _, file := range files {
		if file.Status == reportevidence.FileModified {
			inferred++
		}
	}
	if inferred == 0 {
		return ""
	}
	return fmt.Sprintf(
		"%d changed file(s) are reported as modified because the diff source "+
			"carries line counts rather than a status letter; an added file "+
			"with no prior content is not distinguished from an edit here.",
		inferred)
}

// taskWorktreeDiffService builds the Git-backed diff reader for one task,
// rooted the way the worktree binding says the task's tree is laid out.
//
// The coordinator holds no gitwork.Service -- it is constructed with the
// repositories as its only worktree seam -- so the service is built here, from
// the binding, exactly as the review harness builds its own.
func (execution *AgentExecution) taskWorktreeDiffService(
	ctx context.Context, taskID domain.TaskID,
) (taskDiffReader, error) {
	binding, err := execution.worktrees.GetWorktreeBinding(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("read the task's worktree binding: %w", err)
	}
	root := filepath.Dir(filepath.Dir(binding.WorktreePath))
	service, err := gitwork.NewService(root, execution.repositories, gitwork.ExecRunner{}, nil)
	if err != nil {
		return nil, fmt.Errorf("build the worktree diff service: %w", err)
	}
	return service, nil
}

// sealFinalEvidenceReport assembles and records the run's final evidence
// report, saying why when it cannot and never returning a failure.
//
// The no-error signature is the contract, not laziness: this is called on the
// completion path immediately before the transition to awaiting-review, and
// there is no failure here that should stop a finished, validated run from
// reaching a reviewer. Each refusal is said once, in the same voice the rest
// of the completion path uses, so an operator watching a run sees which piece
// of provenance was missing rather than silence.
func (execution *AgentExecution) sealFinalEvidenceReport(
	ctx context.Context,
	scope agentScope,
	runID domain.RunID,
	validation agentloop.ValidationReport,
) {
	diffs, err := execution.taskWorktreeDiffService(ctx, scope.taskID)
	if err != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"The final evidence report was not sealed for this run: "+err.Error())
		return
	}
	provenance, err := execution.gatherFinalEvidenceProvenance(
		ctx, scope, runID, validation, diffs)
	if err != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"The final evidence report was not sealed for this run: "+err.Error())
		return
	}
	assembled, err := assembleFinalEvidenceReport(provenance)
	if err != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"The final evidence report was not sealed for this run: "+err.Error())
		return
	}
	if _, err := execution.repositories.RecordFinalEvidenceReport(
		ctx, assembled,
	); err != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"The final evidence report could not be recorded for this run: "+
				err.Error())
	}
}
