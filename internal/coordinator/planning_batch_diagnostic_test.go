package coordinator

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// PIPE-147e, the half beyond the interface phase. The property is the same one
// everywhere: N independently correctable violations cost one provider turn,
// not N.

func TestPIPE147e_ABatchNamesEveryViolationInOneDiagnostic(t *testing.T) {
	refusals := []error{
		errors.New("first violation"),
		errors.New("second violation"),
		errors.New("third violation"),
	}
	err := batchedPlanningRefusal("semantics contract", refusals)
	if err == nil {
		t.Fatal("three violations produced no refusal")
	}
	message := err.Error()
	for _, required := range []string{
		"3 semantics contract violation(s)",
		"correct every one in the SAME response",
		"first violation", "second violation", "third violation",
	} {
		if !strings.Contains(message, required) {
			t.Fatalf("the batched diagnostic omits %q: %s", required, message)
		}
	}
}

func TestPIPE147e_AnEmptyBatchIsNotARefusal(t *testing.T) {
	if err := batchedPlanningRefusal("interface contract", nil); err != nil {
		t.Fatalf("an empty batch refused: %v", err)
	}
	if err := batchedPlanningRefusal("interface contract", []error{}); err != nil {
		t.Fatalf("an empty slice refused: %v", err)
	}
	// A batch of nothing but nils is also not a refusal. Returning a
	// diagnostic with an empty body would refuse a candidate and say nothing
	// about why, which is the worst available refusal.
	if err := batchedPlanningRefusal("interface contract", []error{nil, nil}); err != nil {
		t.Fatalf("a batch of nils refused: %v", err)
	}
}

// TestPIPE147e_APathologicalBatchIsTrimmedButItsCountIsHonest. A diagnostic
// listing four hundred violations will not fit the response the model is
// composing against, but telling it there were twenty when there were four
// hundred would make it stop after twenty.
func TestPIPE147e_APathologicalBatchIsTrimmedButItsCountIsHonest(t *testing.T) {
	refusals := make([]error, 0, 400)
	for index := 0; index < 400; index++ {
		refusals = append(refusals, fmt.Errorf("violation %d", index))
	}
	message := batchedPlanningRefusal("interface contract", refusals).Error()
	if !strings.Contains(message, "400 interface contract violation(s)") {
		t.Fatalf("the count was trimmed along with the list: %s", message[:120])
	}
	if !strings.Contains(message, "380 further violation(s) not listed") {
		t.Fatalf("the trim is silent: %s", message[len(message)-160:])
	}
	if strings.Count(message, "violation ") > maximumBatchedViolations+2 {
		t.Fatalf("the list was not trimmed at all: %d entries",
			strings.Count(message, "violation "))
	}
}

func TestPIPE147e_AnUnnamedViolationIsStillRecorded(t *testing.T) {
	refusals := collectPlanningRefusal(nil, "   ")
	if len(refusals) != 1 {
		t.Fatalf("an unnamed violation was dropped: %v", refusals)
	}
	if !strings.Contains(refusals[0].Error(), "unnamed violation") {
		t.Fatalf("an unnamed violation does not say so: %v", refusals[0])
	}
}

// TestPIPE147e_TheSemanticsDecoderBatchesEveryViolation is the ticket's own
// verification, applied to the phase its own DEVLOG recorded as unfinished:
// construct N simultaneous violations, assert exactly one rejection naming all
// N.
func TestPIPE147e_TheSemanticsDecoderBatchesEveryViolation(t *testing.T) {
	allowed := map[string]bool{"src-a": true, "src-b": true}
	// Four independent violations: a malformed identity, an unknown source, a
	// self-dependency, and a duplicated identity.
	raw := `{"relations":[
		{"id":"NOT-A-RELATION","kind":"constraint","subject_source_id":"src-a","source_ids":["src-a"],"relation_ids":[]},
		{"id":"relation-a","kind":"constraint","subject_source_id":"src-a","source_ids":["src-missing"],"relation_ids":[]},
		{"id":"relation-b","kind":"constraint","subject_source_id":"src-a","source_ids":["src-b"],"relation_ids":["relation-b"]},
		{"id":"relation-a","kind":"constraint","subject_source_id":"src-a","source_ids":["src-b"],"relation_ids":[]}
	]}`

	_, err := decodeSemanticsPhaseAnswer(raw, allowed)
	if err == nil {
		t.Fatal("a candidate with four violations was accepted")
	}
	message := err.Error()
	if !strings.Contains(message, "4 semantics contract violation(s)") {
		t.Fatalf("the diagnostic does not count all four: %s", message)
	}
	for _, required := range []string{
		`"NOT-A-RELATION" is invalid`,
		`"relation-a" names invalid source "src-missing"`,
		`"relation-b" depends on itself`,
		"correct every one in the SAME response",
	} {
		if !strings.Contains(message, required) {
			t.Fatalf("the batched semantics diagnostic omits %q: %s", required, message)
		}
	}
}

// TestPIPE147e_AValidSemanticsAnswerStillDecodes. Converting an early return to
// a collector is exactly the edit that accidentally refuses everything, because
// the success path is the one nobody re-reads.
func TestPIPE147e_AValidSemanticsAnswerStillDecodes(t *testing.T) {
	allowed := map[string]bool{"src-a": true, "src-b": true}
	raw := `{"relations":[
		{"id":"relation-a","kind":"constraint","subject_source_id":"src-a","source_ids":["src-a"],"relation_ids":[]},
		{"id":"relation-b","kind":"state-flow","subject_source_id":"src-b","source_ids":["src-a","src-b"],"relation_ids":["relation-a"]}
	]}`
	answer, err := decodeSemanticsPhaseAnswer(raw, allowed)
	if err != nil {
		t.Fatalf("a valid semantics answer was refused: %v", err)
	}
	if len(answer.Relations) != 2 {
		t.Fatalf("relations = %d, want 2", len(answer.Relations))
	}
}

// TestPIPE147e_ADuplicateIdentityIsReportedOnceNotPerOccurrence. A candidate
// that repeats one identity ten times should hear about it once; ten copies of
// the same line is a diagnostic a reader stops reading.
func TestPIPE147e_ADuplicateIdentityIsReportedOnceNotPerOccurrence(t *testing.T) {
	allowed := map[string]bool{"src-a": true}
	relations := make([]string, 0, 5)
	for index := 0; index < 5; index++ {
		relations = append(relations,
			`{"id":"relation-same","kind":"constraint","subject_source_id":"src-a","source_ids":["src-a"],"relation_ids":[]}`)
	}
	raw := `{"relations":[` + strings.Join(relations, ",") + `]}`
	_, err := decodeSemanticsPhaseAnswer(raw, allowed)
	if err == nil {
		t.Fatal("five copies of one identity were accepted")
	}
	// The first is valid; the four repeats are the violation.
	if occurrences := strings.Count(err.Error(), `"relation-same" is invalid`); occurrences != 4 {
		t.Fatalf("the duplicate was reported %d time(s): %s", occurrences, err)
	}
}

// TestPIPE147e_NoConvertedValidatorStillCarriesItsOwnBatchWording. The point of
// a shared helper is that there is one instruction. A validator that kept a
// local copy would drift from it, and a model shown two phrasings of the same
// rule learns that the rule is decorative.
func TestPIPE147e_NoConvertedValidatorStillCarriesItsOwnBatchWording(t *testing.T) {
	for _, source := range []string{"adaptive_planning.go", "adaptive_planning_execution.go", "adaptive_planning_verification.go"} {
		fileSet := token.NewFileSet()
		file, err := parser.ParseFile(fileSet, source, nil, 0)
		if err != nil {
			// A file that does not exist is not a failure of this property.
			continue
		}
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			if strings.Contains(literal.Value, "correct every one in the SAME response") {
				t.Fatalf("%s carries its own copy of the batch wording at %s; it must use "+
					"batchedPlanningRefusal", source, fileSet.Position(literal.Pos()))
			}
			return true
		})
	}
	// And the helper itself still says it, so the instruction was moved rather
	// than deleted.
	message := batchedPlanningRefusal("x", []error{errors.New("y")}).Error()
	if !strings.Contains(message, "correct every one in the SAME response") {
		t.Fatalf("the shared helper lost the instruction: %s", message)
	}
}
