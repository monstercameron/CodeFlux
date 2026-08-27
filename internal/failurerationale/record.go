package failurerationale

import (
	"strconv"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
)

// SubjectKind names what was judged. Closed, so a renderer over it is
// exhaustive and a new kind cannot appear as a blank column.
type SubjectKind string

const (
	// SubjectPlanningTurn is one model turn at a planning phase frontier.
	SubjectPlanningTurn SubjectKind = "planning-turn"
	// SubjectStage is one pipeline stage decision.
	SubjectStage SubjectKind = "stage"
	// SubjectObligation is one gate-failure obligation the run owed an
	// answer on.
	SubjectObligation SubjectKind = "obligation"
	// SubjectNarration is a decision the run published as prose. It is the
	// weakest subject and is derived only for reasons that reach no other
	// durable row -- the provider-unanswered and budget-exhausted families.
	SubjectNarration SubjectKind = "narration"
)

// Record is one judgment, in the shape PIPE-170a asked for.
//
// Every field answers a question a reader of a dead run actually asks: what
// was attempted (SubjectRef/SubjectKind), who refused it (Judge), what they
// said (Verdict/ReasonRedacted), what kind of refusal it was (FailureClass),
// what makes two of them the same (Signature), and where to read the
// underlying rows (EvidenceRefs).
type Record struct {
	// SubjectRef is the runmonitor row handle, ref=<table>#<rowid>, so a
	// reader can always reach the row this was derived from.
	SubjectRef  string
	SubjectKind SubjectKind
	// Judge is the gate, validator, or phase that refused, named the way the
	// run names it.
	Judge string
	// Verdict is the durable verdict word, unchanged from the row.
	Verdict      string
	FailureClass FailureClass
	// Signature is pipeline.NormalizeFailureSignature over ReasonRedacted:
	// what two occurrences of the same failure share.
	Signature string
	// EvidenceRefs are further rows supporting this record.
	EvidenceRefs []string
	// ReasonRedacted is the prose, taken from a column that was already
	// redacted at write time. Nothing in this package widens the redaction
	// boundary; see the package doc and DeriveFromDatabase.
	ReasonRedacted string
	Attempt        uint64
	At             time.Time
}

// ClassificationRule maps an observed reason to a class.
//
// A TABLE RATHER THAN A CHAIN OF IFS, because the rules are evidence and a
// reader needs to audit them against the runs they were derived from. Each
// rule names the phrase it matches and the rung-6 observation that justifies
// it; a rule with no observation behind it is a guess about what runs say.
type ClassificationRule struct {
	// Contains is matched case-insensitively against the reason.
	Contains string
	Class    FailureClass
	// Because is the observation that justifies the rule.
	Because string
}

// classificationRules are ordered: the FIRST match wins, so the more specific
// phrase must precede the more general one. Order is asserted by
// TestPIPE170a_ClassificationRulesAreOrderedMostSpecificFirst.
var classificationRules = []ClassificationRule{
	{
		Contains: "reached the registry",
		Class:    ClassEvidenceMissing,
		Because:  "rung 6 stages 40 and 41: no produced atom or molecule reached the registry, 18 obligations open from attempt 29 to 213",
	},
	{
		Contains: "were blocked or not implemented",
		Class:    ClassEvidenceMissing,
		Because:  "rung 6 stage 35 evidence-bundle: 14 hard gates blocked or not implemented",
	},
	{
		Contains: "deliberate defects",
		Class:    ClassVerificationInsufficient,
		Because:  "rung 6 stage 13 atom-mutation: the tests caught 6 of 12 deliberate defects, threshold 50%",
	},
	{
		Contains: "never executed by any test",
		Class:    ClassVerificationInsufficient,
		Because:  "rung 6 stages 25 and 62: changed lines this run wrote are never executed by any test",
	},
	{
		Contains: "are never tried",
		Class:    ClassVerificationInsufficient,
		Because:  "rung 6 stage 7 atom-case-synthesis: 2 of 8 synthesised cases are never tried",
	},
	{
		Contains: "no fuzz target",
		Class:    ClassVerificationInsufficient,
		Because:  "rung 6 stage 12: a decoding boundary was produced and no fuzz target was written for it",
	},
	{
		Contains: "non-monotonic",
		Class:    ClassNonMonotonic,
		Because:  "agent_outstanding.go:529 publishes the non-monotonic repair rejection verbatim",
	},
	{
		Contains: "retry budget is exhausted",
		Class:    ClassBudgetBackstop,
		Because:  "rung 6 messages: adaptive planning retry budget exhausted at an unchanged frontier, 19 occurrences",
	},
	{
		Contains: "the provider did not answer",
		Class:    ClassProviderUnanswered,
		Because:  "rung 6 messages: 11 occurrences per attempt number across five consecutive attempts",
	},
	{
		Contains: "could not reach the model",
		Class:    ClassProviderUnanswered,
		Because:  "rung 6 messages: the sibling narration of the same provider outage, 11 occurrences per attempt number",
	},
	{
		Contains: "interface contract violation",
		Class:    ClassValidatorRefusedShape,
		Because:  "rung 6 planning_phase_turns: all 8 rejections are 7 interface contract violations, byte-identical",
	},
	{
		Contains: "response rejected",
		Class:    ClassValidatorRefusedShape,
		Because:  "adaptive_planning_execution.go:182 prefixes every semantic refusal with <phase> response rejected",
	},
	{
		Contains: "scope",
		Class:    ClassScopeViolation,
		Because:  "internal/repair/patch.go ScopeRefusal and ScopeInsufficient both phrase their refusals around scope",
	},
}

// ClassificationRules exposes the rule table so a test can audit it and a
// reader can see why a record was classified as it was.
func ClassificationRules() []ClassificationRule {
	out := make([]ClassificationRule, len(classificationRules))
	copy(out, classificationRules)
	return out
}

// Classify assigns a failure class to one reason.
//
// Structural facts win over prose. A decode verdict and an upstream-blocked
// rationale code are recorded by the machinery itself and are not open to
// interpretation, so they are decided before the phrase table is consulted;
// the table only reads prose, which is the least reliable evidence available
// and is therefore asked last.
//
// An unrecognised reason becomes ClassUnclassified rather than the nearest
// neighbour. That is the whole point of the escape hatch: a taxonomy that
// always finds a bucket cannot report that it has stopped describing reality.
func Classify(kind SubjectKind, verdict, reason string) FailureClass {
	switch {
	case kind == SubjectPlanningTurn && strings.EqualFold(verdict, "decode-rejected"):
		return ClassDecodeRejected
	case kind == SubjectStage && strings.EqualFold(verdict, "upstream-blocked"):
		return ClassUpstreamBlocked
	}
	lowered := strings.ToLower(reason)
	for _, rule := range classificationRules {
		if strings.Contains(lowered, rule.Contains) {
			return rule.Class
		}
	}
	return ClassUnclassified
}

// New builds one record, normalizing the signature from the reason.
//
// The signature is computed here rather than by each caller so that every
// record in a stream is comparable: two derivations that normalized
// differently would produce counts that look like recurrence and are not.
func New(
	kind SubjectKind,
	subjectRef, judge, verdict, reasonRedacted string,
	attempt uint64,
	at time.Time,
	evidenceRefs ...string,
) Record {
	return Record{
		SubjectRef:     subjectRef,
		SubjectKind:    kind,
		Judge:          judge,
		Verdict:        verdict,
		FailureClass:   Classify(kind, verdict, reasonRedacted),
		Signature:      pipeline.NormalizeFailureSignature(reasonRedacted),
		EvidenceRefs:   evidenceRefs,
		ReasonRedacted: reasonRedacted,
		Attempt:        attempt,
		At:             at,
	}
}

// Reference is the runmonitor row handle convention, shared with PIPE-168a's
// decision tree so one reader's habits work on both.
func Reference(table string, rowID int64) string {
	return "ref=" + table + "#" + strconv.FormatInt(rowID, 10)
}
