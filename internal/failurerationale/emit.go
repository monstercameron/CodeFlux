package failurerationale

import (
	"context"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync/atomic"

	"codeflux.dev/codeflux/internal/pipeline"
)

// EMISSION. Rationale and pattern records join the 166a slog stream as their
// own message kinds.
//
// WHY A SEPARATE EMITTER RATHER THAN A PATCH TO THE LEDGER. pipeline.
// StageLogger emits one fixed message, "pipeline.stage.decided", built from
// StageLogRecord.Attrs; its message string is hardcoded in Emit and its
// *slog.Logger is unexported, so a different message cannot be produced
// through it from outside the package. The ledger's own instance
// (pipelineLedger.stageLog) is unexported too, and agent_pipeline_ledger.go
// belongs to another lane this session. Two further facts settled it: there is
// no StateSendback in pipeline.State at all -- sendback is a narration
// mechanism that never reaches the ledger -- so there is no existing choke
// point for half of what this ticket wants emitted, and adding one would mean
// modelling a new state in another lane's file. Emitting through the public
// NewStageLoggerTo-shaped surface, into the same append-only sink, keeps this
// ticket's records independently owned and interleaves correctly because the
// stage-log sink opens, writes and closes per record.
const (
	// MessageRationale is the slog message for one judgment.
	MessageRationale = "pipeline.rationale"
	// MessagePattern is the slog message for one detected pattern.
	MessagePattern = "pipeline.rationale.pattern"
)

// Attribute names, in the codeflux.* vocabulary the 166a schema defines.
// They are checked against pipeline.CheckAttributeVocabulary by
// TestPIPE170a_TheRationaleAttributesObeyTheSharedVocabulary, which is the
// same gate the stage attributes pass.
const (
	AttrSubjectKind  = "codeflux.rationale.subject_kind"
	AttrSubjectRef   = "codeflux.rationale.subject_ref"
	AttrJudge        = "codeflux.rationale.judge"
	AttrVerdict      = "codeflux.rationale.verdict"
	AttrFailureClass = "codeflux.rationale.failure_class"
	AttrSignature    = "codeflux.rationale.signature"
	AttrReason       = "codeflux.rationale.reason"
	AttrEvidenceRefs = "codeflux.rationale.evidence_refs"

	AttrPatternKind         = "codeflux.pattern.kind"
	AttrPatternScope        = "codeflux.pattern.scope"
	AttrPatternCount        = "codeflux.pattern.count"
	AttrPatternFirstAttempt = "codeflux.pattern.first_attempt"
	AttrPatternLastAttempt  = "codeflux.pattern.last_attempt"
	AttrPatternSignatures   = "codeflux.pattern.signatures"
	AttrPatternDetail       = "codeflux.pattern.detail"
)

// RationaleAttributeNames is the closed set this package emits, sorted.
func RationaleAttributeNames() []string {
	names := []string{
		AttrSubjectKind, AttrSubjectRef, AttrJudge, AttrVerdict,
		AttrFailureClass, AttrSignature, AttrReason, AttrEvidenceRefs,
		AttrPatternKind, AttrPatternScope, AttrPatternCount,
		AttrPatternFirstAttempt, AttrPatternLastAttempt,
		AttrPatternSignatures, AttrPatternDetail,
	}
	sort.Strings(names)
	return names
}

// Emitter writes rationale and pattern records as slog records.
//
// It follows the 166a logger's operational contract deliberately: a nil
// emitter is usable, a panicking writer is survived, and a failure is counted
// rather than returned. A diagnostic stream that can break the thing it
// observes is worse than no stream.
type Emitter struct {
	logger  *slog.Logger
	dropped atomic.Int64
}

// NewEmitterTo builds an emitter over any writer.
func NewEmitterTo(writer io.Writer) *Emitter {
	if writer == nil {
		return &Emitter{}
	}
	emitter := &Emitter{}
	emitter.logger = slog.New(slog.NewJSONHandler(
		&guardedWriter{inner: writer, owner: emitter},
		&slog.HandlerOptions{Level: slog.LevelInfo},
	))
	return emitter
}

// Dropped reports how many records could not be written.
func (emitter *Emitter) Dropped() int64 {
	if emitter == nil {
		return 0
	}
	return emitter.dropped.Load()
}

// EmitRationale writes one judgment.
//
// ABSENCE IS NOT AN EMPTY VALUE. A field the record does not carry is omitted
// rather than emitted blank, matching the stage schema's own discipline: a
// judge that was never named and a judge named "" are different facts, and a
// reader filtering the stream must be able to tell them apart.
func (emitter *Emitter) EmitRationale(runID, taskID string, record Record) {
	if emitter == nil || emitter.logger == nil {
		return
	}
	attrs := []slog.Attr{
		slog.String(AttrSubjectKind, string(record.SubjectKind)),
		slog.String(AttrSubjectRef, record.SubjectRef),
		slog.String(AttrFailureClass, string(record.FailureClass)),
	}
	attrs = appendIfPresent(attrs, pipeline.AttrRunID, runID)
	attrs = appendIfPresent(attrs, pipeline.AttrTaskID, taskID)
	if record.Attempt > 0 {
		attrs = append(attrs, slog.Uint64(pipeline.AttrAttempt, record.Attempt))
	}
	attrs = appendIfPresent(attrs, AttrJudge, record.Judge)
	attrs = appendIfPresent(attrs, AttrVerdict, record.Verdict)
	attrs = appendIfPresent(attrs, AttrSignature, record.Signature)
	// The reason is copied from a column that was redacted at write time.
	// Nothing here widens that boundary; see the derivation's package note.
	attrs = appendIfPresent(attrs, AttrReason, record.ReasonRedacted)
	if len(record.EvidenceRefs) > 0 {
		attrs = append(attrs, slog.String(AttrEvidenceRefs,
			strings.Join(record.EvidenceRefs, " ")))
	}
	emitter.write(MessageRationale, attrs)
}

// EmitPattern writes one detected pattern.
func (emitter *Emitter) EmitPattern(runID, taskID string, finding Finding) {
	if emitter == nil || emitter.logger == nil {
		return
	}
	attrs := []slog.Attr{
		slog.String(AttrPatternKind, string(finding.Kind)),
		slog.Int(AttrPatternCount, finding.Count),
	}
	attrs = appendIfPresent(attrs, pipeline.AttrRunID, runID)
	attrs = appendIfPresent(attrs, pipeline.AttrTaskID, taskID)
	attrs = appendIfPresent(attrs, AttrPatternScope, string(finding.Scope))
	attrs = appendIfPresent(attrs, AttrFailureClass, string(finding.Class))
	attrs = appendIfPresent(attrs, AttrJudge, finding.Judge)
	if finding.LastAttempt > 0 || finding.FirstAttempt > 0 {
		attrs = append(attrs,
			slog.Uint64(AttrPatternFirstAttempt, finding.FirstAttempt),
			slog.Uint64(AttrPatternLastAttempt, finding.LastAttempt))
	}
	if len(finding.Signatures) > 0 {
		attrs = append(attrs, slog.String(AttrPatternSignatures,
			strings.Join(finding.Signatures, " | ")))
	}
	attrs = appendIfPresent(attrs, AttrPatternDetail, finding.Detail)
	if len(finding.Refs) > 0 {
		attrs = append(attrs, slog.String(AttrEvidenceRefs,
			strings.Join(finding.Refs, " ")))
	}
	emitter.write(MessagePattern, attrs)
}

func (emitter *Emitter) write(message string, attrs []slog.Attr) {
	defer func() {
		if recovered := recover(); recovered != nil {
			emitter.dropped.Add(1)
		}
	}()
	emitter.logger.LogAttrs(context.Background(), slog.LevelInfo, message, attrs...)
}

func appendIfPresent(attrs []slog.Attr, name, value string) []slog.Attr {
	if strings.TrimSpace(value) == "" {
		return attrs
	}
	return append(attrs, slog.String(name, value))
}

// guardedWriter counts a failing sink instead of letting it escape.
type guardedWriter struct {
	inner io.Writer
	owner *Emitter
}

func (writer *guardedWriter) Write(payload []byte) (int, error) {
	written, err := writer.inner.Write(payload)
	if err != nil {
		writer.owner.dropped.Add(1)
	}
	return written, err
}
