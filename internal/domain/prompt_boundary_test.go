package domain

import (
	"errors"
	"testing"
)

func TestPIPE139cl_PromptBoundaryKindClosedVocabulary(t *testing.T) {
	for _, kind := range AllPromptBoundaryKinds() {
		if !kind.IsValid() {
			t.Fatalf("declared kind %q reports invalid", kind)
		}
	}
	if PromptBoundaryKind("unknown-kind").IsValid() {
		t.Fatal("undeclared kind reports valid")
	}
}

func TestPIPE139cl_ValidatePromptBoundaryIdentity(t *testing.T) {
	tests := []struct {
		name           string
		kind           PromptBoundaryKind
		repairCategory string
		wantErr        bool
	}{
		{"structured planning with no category", PromptBoundaryKindStructuredPlanning, "", false},
		{"initial implementation with no category", PromptBoundaryKindInitialImplementation, "", false},
		{"repair category projection with a name", PromptBoundaryKindRepairCategoryProjection, "coverage", false},
		{"repair category projection with no name refused", PromptBoundaryKindRepairCategoryProjection, "", true},
		{"structured planning with a stray category refused", PromptBoundaryKindStructuredPlanning, "coverage", true},
		{"unknown kind refused", PromptBoundaryKind("bogus"), "", true},
		{"untrimmed category refused", PromptBoundaryKindRepairCategoryProjection, " coverage ", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidatePromptBoundaryIdentity(test.kind, test.repairCategory)
			if test.wantErr && err == nil {
				t.Fatal("want error, got nil")
			}
			if !test.wantErr && err != nil {
				t.Fatalf("want no error, got %v", err)
			}
			if test.wantErr && !errors.Is(err, ErrInvalidPromptBoundary) {
				t.Fatalf("error = %v, want wrapping ErrInvalidPromptBoundary", err)
			}
		})
	}
}

func TestPIPE139cl_PromptBoundaryDecisionTransitions(t *testing.T) {
	if err := ValidatePromptBoundaryDecisionTransition(
		PromptBoundaryDecisionStatePending, PromptBoundaryDecisionStatePassed,
	); err != nil {
		t.Fatalf("pending -> passed: %v", err)
	}
	if err := ValidatePromptBoundaryDecisionTransition(
		PromptBoundaryDecisionStatePending, PromptBoundaryDecisionStateRefused,
	); err != nil {
		t.Fatalf("pending -> refused: %v", err)
	}
	err := ValidatePromptBoundaryDecisionTransition(
		PromptBoundaryDecisionStatePassed, PromptBoundaryDecisionStateRefused,
	)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("passed -> refused error = %v, want ErrInvalidTransition", err)
	}
	err = ValidatePromptBoundaryDecisionTransition(PromptBoundaryDecisionState("bogus"), PromptBoundaryDecisionStatePassed)
	if !errors.Is(err, ErrUnknownState) {
		t.Fatalf("bogus -> passed error = %v, want ErrUnknownState", err)
	}
}

// TestPIPE139cl_NoLaterBoundaryUntilPredecessorPassed proves the ticket's
// core sequencing gate: "No later prompt boundary may run until the current
// boundary survives independent hostile review" -- while still leaving a
// refused boundary repairable via a same-slot retry.
func TestPIPE139cl_NoLaterBoundaryUntilPredecessorPassed(t *testing.T) {
	if err := ValidatePromptBoundarySequenceEntry(false, "", false); err != nil {
		t.Fatalf("first boundary with no predecessor: %v", err)
	}
	if err := ValidatePromptBoundarySequenceEntry(false, "", true); err != nil {
		t.Fatalf("first boundary with no predecessor (same-slot flag ignored): %v", err)
	}

	// A pending predecessor blocks everything -- same slot or a different one.
	for _, sameSlot := range []bool{true, false} {
		err := ValidatePromptBoundarySequenceEntry(true, PromptBoundaryDecisionStatePending, sameSlot)
		if !errors.Is(err, ErrPromptBoundaryOutOfSequence) {
			t.Fatalf("pending predecessor (sameSlot=%v): error = %v, want ErrPromptBoundaryOutOfSequence", sameSlot, err)
		}
	}

	// A refused predecessor only admits a same-slot repair retry, never a
	// different boundary.
	if err := ValidatePromptBoundarySequenceEntry(true, PromptBoundaryDecisionStateRefused, true); err != nil {
		t.Fatalf("refused predecessor, same-slot repair retry: %v", err)
	}
	err := ValidatePromptBoundarySequenceEntry(true, PromptBoundaryDecisionStateRefused, false)
	if !errors.Is(err, ErrPromptBoundaryOutOfSequence) {
		t.Fatalf("refused predecessor, different slot: error = %v, want ErrPromptBoundaryOutOfSequence", err)
	}

	// A passed predecessor only admits a genuinely different boundary, never
	// a pointless retry of a slot that already survived review.
	if err := ValidatePromptBoundarySequenceEntry(true, PromptBoundaryDecisionStatePassed, false); err != nil {
		t.Fatalf("passed predecessor, different slot: %v", err)
	}
	err = ValidatePromptBoundarySequenceEntry(true, PromptBoundaryDecisionStatePassed, true)
	if !errors.Is(err, ErrPromptBoundaryOutOfSequence) {
		t.Fatalf("passed predecessor, same slot: error = %v, want ErrPromptBoundaryOutOfSequence", err)
	}
}

func TestPIPE139cl_ValidatePromptBoundarySequenceEntryRejectsUnknownPredecessorDecision(t *testing.T) {
	err := ValidatePromptBoundarySequenceEntry(true, PromptBoundaryDecisionState("bogus"), false)
	if !errors.Is(err, ErrInvalidPromptBoundary) {
		t.Fatalf("unknown predecessor decision error = %v, want ErrInvalidPromptBoundary", err)
	}
}

func TestPIPE139cm_ReviewAxisClosedVocabularyAndMechanicalSplit(t *testing.T) {
	axes := AllPromptBoundaryReviewAxes()
	if len(axes) != 8 {
		t.Fatalf("declared axis count = %d, want 8", len(axes))
	}
	mechanical := 0
	for _, axis := range axes {
		if !axis.IsValid() {
			t.Fatalf("declared axis %q reports invalid", axis)
		}
		if axis.MechanicallyCheckable() {
			mechanical++
		}
	}
	if mechanical != 5 {
		t.Fatalf("mechanically checkable axis count = %d, want 5 (the five named in the delegation)", mechanical)
	}
	if PromptBoundaryReviewAxis("bogus-axis").IsValid() {
		t.Fatal("undeclared axis reports valid")
	}
}

// TestPIPE139cm_ObligationAxesCoverExactlyTheJudgementAxes proves the three
// axes that "genuinely need judgement" are recorded as obligations, never
// faked as a mechanical pass/refuse.
func TestPIPE139cm_ObligationAxesCoverExactlyTheJudgementAxes(t *testing.T) {
	obligations := ObligationFindingsForJudgementAxes()
	if len(obligations) != 3 {
		t.Fatalf("obligation count = %d, want 3", len(obligations))
	}
	wantAxes := map[PromptBoundaryReviewAxis]bool{
		PromptBoundaryReviewAxisImpossibleVerificationDemands: true,
		PromptBoundaryReviewAxisRoutingModelFloor:             true,
		PromptBoundaryReviewAxisMonotonicFrontierReduction:    true,
	}
	for _, finding := range obligations {
		if finding.Axis.MechanicallyCheckable() {
			t.Fatalf("obligation recorded for mechanically checkable axis %s", finding.Axis)
		}
		if !wantAxes[finding.Axis] {
			t.Fatalf("unexpected obligation axis %s", finding.Axis)
		}
		delete(wantAxes, finding.Axis)
		if err := ValidatePromptBoundaryReviewFinding(finding); err != nil {
			t.Fatalf("obligation finding for %s is invalid: %v", finding.Axis, err)
		}
	}
	if len(wantAxes) != 0 {
		t.Fatalf("missing obligations for %v", wantAxes)
	}
}

func TestPIPE139cm_ValidatePromptBoundaryReviewFindingRefusesFakedChecks(t *testing.T) {
	// A mechanically checkable axis may never be left as an unexamined
	// obligation -- that would be exactly the "faking a check" the
	// delegation explicitly forbids.
	err := ValidatePromptBoundaryReviewFinding(PromptBoundaryReviewFinding{
		Axis: PromptBoundaryReviewAxisTaskCompleteness, Outcome: PromptBoundaryReviewOutcomeObligationRecorded,
		Rationale: "skipped",
	})
	if !errors.Is(err, ErrPromptBoundaryReviewFinding) {
		t.Fatalf("mechanical axis as obligation error = %v, want ErrPromptBoundaryReviewFinding", err)
	}
	// A judgement axis may never be silently marked Passed/Refused -- this
	// artifact has no model or human in the loop to have decided that.
	err = ValidatePromptBoundaryReviewFinding(PromptBoundaryReviewFinding{
		Axis: PromptBoundaryReviewAxisRoutingModelFloor, Outcome: PromptBoundaryReviewOutcomePassed,
		Rationale: "looks fine",
	})
	if !errors.Is(err, ErrPromptBoundaryReviewFinding) {
		t.Fatalf("judgement axis faked as passed error = %v, want ErrPromptBoundaryReviewFinding", err)
	}
	err = ValidatePromptBoundaryReviewFinding(PromptBoundaryReviewFinding{
		Axis: PromptBoundaryReviewAxisTaskCompleteness, Outcome: PromptBoundaryReviewOutcomePassed, Rationale: "",
	})
	if !errors.Is(err, ErrPromptBoundaryReviewFinding) {
		t.Fatalf("empty rationale error = %v, want ErrPromptBoundaryReviewFinding", err)
	}
}

func referenceEnvelope() PromptBoundaryEnvelope {
	return PromptBoundaryEnvelope{
		TaskGoalRedacted:          "implement the widget",
		RepositoryContextRedacted: "package widget ...",
		ClaimsRepositoryContext:   true,
	}
}

func referenceSchema() PromptBoundarySchema {
	return PromptBoundarySchema{
		ToolNames:           []string{"apply_patch", "run_test"},
		ReplyRequiredFields: []string{"summary", "patch"},
	}
}

func TestPIPE139cm_MechanicalAxes_PassingFixture(t *testing.T) {
	reply := `{"summary":"done","patch":"diff --git a/x b/x"}`
	findings := EvaluatePromptBoundaryMechanicalAxes(
		PromptBoundaryKindInitialImplementation, referenceEnvelope(), referenceSchema(), reply,
	)
	if len(findings) != 5 {
		t.Fatalf("mechanical finding count = %d, want 5", len(findings))
	}
	for _, finding := range findings {
		if err := ValidatePromptBoundaryReviewFinding(finding); err != nil {
			t.Fatalf("axis %s: invalid finding: %v", finding.Axis, err)
		}
		if finding.Outcome != PromptBoundaryReviewOutcomePassed {
			t.Fatalf("axis %s outcome = %s, want passed on the reference fixture", finding.Axis, finding.Outcome)
		}
	}
}

func TestPIPE139cm_MechanicalAxes_FailingFixtures(t *testing.T) {
	t.Run("task completeness", func(t *testing.T) {
		envelope := referenceEnvelope()
		envelope.TaskGoalRedacted = "   "
		finding := evaluateTaskCompleteness(envelope)
		if finding.Outcome != PromptBoundaryReviewOutcomeRefused {
			t.Fatalf("outcome = %s, want refused", finding.Outcome)
		}
	})
	t.Run("usable repository context", func(t *testing.T) {
		envelope := referenceEnvelope()
		envelope.RepositoryContextRedacted = ""
		finding := evaluateUsableRepositoryContext(envelope)
		if finding.Outcome != PromptBoundaryReviewOutcomeRefused {
			t.Fatalf("outcome = %s, want refused", finding.Outcome)
		}
	})
	t.Run("plan tool compatibility, planning boundary with tools", func(t *testing.T) {
		finding := evaluatePlanToolCompatibility(PromptBoundaryKindStructuredPlanning, referenceSchema())
		if finding.Outcome != PromptBoundaryReviewOutcomeRefused {
			t.Fatalf("outcome = %s, want refused", finding.Outcome)
		}
	})
	t.Run("plan tool compatibility, implementation boundary with no tools", func(t *testing.T) {
		finding := evaluatePlanToolCompatibility(PromptBoundaryKindInitialImplementation, PromptBoundarySchema{})
		if finding.Outcome != PromptBoundaryReviewOutcomeRefused {
			t.Fatalf("outcome = %s, want refused", finding.Outcome)
		}
	})
	t.Run("patch test affordances missing test tool", func(t *testing.T) {
		schema := PromptBoundarySchema{ToolNames: []string{"apply_patch"}}
		finding := evaluatePatchTestAffordances(PromptBoundaryKindInitialImplementation, schema)
		if finding.Outcome != PromptBoundaryReviewOutcomeRefused {
			t.Fatalf("outcome = %s, want refused", finding.Outcome)
		}
	})
	t.Run("contradictory instructions, reply omits required field", func(t *testing.T) {
		finding := evaluateContradictoryInstructions(referenceSchema(), `{"summary":"done"}`)
		if finding.Outcome != PromptBoundaryReviewOutcomeRefused {
			t.Fatalf("outcome = %s, want refused", finding.Outcome)
		}
	})
	t.Run("contradictory instructions, reply is not JSON", func(t *testing.T) {
		finding := evaluateContradictoryInstructions(referenceSchema(), `not json`)
		if finding.Outcome != PromptBoundaryReviewOutcomeRefused {
			t.Fatalf("outcome = %s, want refused", finding.Outcome)
		}
	})
}

func TestPIPE139cl_ValidatePromptBoundaryBindingSchemaReplyAgreement(t *testing.T) {
	schema := referenceSchema()
	if err := ValidatePromptBoundaryBinding(schema, `{"summary":"x","patch":"y"}`); err != nil {
		t.Fatalf("agreeing reply refused: %v", err)
	}
	err := ValidatePromptBoundaryBinding(schema, `{"summary":"x"}`)
	if !errors.Is(err, ErrPromptBoundaryBindingMismatch) {
		t.Fatalf("missing-field reply error = %v, want ErrPromptBoundaryBindingMismatch", err)
	}
	err = ValidatePromptBoundaryBinding(schema, `["not", "an", "object"]`)
	if !errors.Is(err, ErrPromptBoundaryBindingMismatch) {
		t.Fatalf("non-object reply error = %v, want ErrPromptBoundaryBindingMismatch", err)
	}
}

// TestPIPE139cm_DerivePromptBoundaryDecision_PartialVsDecided proves the
// distinction PIPE-139cl's "partial database report" language asks for: a
// boundary with some, but not all eight, axes reviewed is distinguishable
// from one that has actually been decided.
func TestPIPE139cm_DerivePromptBoundaryDecision_PartialVsDecided(t *testing.T) {
	mechanical := EvaluatePromptBoundaryMechanicalAxes(
		PromptBoundaryKindInitialImplementation, referenceEnvelope(), referenceSchema(),
		`{"summary":"done","patch":"diff --git a/x b/x"}`,
	)

	// Zero findings: unambiguously no decision yet, not "passed by default".
	if _, err := DerivePromptBoundaryDecision(nil); !errors.Is(err, ErrPromptBoundaryReviewIncomplete) {
		t.Fatalf("zero findings error = %v, want ErrPromptBoundaryReviewIncomplete", err)
	}

	// Partial: only the five mechanical axes recorded, no judgement
	// obligations yet -- still incomplete, not decided.
	if _, err := DerivePromptBoundaryDecision(mechanical); !errors.Is(err, ErrPromptBoundaryReviewIncomplete) {
		t.Fatalf("partial (5/8) findings error = %v, want ErrPromptBoundaryReviewIncomplete", err)
	}

	complete := append(append([]PromptBoundaryReviewFinding{}, mechanical...), ObligationFindingsForJudgementAxes()...)
	decision, err := DerivePromptBoundaryDecision(complete)
	if err != nil {
		t.Fatalf("complete findings: %v", err)
	}
	if decision != PromptBoundaryDecisionStatePassed {
		t.Fatalf("decision = %s, want passed", decision)
	}

	// One refusal anywhere in an otherwise complete set still refuses the
	// whole boundary.
	refused := append([]PromptBoundaryReviewFinding{}, complete...)
	refused[0] = PromptBoundaryReviewFinding{
		Axis: refused[0].Axis, Outcome: PromptBoundaryReviewOutcomeRefused, Rationale: "deliberately refused for the test",
	}
	decision, err = DerivePromptBoundaryDecision(refused)
	if err != nil {
		t.Fatalf("refused findings: %v", err)
	}
	if decision != PromptBoundaryDecisionStateRefused {
		t.Fatalf("decision = %s, want refused", decision)
	}

	// A duplicate axis is refused as malformed, not silently deduplicated.
	duplicate := append([]PromptBoundaryReviewFinding{}, complete...)
	duplicate = append(duplicate, complete[0])
	if _, err := DerivePromptBoundaryDecision(duplicate); !errors.Is(err, ErrPromptBoundaryReviewFinding) {
		t.Fatalf("duplicate axis error = %v, want ErrPromptBoundaryReviewFinding", err)
	}
}
