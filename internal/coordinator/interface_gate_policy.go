package coordinator

import (
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/storage"
)

// Interface-gate policy (PIPE-147a through PIPE-147e).
//
// Every refusal gate inside validateInterfaceEvidence carries exactly one of
// three policies, recorded here as data so the classification can be audited
// by a test instead of by archaeology:
//
//   - semantic-block: the gate names a contradiction between the proposal and
//     the requirement that hostile review should also treat as blocking. It
//     refuses.
//   - mechanical-correctable: the gate's own diagnostic names the exact
//     corrected value. Refusing spends a provider turn asking the model to
//     type what the host already knows, which is how rung 151 spent five of
//     eight attempts before 2026-08-21. applyMechanicalInterfaceCorrections
//     applies the value and records what changed.
//   - advisory-annotate: the gate enforces prose shape rather than program
//     meaning. It records an annotation and lets hostile review -- the
//     enforcement the retained runs show actually finds real defects -- decide
//     whether the artifact stands.
//
// The retained-run evidence behind the demotions: the 403/401 overlap, the
// account-existence oracle, and four false dependency edges were all found by
// hostile review; the shape gates' refusals were all eventually satisfied by
// reformatting a compliant answer.
type interfaceGateClass string

const (
	interfaceGateSemanticBlock         interfaceGateClass = "semantic-block"
	interfaceGateMechanicalCorrectable interfaceGateClass = "mechanical-correctable"
	interfaceGateAdvisoryAnnotate      interfaceGateClass = "advisory-annotate"
)

// interfaceGateAnnotation records one host-side correction or advisory note
// attached to an accepted interface candidate, so a demoted gate leaves
// evidence rather than silence.
//
// Class is carried per annotation rather than looked up from the gate name,
// because one gate can produce both. The framing gate corrects mechanically
// when there is an output to correct, and annotates advisorily when the
// candidate declares no stdout output a line could belong to -- the same gate,
// two different things to record.
type interfaceGateAnnotation struct {
	Gate     string
	Class    interfaceGateClass
	TargetID string
	Field    string
	Before   string
	After    string
	Note     string
}

// interfaceGatePolicy binds one validator refusal site to its class. Site is a
// stable substring of the gate's diagnostic message; the meta-test walks the
// validator's source and fails while any refusal lacks a row here.
type interfaceGatePolicy struct {
	Name  string
	Class interfaceGateClass
	Site  string
}

var interfaceGatePolicies = []interfaceGatePolicy{
	{Name: "evidence-fragment", Class: interfaceGateSemanticBlock, Site: "is not an exact requirement fragment"},
	{Name: "invents-missing-input-policy", Class: interfaceGateSemanticBlock, Site: "invents missing-input policy"},
	{Name: "invents-malformed-input-policy", Class: interfaceGateSemanticBlock, Site: "invents malformed-input policy"},
	{Name: "argv-position-key", Class: interfaceGateSemanticBlock, Site: "has invalid argv position/key"},
	{Name: "position-on-non-positional", Class: interfaceGateSemanticBlock, Site: "has position on non-positional transport"},
	{Name: "requires-key", Class: interfaceGateSemanticBlock, Site: "requires a key"},
	{Name: "optional-rejects-absence", Class: interfaceGateSemanticBlock, Site: "rejects absence"},
	{Name: "literal-grounding", Class: interfaceGateAdvisoryAnnotate, Site: "literal is not grounded by exact evidence"},
	{Name: "first-line-order", Class: interfaceGateSemanticBlock, Site: "contradicts first-line evidence"},
	{Name: "space-delimiter", Class: interfaceGateSemanticBlock, Site: "contradicts space-delimiter evidence"},
	{Name: "line-record", Class: interfaceGateSemanticBlock, Site: "contradicts line-record evidence"},
	{Name: "invents-field-delimiter", Class: interfaceGateSemanticBlock, Site: "invents field delimiter"},
	{Name: "invents-record-delimiter", Class: interfaceGateSemanticBlock, Site: "invents record delimiter"},
	{Name: "unauthenticated-literal-terminator", Class: interfaceGateSemanticBlock, Site: "has no authenticated literal terminator"},
	{Name: "terminator-not-consumed", Class: interfaceGateSemanticBlock, Site: "literal terminator is not consumed by the next fixed segment"},
	{Name: "terminator-without-literal-termination", Class: interfaceGateSemanticBlock, Site: "has a terminator input without literal termination"},
	{Name: "repeated-record", Class: interfaceGateSemanticBlock, Site: "contradicts repeated-record evidence"},
	{Name: "counted-record-binding", Class: interfaceGateSemanticBlock, Site: "has no preceding integer count binding"},
	{Name: "counted-record-policy", Class: interfaceGateSemanticBlock, Site: "has count_input_id without counted-by-input occurrence"},
	{Name: "invents-occurrence", Class: interfaceGateSemanticBlock, Site: "invents occurrence policy"},
	{Name: "input-order-ungrounded", Class: interfaceGateSemanticBlock, Site: "input order is not grounded"},
	{Name: "invents-line-ending", Class: interfaceGateSemanticBlock, Site: "invents line-ending policy"},
	{Name: "invents-final-terminator", Class: interfaceGateSemanticBlock, Site: "invents final terminator policy"},
	{Name: "unknown-unresolved-scope", Class: interfaceGateSemanticBlock, Site: "has unknown scope"},
	{Name: "invents-unconstrained-authority", Class: interfaceGateSemanticBlock, Site: "invents explicit unconstrained authority"},
	{Name: "deferred-duplicates-acceptance", Class: interfaceGateSemanticBlock, Site: "duplicates coordinator-owned acceptance evidence"},
	{Name: "first-command-line-argument", Class: interfaceGateSemanticBlock, Site: "first command-line argument"},
	{Name: "print-only", Class: interfaceGateSemanticBlock, Site: "print only"},
	{Name: "one-line-framing", Class: interfaceGateMechanicalCorrectable, Site: "at least one output's framing"},
	{Name: "output-inventory-selection", Class: interfaceGateSemanticBlock, Site: "does not select exactly one CLI surface"},
	{Name: "acceptance-record-double-claim", Class: interfaceGateSemanticBlock, Site: "is claimed by both"},
	{Name: "acceptance-record-unbound", Class: interfaceGateSemanticBlock, Site: "is not separately evidence-bound"},
	{Name: "no-stderr-boundary", Class: interfaceGateSemanticBlock, Site: "not represented by a rejected stderr output boundary"},
	{Name: "unauthorized-byte-terminator", Class: interfaceGateMechanicalCorrectable, Site: "byte-level terminator the requirement never"},
	{Name: "acceptance-argument-unbound", Class: interfaceGateSemanticBlock, Site: "is not exactly bound"},
	{Name: "combined-refusals", Class: interfaceGateSemanticBlock, Site: "correct every one in the SAME response"},
}

// interfaceGateClassFor reports the recorded policy for one refusal message.
// The second result is false when no row matches, which is a classification
// gap the meta-test exists to catch.
func interfaceGateClassFor(diagnostic string) (interfaceGatePolicy, bool) {
	for _, policy := range interfaceGatePolicies {
		if strings.Contains(diagnostic, policy.Site) {
			return policy, true
		}
	}
	return interfaceGatePolicy{}, false
}

// applyMechanicalInterfaceCorrections applies the corrections whose exact
// values the validator's own diagnostics name, and returns what changed as
// annotations. It runs after normalizeInterfaceUncertainty on initial
// generations and is deliberately not called on atomic repairs: a repair is
// scoped to named artifacts, and mutating an output the repair did not name
// would breach the lease even when the mutation itself is safe.
func applyMechanicalInterfaceCorrections(requirement string, answer interfacePhaseAnswer) (interfacePhaseAnswer, []interfaceGateAnnotation) {
	lower := strings.ToLower(requirement)
	var annotations []interfaceGateAnnotation
	byteAuthority := strings.Contains(lower, "newline") || strings.Contains(lower, "line break")
	for surfaceIndex := range answer.Interfaces {
		surface := &answer.Interfaces[surfaceIndex]
		if !byteAuthority {
			for outputIndex := range surface.Outputs {
				output := &surface.Outputs[outputIndex]
				if output.TerminatorPolicy != "unspecified" {
					annotations = append(annotations, interfaceGateAnnotation{
						Gate:     "unauthorized-byte-terminator",
						Class:    interfaceGateMechanicalCorrectable,
						TargetID: output.ID,
						Field:    "terminator_policy",
						Before:   output.TerminatorPolicy,
						After:    "unspecified",
						Note:     "the requirement states a line, not which bytes end it; the host applied the value the gate's diagnostic names",
					})
					output.TerminatorPolicy = "unspecified"
				}
			}
		}
		if strings.Contains(lower, "one line") && !interfaceFramingCoversOneLine(*surface) {
			for outputIndex := range surface.Outputs {
				output := &surface.Outputs[outputIndex]
				if output.Channel != "stdout" || framingDescribesASingleLine(strings.ToLower(output.Framing)) {
					continue
				}
				before := output.Framing
				if strings.TrimSpace(before) == "" {
					output.Framing = "one line"
				} else {
					output.Framing = strings.TrimRight(before, " ") + "; one line"
				}
				annotations = append(annotations, interfaceGateAnnotation{
					Gate:     "one-line-framing",
					Class:    interfaceGateMechanicalCorrectable,
					TargetID: output.ID,
					Field:    "framing",
					Before:   before,
					After:    output.Framing,
					Note:     "the requirement says \"one line\"; the host recorded the phrase the framing gate demands",
				})
			}
		}
	}
	return answer, annotations
}

// interfaceFramingCoversOneLine mirrors the acceptance half of the framing
// gate so a correction is applied only when the gate would otherwise refuse.
// The > 1 bound is the gate's: a single output framed as a field-plus-line is
// the case the second clause exists to exclude from counting as coverage.
func interfaceFramingCoversOneLine(surface interfaceAnswer) bool {
	stdoutLineFields := 0
	for _, out := range surface.Outputs {
		framing := strings.ToLower(out.Framing)
		if framingDescribesASingleLine(framing) {
			return true
		}
		if out.Channel == "stdout" && (strings.Contains(framing, "field") || strings.Contains(framing, "value")) && strings.Contains(framing, "line") {
			stdoutLineFields++
		}
	}
	return stdoutLineFields == len(surface.Outputs) && stdoutLineFields > 1
}

// summarizeInterfaceGateAnnotations renders annotations for the phase report
// so a demoted or auto-applied gate is visible in the run record rather than
// silent. It caps the listing so a pathological candidate cannot flood it.
func summarizeInterfaceGateAnnotations(annotations []interfaceGateAnnotation) string {
	if len(annotations) == 0 {
		return ""
	}
	const maximumListed = 5
	listed := annotations
	if len(listed) > maximumListed {
		listed = listed[:maximumListed]
	}
	parts := make([]string, 0, len(listed))
	for _, annotation := range listed {
		parts = append(parts, fmt.Sprintf("%s(%s.%s: %q->%q)", annotation.Gate, annotation.TargetID, annotation.Field, annotation.Before, annotation.After))
	}
	summary := fmt.Sprintf("%d host annotation(s): %s", len(annotations), strings.Join(parts, ", "))
	if len(annotations) > maximumListed {
		summary += ", ..."
	}
	return summary
}

// durablePlanningGateAnnotations converts the in-memory annotations of one
// accepted planning turn into the records the acceptance transaction retains
// (PIPE-147b).
//
// Identity is (turn, ordinal) rather than a content hash. Two annotations of
// one turn can legitimately be identical -- two outputs of the same surface
// carrying the same unauthorized terminator produce the same before/after --
// and a content-addressed identity would silently collapse them into one,
// under-reporting what the host changed.
//
// A semantic-block annotation is impossible by construction: that class
// refuses rather than annotating. If one ever appears it is a classification
// bug, and it is dropped rather than persisted under a class the schema does
// not admit, because a refusal recorded as an acceptance is the worst of the
// available outcomes.
func durablePlanningGateAnnotations(
	turnID string,
	phase string,
	annotations []interfaceGateAnnotation,
) []storage.RecordPlanningGateAnnotation {
	if len(annotations) == 0 {
		return nil
	}
	records := make([]storage.RecordPlanningGateAnnotation, 0, len(annotations))
	for _, annotation := range annotations {
		var class storage.PlanningGateAnnotationClass
		switch annotation.Class {
		case interfaceGateMechanicalCorrectable:
			class = storage.PlanningGateMechanicalCorrectable
		case interfaceGateAdvisoryAnnotate:
			class = storage.PlanningGateAdvisoryAnnotate
		default:
			continue
		}
		note := strings.TrimSpace(annotation.Note)
		if note == "" {
			note = "no note recorded"
		}
		records = append(records, storage.RecordPlanningGateAnnotation{
			ID:           fmt.Sprintf("%s#gate-%d", turnID, len(records)),
			Ordinal:      uint32(len(records)),
			Phase:        phase,
			Gate:         annotation.Gate,
			Class:        class,
			TargetID:     annotation.TargetID,
			Field:        annotation.Field,
			Before:       truncateAnnotationValue(annotation.Before),
			After:        truncateAnnotationValue(annotation.After),
			NoteRedacted: truncateAnnotationNote(note),
		})
	}
	return records
}

// truncateAnnotationValue bounds one retained before/after value.
//
// A candidate field is schema-bounded well below this, so truncation should
// never fire; it exists so that a future schema widening degrades the record
// rather than failing the acceptance it is attached to. Truncation is marked,
// because a silently shortened value read later as complete is worse than no
// value.
func truncateAnnotationValue(value string) string {
	const bound = 4096
	if len(value) <= bound {
		return value
	}
	return value[:bound-len(annotationTruncationMarker)] + annotationTruncationMarker
}

func truncateAnnotationNote(note string) string {
	const bound = 2048
	if len(note) <= bound {
		return note
	}
	return note[:bound-len(annotationTruncationMarker)] + annotationTruncationMarker
}

const annotationTruncationMarker = "...[truncated]"
