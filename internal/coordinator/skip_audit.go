package coordinator

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// SkipAuditClassification names why one non-established stage did not
// establish anything, distinguishing a decision this run made on purpose
// from a gap nobody has closed yet (PIPE-042).
//
// The four values are the vocabulary internal/pipeline already carries
// through pipeline.StageCheck, pipeline.Section33Resolved, and — since
// PIPE-046a — the run's own declared pipeline.RunProfile, rather than a
// second one invented here: MaySatisfy and Section33Resolved together say,
// for every stage, whether it can ever be satisfied and, when it cannot,
// whether that is because a real check declined it or because nothing was
// ever meant to check it at all; the profile says, independently of either,
// whether the run decided in advance the stage did not apply to this task at
// all.
type SkipAuditClassification string

const (
	// SkipPrincipledDecline means a real check exists for this stage, it may
	// satisfy in general, and it examined this run's own facts and
	// legitimately declined to claim satisfied. atom-optimization declining
	// because no rewrite is performed (PIPE-010) and atom-complexity
	// declining because nothing measures growth across input sizes
	// (PIPE-011) are both this, and so is any other stage this run itself
	// recorded skipped while its check remains one that could, on a
	// different run, have held.
	SkipPrincipledDecline SkipAuditClassification = "principled-decline"
	// SkipNoCheckByDesign means nothing performs this stage because nothing
	// is meant to: human-acceptance and deliver are decisions a run cannot
	// make for itself (PIPE-004), so the only honest outcomes for them are
	// blocked, skipped, or not-implemented, never satisfied.
	SkipNoCheckByDesign SkipAuditClassification = "no-check-by-design"
	// SkipUnimplemented means this run's own ledger recorded not-implemented,
	// or skipped with no governing check able to satisfy it — for this run,
	// nothing established anything for the stage, whether because the build
	// genuinely has no code for it yet or because this attempt never reached
	// it. It is the default: a stage falls here unless the static vocabulary
	// in pipeline.Checks names a reason it could not have done otherwise.
	SkipUnimplemented SkipAuditClassification = "unimplemented"
	// SkipDeclinedByProfile means the run's declared pipeline.RunProfile
	// marked this stage inapplicable before the run started (PIPE-046a). This
	// takes priority over the other three: the profile's decision predates
	// whatever this run's own ledger happened to record for the stage, so a
	// stage the profile declines is never folded into unimplemented or
	// principled-decline, even though — before PIPE-046a wired the profile in
	// here — it always was.
	SkipDeclinedByProfile SkipAuditClassification = "declined-by-profile"
)

// SkipAuditEntry is one stage this run did not establish anything for.
type SkipAuditEntry struct {
	Stage          pipeline.Number
	Name           string
	State          pipeline.State // pipeline.StateSkipped or pipeline.StateNotImplemented
	Classification SkipAuditClassification
	// Authorized is whether this skip carries evidence the run's own bundle
	// accepts -- typed empty-population authority or an authorized profile
	// decline (PIPE-163g). False marks a skip the bundle refuses while
	// ClassifyDecline, which sees only the name and the state, reports it as
	// a principled decline.
	Authorized bool
	// Reason is the governing PIPE ticket, prefixed to this run's own
	// recorded detail, when pipeline.Checks or pipeline.Section33Resolved
	// names one; otherwise it is this run's own recorded detail alone, so a
	// decline always carries why.
	Reason string
}

// SkipAuditResult is what PIPE-042's audit found in one run's own ledger.
//
// It is the shape PIPE-044 reads to show the headline figure and its
// breakdown without recomputing anything: every count is already derived
// from the classification this type carries, and Entries already states a
// classification and reason per stage, so a presentation layer needs no
// access to pipeline.Checks or pipeline.Section33Resolved itself.
type SkipAuditResult struct {
	// TotalStages is how many stages this run recorded any state for,
	// excluding the audit's own stage — it cannot yet know its own outcome
	// while computing it (requirement 4).
	TotalStages int
	// Satisfied, Failed, Blocked, Skipped, and NotImplemented partition
	// TotalStages by pipeline.State. Skipped and NotImplemented are the
	// states this audit challenges; Satisfied is what established
	// something; Failed and Blocked are neither a decline nor a gap — a
	// failed check ran and produced a real negative result, and a blocked
	// stage was never given a fair chance by something upstream — so
	// neither is folded into the skip ratio or classified in Entries.
	Satisfied      int
	Failed         int
	Blocked        int
	Skipped        int
	NotImplemented int
	// SkipRatio is the headline figure: the fraction of TotalStages that
	// recorded skipped or not-implemented, i.e. established nothing.
	SkipRatio float64
	// Entries classifies every stage recorded skipped or not-implemented.
	// Its length equals Skipped + NotImplemented, ordered by stage number.
	Entries []SkipAuditEntry
	// UnauthorizedSkips counts skipped stages whose evidence carries none of
	// the authority the run's own bundle accepts (PIPE-163g). Reported beside
	// the classification counts rather than folded into them: the taxonomy
	// says what KIND of decline a row is, and this says whether the decline
	// established anything a later reader can re-check.
	UnauthorizedSkips int
	// The protected-profile partition (PIPE-151b, from the operator's
	// rung-151 and rung-155 audits). The headline ratio is computed over
	// recorded stages, and the protected assurance stages (42 and above)
	// mostly have no rows at all when the audit runs — so "zero
	// unimplemented stages" could sit beside 24 visibly unimplemented
	// protected stages and both be technically true. The core figures
	// cover stages below the protected floor; the protected figures say
	// how many protected stages were recorded, how many of those
	// established nothing, and how many the flow declares that this
	// ledger has no row for at all.
	CoreTotal                   int
	CoreEstablishedNothing      int
	ProtectedRecorded           int
	ProtectedEstablishedNothing int
	ProtectedUnrecorded         int
}

// errSkipAuditNothingRecorded is returned when a ledger carries no stage
// besides the audit's own, so no ratio can honestly be computed.
var errSkipAuditNothingRecorded = errors.New(
	"this run's ledger carries no stage besides the audit itself, so no " +
		"skip ratio can be computed")

// ComputeSkipAudit classifies every stage in records other than self and
// reports the fraction that established nothing (PIPE-042).
//
// It is pure over its arguments — a slice of already-fetched records and the
// audit's own stage number — rather than reading storage itself, so a test
// can drive every classification without a database and so the wire shape
// PIPE-044 needs exists independently of how the records were fetched.
// self is excluded from every count because the audit is deciding its own
// outcome as it runs and by definition has not recorded one yet; a caller
// that fetches records after the audit's own row exists would otherwise
// count the audit auditing itself.
//
// It returns an error, rather than a zero-valued result that looks like a
// perfect run, when records carries nothing else to audit — the vacuity
// guard requirement 4 asks for. checkSkipAudit turns that error into a
// skipped stage outcome rather than a satisfied one.
//
// profile is the run's own declared pipeline.RunProfile (PIPE-046a):
// classification is computed against it rather than against
// pipeline.ProfileDefault implicitly, so a profile-declined stage audits as
// SkipDeclinedByProfile even though the ledger row it reads back only ever
// carried a bare Stage and State.
func ComputeSkipAudit(
	records []storage.PipelineStageRecord,
	self pipeline.Number,
	profile pipeline.RunProfile,
) (SkipAuditResult, error) {
	var result SkipAuditResult
	for _, record := range records {
		if record.Stage == self {
			continue
		}
		result.TotalStages++
		switch record.State {
		case pipeline.StateSatisfied:
			result.Satisfied++
		case pipeline.StateFailed:
			result.Failed++
		case pipeline.StateBlocked:
			result.Blocked++
		case pipeline.StateSkipped:
			result.Skipped++
			entry := classifySkipAuditEntry(record, profile)
			if !entry.Authorized {
				result.UnauthorizedSkips++
			}
			result.Entries = append(result.Entries, entry)
		case pipeline.StateNotImplemented:
			result.NotImplemented++
			result.Entries = append(result.Entries, classifySkipAuditEntry(record, profile))
		}
	}
	if result.TotalStages == 0 {
		return SkipAuditResult{}, errSkipAuditNothingRecorded
	}
	result.SkipRatio = float64(result.Skipped+result.NotImplemented) /
		float64(result.TotalStages)
	// PIPE-151b: the core/protected partition, so the headline can never
	// again read "nothing unimplemented" while the protected assurance
	// surface is simply absent from the ledger.
	protectedSeen := map[pipeline.Number]bool{}
	for _, record := range records {
		if record.Stage == self {
			continue
		}
		establishedNothing := record.State == pipeline.StateSkipped ||
			record.State == pipeline.StateNotImplemented
		if record.Stage >= protectedProfileFloor {
			protectedSeen[record.Stage] = true
			result.ProtectedRecorded++
			if establishedNothing {
				result.ProtectedEstablishedNothing++
			}
			continue
		}
		result.CoreTotal++
		if establishedNothing {
			result.CoreEstablishedNothing++
		}
	}
	for _, stage := range protectedProfileStages() {
		if !protectedSeen[stage.Number] {
			result.ProtectedUnrecorded++
		}
	}
	sort.Slice(result.Entries, func(first, second int) bool {
		return result.Entries[first].Stage < result.Entries[second].Stage
	})
	return result, nil
}

// classifySkipAuditEntry decides why one skipped or not-implemented stage
// established nothing, using pipeline.Checks, pipeline.Section33Resolved, and
// the run's own declared profile — the same static vocabulary PIPE-004,
// PIPE-010, and PIPE-011 already carry, extended by PIPE-046a — rather than
// inventing a second classification or guessing at this run's intent from
// prose (PIPE-042).
//
// The rule is about what CAN ever be true of the stage, combined with what
// this run's own ledger says happened to it and what its declared profile
// decided before the run started:
//
//   - a stage the run's profile declines is SkipDeclinedByProfile regardless
//     of anything below — the profile's decision predates the ledger row
//     (PIPE-046a);
//   - a stage nothing may ever satisfy (MaySatisfy false) either has a real
//     check that legitimately cannot claim — named in Section33Resolved,
//     which makes it a principled decline — or has no check at all, which is
//     no-check-by-design (human-acceptance, deliver);
//   - a stage a check CAN satisfy that this run recorded skipped is a
//     principled decline: the check ran, examined this run's own facts, and
//     said so, exactly PIPE-010's and PIPE-011's shape and every other
//     legitimate runtime skip (atom-fuzz with no boundary, non-functional on
//     a first run with nothing to compare against);
//   - the same stage recorded not-implemented is unimplemented: for this
//     run, nothing established anything for it, whether because the build
//     genuinely has no code for it or because this attempt never reached it.
func classifySkipAuditEntry(
	record storage.PipelineStageRecord,
	profile pipeline.RunProfile,
) SkipAuditEntry {
	entry := SkipAuditEntry{
		Stage: record.Stage, Name: record.Name, State: record.State,
		Classification: SkipUnimplemented,
		Reason:         record.DetailRedacted,
	}
	// WHETHER THE SKIP ESTABLISHED ANYTHING, which ClassifyDecline cannot
	// see. It reads a stage name and a state, so every skipped row with a
	// bound performer comes back a principled decline -- including the ones
	// hardGateUnavailable refuses, which accepts a skip only when its
	// evidence carries typed authority naming the population and the
	// mechanism that established it empty, or an authorized profile decline.
	//
	// Two adjudicators of one fact, disagreeing: the bundle fails the run
	// closed on a bare runtime skip while the audit whose whole job is to say
	// which declines were principled endorses it. This function holds the
	// record, so it can tell them apart where ClassifyDecline cannot, and
	// says so rather than quietly reclassifying -- the taxonomy itself and
	// the counts PIPE-044 reads off it are unchanged.
	entry.Authorized = record.State != pipeline.StateSkipped ||
		skipCarriesAcceptedAuthority(record)
	// One implementation, shared with the browser, which recomputes this from
	// the wire because the classification is not carried on it. Two copies
	// drifted apart the day the second was written; see
	// pipeline.ClassifyDeclineForProfile.
	//
	// Keyed by record.Name rather than record.Stage (PIPE-045a): the record's
	// persisted Number is only guaranteed accurate as of the run that wrote
	// it, while its Name is what a renumber leaves untouched, and
	// ClassifyDeclineForProfile now resolves through the name for exactly
	// that reason.
	class, ticket := pipeline.ClassifyDeclineForProfile(record.Name, record.State, profile)
	entry.Classification = SkipAuditClassification(class)
	switch {
	case class == pipeline.DeclineByProfile:
		entry.Reason = fmt.Sprintf("declined in advance by run profile %q: %s", profile.Name, ticket)
	case ticket != "":
		entry.Reason = ticket + ": " + record.DetailRedacted
	case class == pipeline.DeclineNoCheckByDesign:
		entry.Reason = "no check performs this stage by design: " + record.DetailRedacted
	}
	if !entry.Authorized {
		entry.Reason = "established nothing and carries no skip authority the " +
			"evidence bundle accepts: " + entry.Reason
	}
	return entry
}

// checkSkipAudit is StageSkipAudit's performer (PIPE-042), auditing under the
// flow's own default profile.
//
// No production caller declares anything but pipeline.ProfileDefault today —
// see examineStructure's own doc comment in agent_stage_runner.go for why —
// so this stays the thin default-profile wrapper and checkSkipAuditWithProfile
// is the one real implementation (PIPE-046a).
func checkSkipAudit(
	ctx context.Context,
	store PipelineStageLedgerStore,
	taskID domain.TaskID,
	attempt uint64,
) stageOutcome {
	return checkSkipAuditWithProfile(ctx, store, taskID, attempt, pipeline.ProfileDefault)
}

// checkSkipAuditWithProfile is checkSkipAudit, extended with the run's
// declared profile (PIPE-046a): a stage the profile declined in advance
// audits as SkipDeclinedByProfile rather than being folded into
// unimplemented or principled-decline.
//
// It reads this run's own ledger, through the same PipelineStageLedgerStore
// seam PIPE-006b opened for the wire, rather than reasoning from the flow
// declaration — the question it answers is what this run did, not what the
// product could in principle do.
//
// It must not satisfy vacuously (requirement 4): a nil store, a read that
// fails, or a ledger that carries no stage besides the audit itself all
// record skipped rather than a ratio computed from nothing, the same
// fallback checkSimplification (PIPE-010) and checkComplexity (PIPE-011) use
// when their own gate cannot be established.
// Interface (PIPE-163l).
//
// Population: this run's own ledger rows, read through
// PipelineStageLedgerStore -- what this run did, never what the product could
// in principle do. Upstream facts: pipeline.ClassifyDeclineForProfile for the
// KIND of each decline, and each record's own evidence for whether the
// decline established anything.
//
// TWO QUESTIONS, KEPT APART. The classification says what kind of gap a row
// is: declined by profile, principled, no check by design, or unimplemented.
// Authorized says whether a skipped row carries the evidence shape the run's
// own bundle accepts -- mechanicallyEmptyPopulationSkip or
// authorizedProfileSkip, the identical predicates hardGateUnavailable
// applies. ClassifyDecline sees only a name and a state, so it cannot tell
// those apart and reports every bound-performer skip as principled; the
// bundle meanwhile fails the run closed on the bare ones. Both numbers are
// now reported, so the two adjudicators can no longer disagree silently
// about one row (PIPE-163g).
//
// Applicability is also rechecked independently for atom-fuzz
// (validateSkipAuditApplicability): classification explains why a row says
// skipped, it does not prove the skip was legitimate.
func checkSkipAuditWithProfile(
	ctx context.Context,
	store PipelineStageLedgerStore,
	taskID domain.TaskID,
	attempt uint64,
	profile pipeline.RunProfile,
) stageOutcome {
	if store == nil {
		// No authority: a ledger that was never attached is a mechanism this
		// stage needed and did not get, which is the category the evidence
		// bundle has no vocabulary for (PIPE-163o). Recorded as an absence
		// rather than dressed as an empty population (PIPE-164d).
		return skippedEnvelope(
			"no pipeline stage ledger is attached, so no skip ratio can be computed",
			pipeline.StageEvidence{Population: &pipeline.StagePopulation{
				Subject: "stage",
				Derivation: pipeline.NotDerived(
					"no pipeline stage ledger was attached to this run"),
			}})
	}
	records, err := store.ListPipelineStages(ctx, taskID, attempt)
	if err != nil {
		return skippedEnvelope(fmt.Sprintf(
			"this run's ledger could not be read, so no skip ratio can be "+
				"computed: %s", err.Error()),
			pipeline.StageEvidence{Population: &pipeline.StagePopulation{
				Subject: "stage",
				Derivation: pipeline.NotDerived(
					"this run's ledger could not be read: " + err.Error()),
			}})
	}
	result, computeErr := ComputeSkipAudit(records, pipeline.StageSkipAudit, profile)
	if computeErr != nil {
		return skippedEnvelope(computeErr.Error(),
			pipeline.StageEvidence{Population: &pipeline.StagePopulation{
				Subject: "stage",
				Derivation: pipeline.NotDerived(
					"the audit could not be computed: " + computeErr.Error()),
			}})
	}
	return held(skipAuditDetail(result), skipAuditEvidence(result))
}

// validateSkipAuditApplicability independently challenges applicability
// claims that are cheap to recompute from source. Classification alone only
// explains why a row says "skipped"; it does not prove that the skip was
// legitimate. A decoding boundary paired with a skipped fuzz stage is a
// verifier contradiction, so the audit itself fails rather than endorsing
// the pipeline's earlier mistake.
func validateSkipAuditApplicability(worktree string, outcome stageOutcome) stageOutcome {
	if !outcome.Held || outcome.Evidence == nil {
		return outcome
	}
	entries, _ := outcome.Evidence["entries"].([]map[string]any)
	fuzzSkipped := false
	for _, entry := range entries {
		stage, ok := entry["stage"].(int)
		if ok && pipeline.Number(stage) == pipeline.StageAtomFuzz {
			fuzzSkipped = true
			break
		}
	}
	if !fuzzSkipped {
		outcome.Evidence["applicability_rechecked"] = []string{"atom-fuzz"}
		return outcome
	}
	boundaries, err := decodingBoundaries(worktree)
	if err != nil {
		return broke("skip applicability could not be independently rechecked: "+err.Error(), outcome.Evidence)
	}
	if len(boundaries) > 0 {
		outcome.Evidence["invalid_skip_stage"] = "atom-fuzz"
		outcome.Evidence["decoding_boundaries"] = boundaries
		return broke("atom-fuzz was classified as skipped even though decoding boundaries exist: "+strings.Join(boundaries, ", "), outcome.Evidence)
	}
	outcome.Evidence["applicability_rechecked"] = []string{"atom-fuzz"}
	return outcome
}

// skipAuditDetail renders the headline figure and its breakdown for a
// person reading the ledger row directly.
func skipAuditDetail(result SkipAuditResult) string {
	return fmt.Sprintf(
		"%d of %d stage(s) established nothing (%.0f%% skip ratio): "+
			"%d declined by profile, %d principled decline(s), "+
			"%d stage(s) with no check by design, %d unimplemented; "+
			"protected profile: %d stage(s) recorded of which %d established "+
			"nothing, %d not yet recorded; %d skip(s) carry no authority the "+
			"evidence bundle accepts",
		result.Skipped+result.NotImplemented, result.TotalStages,
		result.SkipRatio*100,
		countSkipAuditClassification(result.Entries, SkipDeclinedByProfile),
		countSkipAuditClassification(result.Entries, SkipPrincipledDecline),
		countSkipAuditClassification(result.Entries, SkipNoCheckByDesign),
		countSkipAuditClassification(result.Entries, SkipUnimplemented),
		result.ProtectedRecorded, result.ProtectedEstablishedNothing,
		result.ProtectedUnrecorded, result.UnauthorizedSkips)
}

// countSkipAuditClassification counts entries carrying one classification.
func countSkipAuditClassification(
	entries []SkipAuditEntry,
	classification SkipAuditClassification,
) int {
	count := 0
	for _, entry := range entries {
		if entry.Classification == classification {
			count++
		}
	}
	return count
}

// skipAuditEvidence renders a SkipAuditResult into the ledger's evidence
// vocabulary (PIPE-042).
//
// This is the shape PIPE-044 reads: the headline (skip_ratio, and the counts
// behind it) alongside a fully classified, per-stage breakdown, so a
// presentation layer can show both without recomputing anything from
// pipeline.Checks or pipeline.Section33Resolved itself. Keys are named to
// match the ledger's own snake_case evidence convention (see
// nonFunctionalTolerance's evidence in agent_stage_checks.go) rather than
// the Go field names on SkipAuditResult.
func skipAuditEvidence(result SkipAuditResult) map[string]any {
	entries := make([]map[string]any, 0, len(result.Entries))
	for _, entry := range result.Entries {
		entries = append(entries, map[string]any{
			"stage":          int(entry.Stage),
			"name":           entry.Name,
			"state":          string(entry.State),
			"classification": string(entry.Classification),
			"reason":         entry.Reason,
		})
	}
	return map[string]any{
		"total_stages":        result.TotalStages,
		"satisfied":           result.Satisfied,
		"failed":              result.Failed,
		"blocked":             result.Blocked,
		"skipped":             result.Skipped,
		"not_implemented":     result.NotImplemented,
		"skip_ratio":          result.SkipRatio,
		"declined_by_profile": countSkipAuditClassification(result.Entries, SkipDeclinedByProfile),
		"principled_decline":  countSkipAuditClassification(result.Entries, SkipPrincipledDecline),
		"no_check_by_design":  countSkipAuditClassification(result.Entries, SkipNoCheckByDesign),
		"unimplemented":       countSkipAuditClassification(result.Entries, SkipUnimplemented),
		"entries":             entries,
		// PIPE-151b: the core/protected partition. The headline covers
		// recorded stages; these say which side of the protected floor each
		// figure came from, and how many protected stages have no row at all.
		"core_total_stages":             result.CoreTotal,
		"core_established_nothing":      result.CoreEstablishedNothing,
		"protected_recorded":            result.ProtectedRecorded,
		"protected_established_nothing": result.ProtectedEstablishedNothing,
		"protected_unrecorded":          result.ProtectedUnrecorded,
	}
}
