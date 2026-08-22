package coordinator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/storage"
)

func policyTestRequirement() string {
	return "Write a program that prints one line per step. It starts on 127.0.0.1.\n\n<<<ACCEPTANCE\nexpected:\n201 pending\n409 taken\n>>>"
}

func TestApplyMechanicalInterfaceCorrectionsResetUnauthorizedTerminators(t *testing.T) {
	requirement := policyTestRequirement()
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:   "if-cli",
		Kind: "cli",
		Outputs: []interfaceOutputAnswer{
			{ID: "out-step-signup", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "signup result", TerminatorPolicy: "newline"},
			{ID: "out-step-login", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "login result", TerminatorPolicy: "no-newline"},
			{ID: "out-stderr", Channel: "stderr", Domain: "bytes", Cardinality: "optional-one", Framing: "empty stream", TerminatorPolicy: "newline"},
		},
	}}}

	corrected, annotations := applyMechanicalInterfaceCorrections(requirement, answer)
	// Three terminator resets plus two framing repairs: the requirement says
	// "one line" and none of the framings records it, so the mechanical layer
	// fixes both classes in one pass.
	if len(annotations) != 5 {
		t.Fatalf("annotations=%d (%v), want 5", len(annotations), annotations)
	}
	for _, output := range corrected.Interfaces[0].Outputs {
		if output.TerminatorPolicy != "unspecified" {
			t.Fatalf("output %s kept terminator_policy %q", output.ID, output.TerminatorPolicy)
		}
		matched := false
		for _, annotation := range annotations {
			if annotation.TargetID == output.ID && annotation.Gate == "unauthorized-byte-terminator" &&
				annotation.Field == "terminator_policy" && annotation.After == "unspecified" {
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("output %s has no matching annotation among %v", output.ID, annotations)
		}
	}
}

func TestApplyMechanicalInterfaceCorrectionsKeepGroundedTerminators(t *testing.T) {
	requirement := "Print each result followed by a newline.\n\n<<<ACCEPTANCE\nexpected:\n7\n>>>"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:      "if-cli",
		Kind:    "cli",
		Outputs: []interfaceOutputAnswer{{ID: "out-value", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", TerminatorPolicy: "newline"}},
	}}}

	corrected, annotations := applyMechanicalInterfaceCorrections(requirement, answer)
	if len(annotations) != 0 {
		t.Fatalf("annotations=%v, want none for byte-authoritative requirement", annotations)
	}
	if corrected.Interfaces[0].Outputs[0].TerminatorPolicy != "newline" {
		t.Fatalf("grounded newline was stripped: %+v", corrected.Interfaces[0].Outputs[0])
	}
}

func TestApplyMechanicalInterfaceCorrectionsAddOneLineFraming(t *testing.T) {
	requirement := policyTestRequirement()
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:   "if-cli",
		Kind: "cli",
		Outputs: []interfaceOutputAnswer{
			{ID: "out-signup", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "signup status and result", TerminatorPolicy: "unspecified"},
			{ID: "out-taken", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "", TerminatorPolicy: "unspecified"},
		},
	}}}

	corrected, annotations := applyMechanicalInterfaceCorrections(requirement, answer)
	if len(annotations) != 2 {
		t.Fatalf("annotations=%d (%v), want 2", len(annotations), annotations)
	}
	if first := corrected.Interfaces[0].Outputs[0].Framing; first != "signup status and result; one line" {
		t.Fatalf("framing %q, want appended phrase", first)
	}
	if second := corrected.Interfaces[0].Outputs[1].Framing; second != "one line" {
		t.Fatalf("empty framing %q, want \"one line\"", second)
	}
	if _, err := validateInterfaceEvidenceWithAnnotations(requirement, corrected); err != nil {
		t.Fatalf("corrected candidate still refused: %v", err)
	}
}

func TestApplyMechanicalInterfaceCorrectionsSkipWhenFramingAlreadyCovers(t *testing.T) {
	requirement := policyTestRequirement()
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:      "if-cli",
		Kind:    "cli",
		Outputs: []interfaceOutputAnswer{{ID: "out-value", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line per step", TerminatorPolicy: "unspecified"}},
	}}}

	corrected, annotations := applyMechanicalInterfaceCorrections(requirement, answer)
	if len(annotations) != 0 {
		t.Fatalf("annotations=%v, want none when framing already covers", annotations)
	}
	if corrected.Interfaces[0].Outputs[0].Framing != "one line per step" {
		t.Fatalf("covering framing was rewritten: %q", corrected.Interfaces[0].Outputs[0].Framing)
	}
}

func TestLiteralGroundingGateAnnotatesInsteadOfRefusing(t *testing.T) {
	requirement := "Read commands separated by --- until end of input."
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:   "if-cli",
		Kind: "cli",
		Inputs: []interfaceInputAnswer{{
			ID: "in-separator", Name: "separator", Transport: "stdin", Position: -1, Key: "",
			Cardinality: "required-one", Domain: "literal", Literal: "---", MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
			Evidence: []string{"read commands"},
		}},
		Outputs: []interfaceOutputAnswer{{ID: "out-value", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "one line", TerminatorPolicy: "unspecified"}},
	}}}

	annotations, err := validateInterfaceEvidenceWithAnnotations(requirement, answer)
	if err != nil {
		t.Fatalf("advisory literal-grounding gate refused: %v", err)
	}
	found := false
	for _, annotation := range annotations {
		if annotation.Gate == "literal-grounding" && annotation.TargetID == "in-separator" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("literal-grounding annotation missing: %v", annotations)
	}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("wrapper diverged from annotated validation: %v", err)
	}
}

func TestOneLineFramingResidueAnnotatedWhenNoStdoutOutputExists(t *testing.T) {
	requirement := policyTestRequirement()
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:      "if-http",
		Kind:    "http",
		Outputs: []interfaceOutputAnswer{{ID: "out-body", Channel: "http-body", Domain: "json", Cardinality: "required-one", Framing: "json body", TerminatorPolicy: "unspecified"}},
	}}}

	annotations, err := validateInterfaceEvidenceWithAnnotations(requirement, answer)
	if err != nil {
		t.Fatalf("residual framing gate refused after demotion: %v", err)
	}
	found := false
	for _, annotation := range annotations {
		if annotation.Gate == "one-line-framing" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("one-line-framing residue annotation missing: %v", annotations)
	}
}

func TestValidateInterfaceEvidenceWrapperMatchesAnnotatedValidation(t *testing.T) {
	good := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:      "if-cli",
		Kind:    "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"one integer command-line argument"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-value", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", TerminatorPolicy: "unspecified", Evidence: []string{"prints it on stdout"}}},
	}}}
	bad := good
	// The slice backs both values, so build the invalid variant as a distinct
	// answer rather than mutating the shared array.
	bad.Interfaces = []interfaceAnswer{good.Interfaces[0]}
	bad.Interfaces[0].Inputs = []interfaceInputAnswer{good.Interfaces[0].Inputs[0]}
	bad.Interfaces[0].Inputs[0].Position = -1

	requirement := "Read one integer command-line argument and prints it on stdout. The value appears as one line."
	if _, err := validateInterfaceEvidenceWithAnnotations(requirement, good); err != nil {
		t.Fatalf("valid candidate refused: %v", err)
	}
	if err := validateInterfaceEvidence(requirement, good); err != nil {
		t.Fatalf("wrapper refused valid candidate: %v", err)
	}
	_, annotatedErr := validateInterfaceEvidenceWithAnnotations(requirement, bad)
	wrapperErr := validateInterfaceEvidence(requirement, bad)
	if annotatedErr == nil || wrapperErr == nil {
		t.Fatalf("invalid candidate accepted: annotated=%v wrapper=%v", annotatedErr, wrapperErr)
	}
	if annotatedErr.Error() != wrapperErr.Error() {
		t.Fatalf("wrapper error %q differs from annotated error %q", wrapperErr, annotatedErr)
	}
}

func TestSummarizeInterfaceGateAnnotations(t *testing.T) {
	if summary := summarizeInterfaceGateAnnotations(nil); summary != "" {
		t.Fatalf("empty annotations summarized as %q", summary)
	}
	annotations := make([]interfaceGateAnnotation, 0, 7)
	for index := 0; index < 7; index++ {
		annotations = append(annotations, interfaceGateAnnotation{
			Gate: "unauthorized-byte-terminator", TargetID: "out-x", Field: "terminator_policy",
			Before: "newline", After: "unspecified",
		})
	}
	summary := summarizeInterfaceGateAnnotations(annotations)
	if !strings.Contains(summary, "7 host annotation(s)") || !strings.HasSuffix(summary, ", ...") {
		t.Fatalf("capped summary malformed: %q", summary)
	}
	if strings.Count(summary, "unauthorized-byte-terminator") != 5 {
		t.Fatalf("summary listed more than the cap: %q", summary)
	}
}

// TestInterfaceGateClassificationCoversEveryValidatorRefusal is the PIPE-147a
// meta-test: every refusal inside validateInterfaceEvidenceWithAnnotations
// must carry a row in interfaceGatePolicies whose Site matches its diagnostic,
// and every recorded class must be one of the three known values. A refusal
// added without a classification fails here instead of silently spending rung
// retry budgets.
func TestInterfaceGateClassificationCoversEveryValidatorRefusal(t *testing.T) {
	source := "adaptive_planning.go"
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, source, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", source, err)
	}
	var body *ast.FuncDecl
	for _, declaration := range file.Decls {
		declaration, ok := declaration.(*ast.FuncDecl)
		if !ok || declaration.Name.Name != "validateInterfaceEvidenceWithAnnotations" {
			continue
		}
		body = declaration
		break
	}
	if body == nil {
		t.Fatalf("validateInterfaceEvidenceWithAnnotations not found in %s", source)
	}
	refusals := 0
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := selector.X.(*ast.Ident)
		if !ok {
			return true
		}
		isFmtErrorf := pkg.Name == "fmt" && selector.Sel.Name == "Errorf"
		isErrorsNew := pkg.Name == "errors" && selector.Sel.Name == "New"
		if !isFmtErrorf && !isErrorsNew {
			return true
		}
		if len(call.Args) == 0 {
			return true
		}
		message, ok := constantStringLiteral(call.Args[0])
		if !ok {
			t.Fatalf("refusal message at %s is not a constant string", fileSet.Position(call.Pos()))
		}
		policy, matched := interfaceGateClassFor(message)
		if !matched {
			t.Fatalf("unclassified validator refusal: %q", message)
		}
		switch policy.Class {
		case interfaceGateSemanticBlock, interfaceGateMechanicalCorrectable, interfaceGateAdvisoryAnnotate:
		default:
			t.Fatalf("policy %s carries unknown class %q", policy.Name, policy.Class)
		}
		refusals++
		return true
	})
	if refusals < 20 {
		t.Fatalf("meta-test saw only %d refusals; the walk is broken", refusals)
	}
}

func constantStringLiteral(expression ast.Expr) (string, bool) {
	switch value := expression.(type) {
	case *ast.BasicLit:
		if value.Kind != token.STRING {
			return "", false
		}
		unquoted, err := strconv.Unquote(value.Value)
		if err != nil {
			return "", false
		}
		return unquoted, true
	case *ast.BinaryExpr:
		if value.Op != token.ADD {
			return "", false
		}
		left, ok := constantStringLiteral(value.X)
		if !ok {
			return "", false
		}
		right, ok := constantStringLiteral(value.Y)
		if !ok {
			return "", false
		}
		return left + right, true
	case *ast.ParenExpr:
		return constantStringLiteral(value.X)
	default:
		return "", false
	}
}

// TestOverflowCollapseNeverEmitsBlockingPlaceholder is the PIPE-147d
// regression test for finding opaque-unresolved-overflow (2026-08-20): a
// surface whose unresolved set cannot canonicalize must never come back with
// a blocking-ambiguity placeholder this run's own hostile reviewer will
// confirm against it.
func TestOverflowCollapseNeverEmitsBlockingPlaceholder(t *testing.T) {
	conflicted := []interfaceUnresolvedAnswer{
		{ID: "unresolved-a", ScopeID: "in-a", PolicyKind: "range", Field: "range", Class: "implementation-choice", Constraint: "A"},
		{ID: "unresolved-b", ScopeID: "in-a", PolicyKind: "range", Field: "integer limits", Class: "blocking-ambiguity", Constraint: "B"},
	}
	if _, ok := canonicalizeInterfaceUnresolved(conflicted); ok {
		t.Fatal("expected canonicalization to refuse conflicting leaves")
	}
	collapsed := collapseInterfaceUnresolvedOverflow("if-http", conflicted)
	for _, leaf := range collapsed {
		if leaf.Class == "blocking-ambiguity" {
			t.Fatalf("collapse emitted a blocking placeholder: %+v", leaf)
		}
	}
	if len(collapsed) != 2 {
		t.Fatalf("collapsed=%d leaves, want first-wins leaf plus marker", len(collapsed))
	}
	if collapsed[0].ID != "unresolved-a" || collapsed[0].Constraint != "A" {
		t.Fatalf("first claim did not win: %+v", collapsed[0])
	}
	marker := collapsed[len(collapsed)-1]
	if marker.ID != "unresolved-collapsed-overflow" || marker.Class != "implementation-choice" {
		t.Fatalf("marker malformed: %+v", marker)
	}
	if !strings.Contains(marker.Constraint, "1 conflicting") {
		t.Fatalf("marker does not count the collapsed leaf: %q", marker.Constraint)
	}

	volume := make([]interfaceUnresolvedAnswer, 0, 200)
	for index := 0; index < 200; index++ {
		volume = append(volume, interfaceUnresolvedAnswer{
			ID:         fmt.Sprintf("unresolved-v%03d", index),
			ScopeID:    fmt.Sprintf("in-v%03d", index),
			PolicyKind: "other",
			Field:      "policy", Class: "implementation-choice", Constraint: "unique",
		})
	}
	collapsedVolume := collapseInterfaceUnresolvedOverflow("if-http", volume)
	if len(collapsedVolume) > 128 {
		t.Fatalf("collapsed set holds %d leaves, schema bound is 128", len(collapsedVolume))
	}
	for _, leaf := range collapsedVolume {
		if leaf.Class == "blocking-ambiguity" {
			t.Fatalf("volume collapse emitted a blocking placeholder: %+v", leaf)
		}
	}
	last := collapsedVolume[len(collapsedVolume)-1]
	if last.ID != "unresolved-collapsed-overflow" || last.ScopeID != "if-http" {
		t.Fatalf("volume marker missing or mis-scoped: %+v", last)
	}
}

// TestNormalizerUsesCollapseInsteadOfBlockingPlaceholder drives the failure
// through normalizeInterfaceUncertainty, the exact path that authored the
// 2026-08-20 blocker.
func TestNormalizerUsesCollapseInsteadOfBlockingPlaceholder(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:   "if-signup",
		Kind: "http",
		Unresolved: []interfaceUnresolvedAnswer{
			{ID: "unresolved-one", ScopeID: "if-signup", PolicyKind: "range", Field: "range", Class: "implementation-choice", Constraint: "A"},
			{ID: "unresolved-two", ScopeID: "if-signup", PolicyKind: "range", Field: "other range", Class: "blocking-ambiguity", Constraint: "B"},
		},
	}}}
	normalized := normalizeInterfaceUncertainty("", answer)
	for _, leaf := range normalized.Interfaces[0].Unresolved {
		if leaf.ID == "unresolved-overflow" {
			t.Fatal("normalizer still authors the blocking overflow placeholder")
		}
	}
	found := false
	for _, leaf := range normalized.Interfaces[0].Unresolved {
		if leaf.ID == "unresolved-collapsed-overflow" {
			found = true
		}
	}
	if !found {
		t.Fatalf("collapse marker missing from normalized leaves: %+v", normalized.Interfaces[0].Unresolved)
	}
}

// TestInterfaceContractRefusalsBatchIntoOneDiagnostic is the PIPE-147e
// regression test: several simultaneous contract violations must produce one
// rejection naming all of them, not one refusal per provider turn.
func TestInterfaceContractRefusalsBatchIntoOneDiagnostic(t *testing.T) {
	requirement := "Take a number as the first command-line argument. Print only the count on one line.\n\n<<<ACCEPTANCE\nargs: 3\nexpected:\n7\n>>>"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID:      "if-cli",
		Kind:    "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"first command-line argument"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-count", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "the count", TerminatorPolicy: "newline", Evidence: []string{"Print only the count on one line."}}},
	}}}

	_, err := validateInterfaceEvidenceWithAnnotations(requirement, answer)
	if err == nil {
		t.Fatal("candidate violating three contracts was accepted")
	}
	for _, fragment := range []string{
		"3 interface contract violation(s)",
		"print only",
		"byte-level terminator",
		`acceptance argument 0="3"`,
		"correct every one in the SAME response",
	} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("batched diagnostic omitted %q: %v", fragment, err)
		}
	}
}

// TestPIPE147b_DurableAnnotationsCarryClassOrdinalAndIdentity covers the
// conversion from the in-memory annotation to the record the acceptance
// transaction retains.
func TestPIPE147b_DurableAnnotationsCarryClassOrdinalAndIdentity(t *testing.T) {
	records := durablePlanningGateAnnotations("turn-x", "interface", []interfaceGateAnnotation{
		{Gate: "unauthorized-byte-terminator", Class: interfaceGateMechanicalCorrectable,
			TargetID: "out-a", Field: "terminator_policy", Before: "newline", After: "unspecified", Note: "n"},
		{Gate: "literal-grounding", Class: interfaceGateAdvisoryAnnotate,
			TargetID: "in-a", Field: "evidence", Before: "---", After: "---", Note: "n"},
	})
	if len(records) != 2 {
		t.Fatalf("records=%d, want 2: %#v", len(records), records)
	}
	if records[0].Class != storage.PlanningGateMechanicalCorrectable ||
		records[1].Class != storage.PlanningGateAdvisoryAnnotate {
		t.Fatalf("classes did not survive conversion: %#v", records)
	}
	if records[0].Ordinal != 0 || records[1].Ordinal != 1 {
		t.Fatalf("ordinals=%d,%d, want 0,1", records[0].Ordinal, records[1].Ordinal)
	}
	if records[0].ID == records[1].ID {
		t.Fatalf("two annotations of one turn share identity %q", records[0].ID)
	}
	for _, record := range records {
		if !strings.HasPrefix(record.ID, "turn-x#") || record.Phase != "interface" {
			t.Fatalf("record is not bound to its turn and phase: %#v", record)
		}
	}
}

// TestPIPE147b_IdenticalAnnotationsAreNotCollapsed. Two outputs of one surface
// carrying the same unauthorized terminator produce byte-identical annotations,
// and both corrections really happened. A content-addressed identity would
// report one, under-stating what the host changed.
func TestPIPE147b_IdenticalAnnotationsAreNotCollapsed(t *testing.T) {
	same := interfaceGateAnnotation{
		Gate: "unauthorized-byte-terminator", Class: interfaceGateMechanicalCorrectable,
		TargetID: "out-a", Field: "terminator_policy", Before: "newline", After: "unspecified", Note: "n",
	}
	records := durablePlanningGateAnnotations("turn-y", "interface", []interfaceGateAnnotation{same, same, same})
	if len(records) != 3 {
		t.Fatalf("records=%d, want 3", len(records))
	}
	seen := map[string]bool{}
	for _, record := range records {
		if seen[record.ID] {
			t.Fatalf("duplicate identity %q", record.ID)
		}
		seen[record.ID] = true
	}
}

// TestPIPE147b_ASemanticBlockAnnotationIsNeverPersisted. That class refuses; it
// cannot annotate. If one appears it is a classification bug, and recording a
// refusal as an accepted correction is the worst available outcome.
func TestPIPE147b_ASemanticBlockAnnotationIsNeverPersisted(t *testing.T) {
	records := durablePlanningGateAnnotations("turn-z", "interface", []interfaceGateAnnotation{
		{Gate: "print-only", Class: interfaceGateSemanticBlock, Field: "framing", Note: "n"},
		{Gate: "literal-grounding", Class: interfaceGateAdvisoryAnnotate, Field: "evidence", Note: "n"},
	})
	if len(records) != 1 {
		t.Fatalf("records=%d, want the advisory one only: %#v", len(records), records)
	}
	if records[0].Gate != "literal-grounding" || records[0].Ordinal != 0 {
		t.Fatalf("dropping the semantic block left a hole in the ordinals: %#v", records[0])
	}
}

// TestPIPE147b_NoAnnotationsProducesNoRecords keeps the ordinary path free of
// an empty slice the storage layer would have to special-case.
func TestPIPE147b_NoAnnotationsProducesNoRecords(t *testing.T) {
	if records := durablePlanningGateAnnotations("turn-q", "interface", nil); records != nil {
		t.Fatalf("records=%#v, want nil", records)
	}
}

// TestPIPE147b_EveryAnnotationSiteSetsItsClass walks the source and fails while
// any interfaceGateAnnotation literal omits Class. An annotation without one is
// silently dropped by the conversion above, so the omission would present as a
// missing record rather than as a compile error.
func TestPIPE147b_EveryAnnotationSiteSetsItsClass(t *testing.T) {
	for _, source := range []string{"adaptive_planning.go", "interface_gate_policy.go"} {
		fileSet := token.NewFileSet()
		file, err := parser.ParseFile(fileSet, source, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", source, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.CompositeLit)
			if !ok {
				return true
			}
			name, ok := literal.Type.(*ast.Ident)
			if !ok || name.Name != "interfaceGateAnnotation" {
				return true
			}
			for _, element := range literal.Elts {
				pair, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if key, ok := pair.Key.(*ast.Ident); ok && key.Name == "Class" {
					return true
				}
			}
			t.Fatalf("%s: an interfaceGateAnnotation literal omits Class; it would be dropped rather than persisted",
				fileSet.Position(literal.Pos()))
			return true
		})
	}
}

// TestPIPE148l_TheRowSummaryMatchesTheInMemorySummary is PIPE-148l's
// verification, and it is a stronger claim than "some row was written".
//
// The coordinator summarises annotations it is holding; storage summarises the
// same annotations after a round trip through SQLite. If the two renderings
// agree for the same data, the persistence is lossless for every field the
// summary reads -- and a reader comparing a live phase report against a
// replayed run report is looking at the same sentence rather than at two
// descriptions of one event.
//
// The two implementations live in different packages and cannot share a
// function without inventing a type nothing else wants, so the equality is
// asserted here instead of assumed. A change to either format fails this.
func TestPIPE148l_TheRowSummaryMatchesTheInMemorySummary(t *testing.T) {
	inMemory := []interfaceGateAnnotation{
		{Gate: "unauthorized-byte-terminator", Class: interfaceGateMechanicalCorrectable,
			TargetID: "out-value", Field: "terminator_policy",
			Before: "newline", After: "unspecified", Note: "the requirement states a line"},
		{Gate: "literal-grounding", Class: interfaceGateAdvisoryAnnotate,
			TargetID: "in-separator", Field: "evidence",
			Before: "---", After: "---", Note: "hostile review decides"},
	}

	// The same annotations as the records the acceptance transaction writes,
	// then as the rows a reader loads back.
	records := durablePlanningGateAnnotations("turn-1", "interface", inMemory)
	rows := make([]storage.PlanningGateAnnotation, 0, len(records))
	for _, record := range records {
		rows = append(rows, storage.PlanningGateAnnotation{
			ID: record.ID, GraphID: "graph-1", Revision: 2, TurnID: "turn-1",
			Ordinal: record.Ordinal, Phase: record.Phase, Gate: record.Gate,
			Class: record.Class, TargetID: record.TargetID, Field: record.Field,
			Before: record.Before, After: record.After, NoteRedacted: record.NoteRedacted,
		})
	}

	fromMemory := summarizeInterfaceGateAnnotations(inMemory)
	fromRows := storage.SummarizePlanningGateAnnotations(rows)
	if fromMemory == "" {
		t.Fatal("the in-memory summary is empty, so this proves nothing")
	}
	if fromRows != fromMemory {
		t.Fatalf("the two renderings disagree:\n  memory: %s\n    rows: %s", fromMemory, fromRows)
	}
}

// TestPIPE148l_BothSummariesCapAndCountTheSameWay. The cap is where two
// independent implementations most easily diverge, because it is the branch
// neither author exercises by hand.
func TestPIPE148l_BothSummariesCapAndCountTheSameWay(t *testing.T) {
	inMemory := make([]interfaceGateAnnotation, 0, 9)
	for index := 0; index < 9; index++ {
		inMemory = append(inMemory, interfaceGateAnnotation{
			Gate: "unauthorized-byte-terminator", Class: interfaceGateMechanicalCorrectable,
			TargetID: "out-value", Field: "terminator_policy",
			Before: "newline", After: "unspecified", Note: "n",
		})
	}
	records := durablePlanningGateAnnotations("turn-1", "interface", inMemory)
	rows := make([]storage.PlanningGateAnnotation, 0, len(records))
	for _, record := range records {
		rows = append(rows, storage.PlanningGateAnnotation{
			ID: record.ID, Ordinal: record.Ordinal, Phase: record.Phase,
			Gate: record.Gate, Class: record.Class, TargetID: record.TargetID,
			Field: record.Field, Before: record.Before, After: record.After,
			NoteRedacted: record.NoteRedacted,
		})
	}
	fromMemory := summarizeInterfaceGateAnnotations(inMemory)
	fromRows := storage.SummarizePlanningGateAnnotations(rows)
	if fromRows != fromMemory {
		t.Fatalf("capped renderings disagree:\n  memory: %s\n    rows: %s", fromMemory, fromRows)
	}
	if !strings.HasSuffix(fromRows, ", ...") || !strings.Contains(fromRows, "9 host annotation(s)") {
		t.Fatalf("the capped summary lost its count or its marker: %s", fromRows)
	}
	// Empty is empty on both sides, so a turn with nothing to say says nothing
	// rather than rendering an empty list.
	if storage.SummarizePlanningGateAnnotations(nil) != summarizeInterfaceGateAnnotations(nil) {
		t.Fatal("the empty case diverges")
	}
}
