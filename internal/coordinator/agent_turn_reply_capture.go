package coordinator

// PIPE-168c: persisting what the model actually replied on a coding turn.
//
// The capture itself is three steps -- redact, identify, write -- and the only
// interesting one is the first. Everything below exists to make sure a reply
// cannot reach the database without crossing the redaction boundary, and that
// a reply which could not be redacted is dropped rather than stored raw.

import (
	"context"
	"errors"
	"fmt"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/storage"
)

// PersistTurnReply writes one coding turn's reply, redacted.
//
// WHY THIS REDACTS RATHER THAN TRUSTING ITS INPUT. The reply arrives as
// agent.TurnReplyRecord.Reply, which is the transport's bytes verbatim. The
// model layer's own field is called ReplyRedacted and is not: on the codex
// path it is assigned straight from the transport (codexmodel's
// withPromptProvenance). Persisting it on that name would be trusting a label
// instead of a boundary. internal/planning/authority_firewall.go already
// states the rule this follows for prompts -- a node's own content is
// untrusted data, because an accepted claim can still carry a
// credential-shaped string a model typed into a field it should not have --
// and a reply is strictly more untrusted than a prompt, because no part of it
// was authored here.
//
// A redaction failure DROPS the reply. There is no fallback that writes the
// raw bytes, and there deliberately is no "best effort" path: the failure mode
// of persisting an unredacted reply is a leaked credential in a durable file
// that later gets exported as a fine-tuning corpus, and the failure mode of
// dropping it is one missing row that the run reports.
func (journal *agentToolJournal) PersistTurnReply(
	ctx context.Context, record agentloop.TurnReplyRecord,
) error {
	if journal == nil || journal.repositories == nil {
		return nil
	}
	if record.Reply == "" {
		// The model said nothing this turn. Recorded as the absence of a
		// reply, never as a captured empty one -- see the storage layer's
		// ErrNothingToRecord for why those must stay distinguishable.
		return nil
	}
	if journal.redactor == nil {
		return journal.note(errors.New(
			"turn reply capture has no redaction pipeline, so the reply is " +
				"dropped rather than persisted unredacted"))
	}
	result, err := journal.redactor.Redact(
		redact.BoundaryPromptPersistence, record.Reply)
	if err != nil {
		return journal.note(fmt.Errorf(
			"redact turn reply before persisting (reply dropped): %w", err))
	}
	if result.Text == "" {
		return nil
	}
	// A reply the REDACTOR truncated is not a whole redacted reply, and this
	// table's contract is that a stored prefix always knows what it is a prefix
	// of: reply_bytes is the length of the whole redacted reply and the row is
	// marked truncated against it. If redaction cut the text first, that whole
	// length is unknown, and the only ways to store the row would be to claim
	// completeness or to invent a size.
	//
	// So it is refused and reported instead. In production this cannot fire --
	// the coordinator's pipeline allows 4 MiB out, sixty-four times this
	// table's bound -- and the branch exists so that a future limits change
	// surfaces as a reported gap rather than as rows that quietly under-report
	// what the model said.
	if result.Report.OutputTruncated {
		return journal.note(errors.New(
			"redaction truncated a turn reply, so its whole redacted length is " +
				"unknown; the reply is dropped rather than stored as a prefix " +
				"of an unknown whole"))
	}
	id, err := domain.NewEventID()
	if err != nil {
		return journal.note(err)
	}
	err = journal.repositories.RecordTurnReply(ctx, storage.RecordTurnReply{
		ID: id.String(), TaskID: record.TaskID.String(),
		RunID: record.RunID.String(), Round: uint64(record.Round),
		ModelRequestID:  record.ModelRequestID.String(),
		ModelIdentifier: record.Model.Model,
		ReplyRedacted:   result.Text,
	})
	if errors.Is(err, storage.ErrNothingToRecord) {
		return nil
	}
	return journal.note(err)
}
