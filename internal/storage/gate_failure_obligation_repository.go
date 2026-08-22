package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// GateFailureIdentity stably names one underlying gate failure across
// attempts and runs (PIPE-143, §22).
//
// It is derived from what failed -- the task, the stage, and a cause code --
// never from the attempt number and never from a free-text detail string. A
// detail string cannot serve as an identity: two attempts hitting the same
// underlying defect produce two different sentences (a changed line number,
// a changed count), and two different defects can happen to render the same
// sentence. This type is what §22's "a required obligation disappears" rule
// needs something to compare across attempts with: a name for a failure that
// does not change while the failure persists, and that a later attempt
// either raises again, discharges, or -- the case CI must catch -- simply
// stops mentioning.
type GateFailureIdentity string

// String renders the identity for storage, comparison, and display.
func (identity GateFailureIdentity) String() string {
	return string(identity)
}

// IsZero reports whether this is the unset identity.
func (identity GateFailureIdentity) IsZero() bool {
	return identity == ""
}

// NewGateFailureIdentity derives a gate failure's stable identity.
//
// Deliberately excluded from the derivation: the attempt number, so the same
// underlying failure recurring in a later attempt collides on this identity
// rather than minting a new one; and the detail string, so prose that
// changes between attempts (a count, a line number, a timestamp embedded in
// an error message) does not change what the failure is identified as.
//
// cause is what distinguishes two failures of the same stage from each
// other. An empty cause is accepted -- not every check yet classifies its
// own failures -- and every empty-cause failure of one stage then shares one
// identity, which is an honest, coarser answer rather than a fabricated
// distinction between causes nothing actually told apart.
func NewGateFailureIdentity(
	taskID domain.TaskID,
	stage pipeline.Number,
	cause string,
) GateFailureIdentity {
	sum := sha256.Sum256([]byte(
		taskID.String() + "|" + strconv.Itoa(int(stage)) + "|" + cause,
	))
	return GateFailureIdentity("gfo:" + hex.EncodeToString(sum[:12]))
}

// GateFailureObligationState is where one gate failure obligation stands.
type GateFailureObligationState string

const (
	// GateFailureOpen means the gate failed and nothing has since
	// established that it holds.
	GateFailureOpen GateFailureObligationState = "open"
	// GateFailureDischarged means a later attempt's stage held, resolving
	// this failure by name.
	GateFailureDischarged GateFailureObligationState = "discharged"
)

// GateFailureObligation is one durable record of a gate failure.
type GateFailureObligation struct {
	Identity         GateFailureIdentity
	TaskID           domain.TaskID
	Attempt          uint64
	Stage            pipeline.Number
	Cause            string
	DetailRedacted   string
	State            GateFailureObligationState
	DischargedDetail string
	RaisedAt         time.Time
	SettledAt        *time.Time
}

// RaiseGateFailureObligation declares one gate failure raised on one attempt.
type RaiseGateFailureObligation struct {
	TaskID         domain.TaskID
	Attempt        uint64
	Stage          pipeline.Number
	Cause          string
	DetailRedacted string
}

func (input RaiseGateFailureObligation) validate() error {
	switch {
	case input.TaskID.IsZero():
		return errors.New("task ID must not be empty")
	case input.Attempt == 0:
		return errors.New("attempt must be at least one")
	case input.Stage < 1 || input.Stage > 64:
		return errors.New("stage must be a valid pipeline stage number")
	}
	return nil
}

// RaiseGateFailureObligation records a gate failure, or leaves an existing
// one for this attempt alone.
//
// Raising the same failure twice in one attempt is not two failures: the
// identity is derived from what failed, so a caller re-recording it (for
// example a stage re-evaluated after a partial retry within one attempt)
// must not reset a discharge that already happened for this attempt's row.
func (repositories *Repositories) RaiseGateFailureObligation(
	ctx context.Context,
	input RaiseGateFailureObligation,
) (GateFailureObligation, error) {
	if err := input.validate(); err != nil {
		return GateFailureObligation{}, err
	}
	cause := input.Cause
	if strings.TrimSpace(cause) == "" {
		cause = fmt.Sprintf("stage-%d-gate", int(input.Stage))
	}
	identity := NewGateFailureIdentity(input.TaskID, input.Stage, cause)
	rowID := fmt.Sprintf("%s:%d", identity, input.Attempt)
	moment, micros := repositories.timestamp()

	if _, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO gate_failure_obligations
		   (id, task_id, attempt, identity, stage, cause, detail_redacted,
		    state, raised_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?, 'open', ?)
		 ON CONFLICT (task_id, attempt, identity) DO NOTHING`,
		rowID, input.TaskID, input.Attempt, string(identity),
		int(input.Stage), cause, boundedDetail(input.DetailRedacted), micros,
	); err != nil {
		return GateFailureObligation{}, classify("raise gate failure obligation", err)
	}
	return GateFailureObligation{
		Identity: identity, TaskID: input.TaskID, Attempt: input.Attempt,
		Stage: input.Stage, Cause: cause,
		DetailRedacted: boundedDetail(input.DetailRedacted),
		State:          GateFailureOpen, RaisedAt: moment,
	}, nil
}

// DischargeGateFailureObligationsForStage resolves every still-open failure
// recorded for one task's stage on an attempt earlier than the given one.
//
// It is called when a later attempt's stage holds: whatever earlier attempts
// said about that stage failing is settled by that, named as the attempt
// that settled it. This is what keeps a fixed failure from merely vanishing
// -- the case §22's disappearance rule exists to catch -- by giving it an
// explicit, positive resolution instead.
func (repositories *Repositories) DischargeGateFailureObligationsForStage(
	ctx context.Context,
	taskID domain.TaskID,
	beforeAttempt uint64,
	stage pipeline.Number,
	dischargedDetail string,
) ([]GateFailureIdentity, error) {
	if taskID.IsZero() {
		return nil, errors.New("task ID must not be empty")
	}
	if beforeAttempt == 0 {
		return nil, nil
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT identity FROM gate_failure_obligations
		  WHERE task_id = ? AND stage = ? AND state = 'open' AND attempt < ?
		  ORDER BY identity`,
		taskID, int(stage), beforeAttempt,
	)
	if err != nil {
		return nil, classify("find gate failure obligations to discharge", err)
	}
	var identities []GateFailureIdentity
	for rows.Next() {
		var identity string
		if err := rows.Scan(&identity); err != nil {
			_ = rows.Close()
			return nil, classify("scan gate failure obligation identity", err)
		}
		identities = append(identities, GateFailureIdentity(identity))
	}
	if err := rows.Err(); err != nil {
		return nil, classify("read gate failure obligations to discharge", err)
	}
	if err := rows.Close(); err != nil {
		return nil, classify("close gate failure obligation scan", err)
	}
	if len(identities) == 0 {
		return nil, nil
	}
	_, micros := repositories.timestamp()
	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE gate_failure_obligations
		    SET state = 'discharged', discharged_detail_redacted = ?,
		        settled_at_unix_micros = ?
		  WHERE task_id = ? AND stage = ? AND state = 'open' AND attempt < ?`,
		boundedDetail(dischargedDetail), micros, taskID, int(stage), beforeAttempt,
	); err != nil {
		return nil, classify("discharge gate failure obligations", err)
	}
	return identities, nil
}

// ListGateFailureObligations returns one attempt's gate failures, raised
// order.
func (repositories *Repositories) ListGateFailureObligations(
	ctx context.Context,
	taskID domain.TaskID,
	attempt uint64,
) ([]GateFailureObligation, error) {
	if taskID.IsZero() {
		return nil, errors.New("task ID must not be empty")
	}
	if attempt == 0 {
		attempt = 1
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT identity, stage, cause, detail_redacted, state,
		        discharged_detail_redacted, raised_at_unix_micros,
		        settled_at_unix_micros
		   FROM gate_failure_obligations
		  WHERE task_id = ? AND attempt = ?
		  ORDER BY raised_at_unix_micros, identity`,
		taskID, attempt,
	)
	if err != nil {
		return nil, classify("list gate failure obligations", err)
	}
	defer func() { _ = rows.Close() }()

	var obligations []GateFailureObligation
	for rows.Next() {
		var (
			obligation     GateFailureObligation
			identity       string
			stage          int
			state          string
			dischargedNote *string
			raisedMicros   int64
			settledMicros  *int64
		)
		if err := rows.Scan(&identity, &stage, &obligation.Cause,
			&obligation.DetailRedacted, &state, &dischargedNote,
			&raisedMicros, &settledMicros); err != nil {
			return nil, classify("scan gate failure obligation", err)
		}
		obligation.Identity = GateFailureIdentity(identity)
		obligation.TaskID = taskID
		obligation.Attempt = attempt
		obligation.Stage = pipeline.Number(stage)
		obligation.State = GateFailureObligationState(state)
		obligation.RaisedAt = time.UnixMicro(raisedMicros).UTC()
		if dischargedNote != nil {
			obligation.DischargedDetail = *dischargedNote
		}
		if settledMicros != nil {
			settled := time.UnixMicro(*settledMicros).UTC()
			obligation.SettledAt = &settled
		}
		obligations = append(obligations, obligation)
	}
	return obligations, rows.Err()
}

// DisappearedGateFailureObligations implements §22's rule that CI fails when
// "a required obligation disappears".
//
// An identity that was open in previous and is entirely absent from current
// -- neither still open nor explicitly discharged -- has vanished rather
// than been resolved: the stage was not re-evaluated and held (that path
// discharges it, see DischargeGateFailureObligationsForStage), and it was
// not re-evaluated and failed again (that path re-raises the same
// identity). Silence is the one outcome that must never happen to a
// required obligation, and this is what makes silence detectable.
func DisappearedGateFailureObligations(
	previous, current []GateFailureObligation,
) []GateFailureIdentity {
	seenInCurrent := make(map[GateFailureIdentity]bool, len(current))
	for _, obligation := range current {
		seenInCurrent[obligation.Identity] = true
	}
	var disappeared []GateFailureIdentity
	for _, obligation := range previous {
		if obligation.State != GateFailureOpen {
			continue
		}
		if !seenInCurrent[obligation.Identity] {
			disappeared = append(disappeared, obligation.Identity)
		}
	}
	sort.Slice(disappeared, func(i, j int) bool {
		return disappeared[i] < disappeared[j]
	})
	return disappeared
}

// DisappearedGateFailureObligationsBetweenAttempts reads two attempts' gate
// failures and reports which of the earlier attempt's open obligations
// disappeared by the later one, per DisappearedGateFailureObligations.
func (repositories *Repositories) DisappearedGateFailureObligationsBetweenAttempts(
	ctx context.Context,
	taskID domain.TaskID,
	previousAttempt, currentAttempt uint64,
) ([]GateFailureIdentity, error) {
	previous, err := repositories.ListGateFailureObligations(ctx, taskID, previousAttempt)
	if err != nil {
		return nil, err
	}
	current, err := repositories.ListGateFailureObligations(ctx, taskID, currentAttempt)
	if err != nil {
		return nil, err
	}
	return DisappearedGateFailureObligations(previous, current), nil
}
