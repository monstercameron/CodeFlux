package coordinator

// PIPE-148z: the first production writer for the final evidence report.
//
// Nothing outside tests has ever constructed a reportevidence.Report, so a
// task reaching awaiting-review through the real pipeline has no sealed
// report for a reviewer to read against, and GetLatestFinalEvidenceReport
// returns not-found on every real task. That is what AUDIT-009f1's harness
// trips over once its fixture converges.
//
// THE FAILURE MODE THIS FILE EXISTS TO PREVENT is making Validate() pass by
// inventing what the run does not have. The report's validator is demanding
// -- a granted plan approval, four version kinds, at least one validation
// exact-bound to the final diff, at least one claim carrying provenance --
// and every one of those is easy to satisfy with a plausible constant. So the
// rule here is absolute: every field is sourced from a durable record the run
// actually holds, and when a piece is missing the assembly REFUSES by name
// rather than filling it in.
//
// A refusal is not a failure of the run. The caller logs it and continues,
// because a report that could not be assembled must never block the
// transition it documents (the PIPE-166 stability rule).

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
)

// missingFinalEvidenceProvenance names the exact piece of provenance the run
// does not hold, so a refusal is diagnosable rather than a bare "could not
// build".
//
// Field is the report field that could not be sourced; Why says what was
// looked for and did not exist. Both are required: "graph_revision_id" alone
// sends a reader hunting, and "nothing found" alone does not say for what.
type missingFinalEvidenceProvenance struct {
	Field string
	Why   string
}

func (missing *missingFinalEvidenceProvenance) Error() string {
	return fmt.Sprintf(
		"final evidence report cannot be assembled: %s is not available (%s); "+
			"the report is refused rather than completed with a value the run "+
			"does not hold", missing.Field, missing.Why)
}

// missingProvenance is the one constructor, so every refusal in this file has
// the same shape.
func missingProvenance(field, why string) error {
	return &missingFinalEvidenceProvenance{Field: field, Why: why}
}

// validationStatusFromState maps a durable validation state onto the report's
// own status vocabulary.
//
// The two vocabularies overlap but are NOT the same set: domain carries
// "pending" and "running", which the report has no word for, and the report
// carries "unavailable", which no execution produces. The repository casts one
// to the other directly, so an unmapped state would reach Validate() as an
// invalid status and fail there with a message about the report rather than
// about the run. Refusing here instead names the real condition -- a check
// that had not settled when the report was assembled.
func validationStatusFromState(
	state domain.ValidationState,
) (reportevidence.ValidationStatus, error) {
	switch state {
	case domain.ValidationStatePassed:
		return reportevidence.ValidationPassed, nil
	case domain.ValidationStateFailed:
		return reportevidence.ValidationFailed, nil
	case domain.ValidationStateWaived:
		return reportevidence.ValidationWaived, nil
	case domain.ValidationStateSkipped:
		return reportevidence.ValidationSkipped, nil
	case domain.ValidationStateCancelled:
		return reportevidence.ValidationCancelled, nil
	case domain.ValidationStateInvalidated:
		return reportevidence.ValidationInvalidated, nil
	default:
		return "", missingProvenance("validations.status", fmt.Sprintf(
			"a validation run is still %q, which is not a settled outcome the "+
				"report has a word for", state))
	}
}

// validationChecksFromReport converts the run's own validation report into the
// report's check set.
//
// The source is deliberately the run's ValidationReport rather than a fresh
// query: these are the executions this completion is founded on, and the
// repository independently re-verifies every one of them against
// validation_run_intents and validation_run_results before the write commits.
// Sourcing from anywhere else would let the two disagree, and the disagreement
// would surface as an opaque constraint error at write time.
//
// diffIdentity is stamped on every check because Validate() requires it to
// equal the report's own diff. That is not bookkeeping: it is the rule that
// stops a report citing a validation of a different tree.
// citable names the validation identities that are backed by an authoritative
// intent AND result row. It is not a filter on what ran -- every execution is
// reported either way -- it is a filter on what may be CITED. The repository
// refuses a report citing a run it cannot resolve, and it is right to: an
// identity a reviewer cannot follow is worse than an outcome reported without
// one, which the report states in its own limitations instead.
func validationChecksFromReport(
	report agentloop.ValidationReport, diffIdentity string, citable map[string]bool,
) ([]reportevidence.ValidationCheck, error) {
	if len(report.Executions) == 0 {
		return nil, missingProvenance("validations",
			"the run's validation report recorded no execution")
	}
	checks := make([]reportevidence.ValidationCheck, 0, len(report.Executions))
	for _, execution := range report.Executions {
		if execution.ValidationID.IsZero() {
			return nil, missingProvenance("validations.run_id",
				"a validation execution carries no durable validation identity")
		}
		status, err := validationStatusFromState(execution.State)
		if err != nil {
			return nil, err
		}
		check := reportevidence.ValidationCheck{
			CheckID:       execution.CommandID,
			Required:      execution.Required,
			Status:        status,
			CommandDigest: execution.CommandFingerprint,
			DiffIdentity:  diffIdentity,
			Summary:       validationSummary(execution),
		}
		if citable[execution.ValidationID.String()] {
			check.ValidationRunID = execution.ValidationID.String()
		}
		// Validate() requires a reason on every non-passed check, and the
		// honest reason is the one the execution already recorded.
		if status != reportevidence.ValidationPassed {
			check.StatusReason = validationStatusReason(execution)
		}
		checks = append(checks, check)
	}
	return checks, nil
}

// validationSummary is the redacted one-line summary a reviewer reads, taken
// from the execution's own recorded failure text where there is one.
func validationSummary(execution agentloop.ValidationExecution) string {
	if execution.Failure != nil &&
		strings.TrimSpace(execution.Failure.SummaryRedacted) != "" {
		return boundedReportText(execution.Failure.SummaryRedacted)
	}
	return boundedReportText(fmt.Sprintf("%s completed as %s",
		execution.CommandID, execution.State))
}

// validationStatusReason explains a non-passed check. It never invents an
// explanation: with no recorded failure the reason is the state itself, which
// is the true and complete thing that is known.
func validationStatusReason(execution agentloop.ValidationExecution) string {
	if execution.Failure != nil &&
		strings.TrimSpace(execution.Failure.SummaryRedacted) != "" {
		return boundedReportText(execution.Failure.SummaryRedacted)
	}
	return boundedReportText(fmt.Sprintf(
		"the validation run ended in state %q and recorded no failure detail",
		execution.State))
}

// boundedReportText keeps a value inside the report's bounded-text limit
// without cutting a rune in half.
func boundedReportText(value string) string {
	const limit = 1000
	value = strings.TrimSpace(value)
	for len(value) > limit {
		_, size := utf8.DecodeLastRuneInString(value[:limit+1])
		value = strings.TrimSpace(value[:limit+1-size])
	}
	return value
}

// finalEvidenceReportID derives the report's identity from the exact facts it
// seals, so re-assembling the same completion produces the same identity and
// the repository's idempotent replay path recognizes it.
//
// A random identity would make every re-transition a new report, which is the
// opposite of what the idempotency key is for: the repository refuses a key
// that belongs to a different report ID, so a fresh identity on replay turns a
// harmless retry into a conflict.
func finalEvidenceReportID(
	taskID domain.TaskID, diffIdentity string, planRevision uint64,
	validationRunIDs []string,
) string {
	runs := append([]string(nil), validationRunIDs...)
	sort.Strings(runs)
	digest := sha256.New()
	fmt.Fprintf(digest, "final-evidence-report\x00%s\x00%s\x00%d",
		taskID, diffIdentity, planRevision)
	for _, run := range runs {
		digest.Write([]byte{0})
		digest.Write([]byte(run))
	}
	return hex.EncodeToString(digest.Sum(nil))
}

// finalEvidenceIdempotencyKey is stable for one completion of one diff, so a
// re-transition over the same tree replays rather than writing a second
// report.
func finalEvidenceIdempotencyKey(diffIdentity string, planRevision uint64) string {
	return fmt.Sprintf("final-evidence-report-%s-plan%d", diffIdentity, planRevision)
}
