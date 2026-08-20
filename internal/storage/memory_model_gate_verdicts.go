// Package storage: recording what a model gate said, beside what the
// deterministic path said (MEM-037, MEM-070, Appendix A.5).
//
// SHADOW MODE IS WHY THIS EXISTS. A gate in shadow runs, records, and changes
// nothing, and the only way it earns advisory or live mode is somebody
// comparing its verdicts against the deterministic result over enough runs to
// see a rate. Without a place to record BOTH, "shadow first" is an intention
// rather than a mechanism.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// ModelGateDirection says what shape of answer a gate gives.
type ModelGateDirection string

const (
	// GateSubtractive: the gate removes candidates and can never add one.
	GateSubtractive ModelGateDirection = "subtractive"
	// GateOrdering: the gate permutes within a tier and never across one.
	GateOrdering ModelGateDirection = "ordering"
	// GateProposal: the gate proposes candidates that then run the unchanged
	// gate sequence, so its blast radius is "more candidates evaluated".
	GateProposal ModelGateDirection = "proposal"
)

// IsValid reports whether the direction is declared.
func (direction ModelGateDirection) IsValid() bool {
	switch direction {
	case GateSubtractive, GateOrdering, GateProposal:
		return true
	default:
		return false
	}
}

// RecordModelGateVerdict declares one recorded verdict.
type RecordModelGateVerdict struct {
	ID                    string
	ProjectID             domain.ProjectID
	GateName              string
	Direction             ModelGateDirection
	Mode                  string
	ModelID               string
	ModelVersion          string
	PromptTemplateID      string
	PromptTemplateVersion string
	PromptSHA256          string
	InputSHA256           string
	// Verdict is what the model chose, serialised. A slice of ids for a
	// subtractive or proposal gate, an ordering for an ordering gate.
	Verdict       []string
	Abstained     bool
	AbstainReason string
	// DeterministicResult is what the system would have done without the gate.
	// REQUIRED in shadow mode: a shadow verdict without it records what the
	// model said and nothing to compare it against, which is the one thing
	// shadow mode exists to produce.
	DeterministicResult []string
	CostMicros          int64
}

// RecordModelGateVerdict writes one verdict.
func (repositories *Repositories) RecordModelGateVerdict(
	ctx context.Context,
	input RecordModelGateVerdict,
) error {
	switch {
	case strings.TrimSpace(input.ID) == "":
		return errors.New("a model gate verdict must carry an identity")
	case input.ProjectID.IsZero():
		return errors.New("a model gate verdict must name its project")
	case strings.TrimSpace(input.GateName) == "":
		return errors.New("a model gate verdict must name its gate")
	case !input.Direction.IsValid():
		return errors.New("model gate direction is not declared")
	case input.Mode != "shadow" && input.Mode != "advisory" && input.Mode != "live":
		return errors.New("model gate mode is not declared")
	case input.Abstained == (strings.TrimSpace(input.AbstainReason) == ""):
		return errors.New("an abstaining gate names its reason and a deciding one does not")
	case input.Mode == "shadow" && input.DeterministicResult == nil:
		return errors.New("a shadow verdict must record the deterministic result it is compared against")
	}
	verdictJSON, err := json.Marshal(input.Verdict)
	if err != nil {
		return classify("encode model gate verdict", err)
	}
	var deterministic any
	if input.DeterministicResult != nil {
		deterministic = ModelGateResultDigest(input.DeterministicResult)
	}
	var reason any
	if input.AbstainReason != "" {
		reason = input.AbstainReason
	}
	abstained := 0
	if input.Abstained {
		abstained = 1
	}
	_, micros := repositories.timestamp()
	_, err = repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_model_gate_verdicts
		 (id, project_id, gate_name, direction, mode, model_id, model_version,
		  prompt_template_id, prompt_template_version, prompt_sha256, input_sha256,
		  verdict_json, abstained, abstain_reason, deterministic_result_sha256,
		  cost_micros, recorded_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO NOTHING`,
		input.ID, input.ProjectID, input.GateName, string(input.Direction), input.Mode,
		input.ModelID, input.ModelVersion, input.PromptTemplateID, input.PromptTemplateVersion,
		input.PromptSHA256, input.InputSHA256, string(verdictJSON), abstained, reason,
		deterministic, input.CostMicros, micros,
	)
	return classify("record model gate verdict", err)
}

// ModelGateResultDigest identifies one gate result for comparison.
//
// Order-independent, because a subtractive gate's answer is a SET: two runs
// that kept the same candidates agreed, whatever order they listed them in, and
// an order-sensitive digest would report disagreement between identical
// answers.
func ModelGateResultDigest(ids []string) string {
	ordered := append([]string(nil), ids...)
	sort.Strings(ordered)
	sum := sha256.Sum256([]byte(strings.Join(ordered, "\x00")))
	return hex.EncodeToString(sum[:])
}

// ModelGateShadowComparison is what shadow mode produced for one gate.
type ModelGateShadowComparison struct {
	Verdicts int
	// Agreements is how often the model's answer matched what the system would
	// have done anyway.
	Agreements int
	// Abstentions are counted separately from disagreements: abstaining
	// resolves to the deterministic default, so it is neither a match nor a
	// miss, and folding it into either would make the rate a different number.
	Abstentions int
}

// AgreementPercent reports how often the gate agreed, or -1 when there is not
// enough to say.
//
// Minus one rather than zero, for MEM-064's reason: an unmeasured rate read as
// zero would report a gate nobody has run as one that always disagrees.
func (comparison ModelGateShadowComparison) AgreementPercent() int {
	decided := comparison.Verdicts - comparison.Abstentions
	if decided < MinimumShadowVerdictsForComparison {
		return -1
	}
	return comparison.Agreements * 100 / decided
}

// MinimumShadowVerdictsForComparison is the sample below which the comparison
// says nothing.
const MinimumShadowVerdictsForComparison = 20

// CompareModelGateShadowVerdicts reads how a gate performed in shadow.
func (repositories *Repositories) CompareModelGateShadowVerdicts(
	ctx context.Context,
	projectID domain.ProjectID,
	gateName string,
) (ModelGateShadowComparison, error) {
	if projectID.IsZero() || strings.TrimSpace(gateName) == "" {
		return ModelGateShadowComparison{}, errors.New("a shadow comparison is per project and gate")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT verdict_json, abstained, deterministic_result_sha256
		 FROM memory_model_gate_verdicts
		 WHERE project_id = ? AND gate_name = ? AND mode = 'shadow'`,
		projectID, gateName,
	)
	if err != nil {
		return ModelGateShadowComparison{}, classify("compare shadow verdicts", err)
	}
	defer rows.Close()
	var comparison ModelGateShadowComparison
	for rows.Next() {
		var (
			verdictJSON   string
			abstained     int
			deterministic *string
		)
		if err := rows.Scan(&verdictJSON, &abstained, &deterministic); err != nil {
			return ModelGateShadowComparison{}, classify("scan shadow verdict", err)
		}
		comparison.Verdicts++
		if abstained == 1 {
			comparison.Abstentions++
			continue
		}
		var verdict []string
		if err := json.Unmarshal([]byte(verdictJSON), &verdict); err != nil {
			// A verdict nobody can decode is not an agreement. Counted in the
			// denominator and not the numerator, because dropping it would
			// flatter the gate by hiding its unreadable answers.
			continue
		}
		if deterministic != nil && ModelGateResultDigest(verdict) == *deterministic {
			comparison.Agreements++
		}
	}
	return comparison, classify("compare shadow verdicts", rows.Err())
}
