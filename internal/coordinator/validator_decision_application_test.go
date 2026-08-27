package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// PIPE-147v. The decision's application is mostly a refusal, so the tests are
// mostly about what did NOT change -- and one behavioural assertion that the
// kept validator really still refuses, because a "keep" nobody exercised is
// indistinguishable from a "keep" that was quietly broken.

func TestPIPE147v_DemotionIsPermittedOnlyWhereItWasMeasured(t *testing.T) {
	for _, testCase := range []struct {
		phase, class string
		permitted    bool
		because      string
	}{
		{phase: "interface", class: "prose-shape", permitted: true},
		{phase: "interface", class: "structural-validity", permitted: false, because: "measured and kept"},
		{phase: "interface", class: "atomic-repair-target", permitted: false, because: "is not a validator"},
		{phase: "semantics", class: "relation-role-composition", permitted: false, because: "measured and kept"},
		{phase: "architecture", class: "all", permitted: false, because: "insufficient data is not permission"},
		{phase: "behavior", class: "all", permitted: false, because: "insufficient data is not permission"},
		{phase: "verification", class: "all", permitted: false, because: "insufficient data is not permission"},
		{phase: "execution", class: "all", permitted: false, because: "no recorded"},
	} {
		t.Run(testCase.phase+"/"+testCase.class, func(t *testing.T) {
			permitted, reason := validatorDemotionPermitted(testCase.phase, testCase.class)
			if permitted != testCase.permitted {
				t.Fatalf("permitted = %v, want %v (reason: %s)", permitted, testCase.permitted, reason)
			}
			if !permitted && !strings.Contains(reason, testCase.because) {
				t.Fatalf("refusal %q does not explain itself as %q", reason, testCase.because)
			}
		})
	}
}

// TestPIPE147v_AnUnrecordedClassDefaultsToRefusal. The dangerous default is the
// permissive one: a class nobody wrote a row for would otherwise be demotable
// on the strength of having been forgotten.
func TestPIPE147v_AnUnrecordedClassDefaultsToRefusal(t *testing.T) {
	for _, unknown := range []struct{ phase, class string }{
		{"interface", "some-new-class"},
		{"a-new-phase", "prose-shape"},
		{"", ""},
	} {
		permitted, reason := validatorDemotionPermitted(unknown.phase, unknown.class)
		if permitted {
			t.Fatalf("%s/%s was demotable without a recorded measurement", unknown.phase, unknown.class)
		}
		if !strings.Contains(reason, "measure it first") {
			t.Fatalf("the refusal does not say what to do about it: %q", reason)
		}
	}
}

// TestPIPE147v_NoRetainedSemanticsRejectionIsDemotable is the behavioural half.
//
// A "keep" that nothing exercises is indistinguishable from a keep that was
// quietly removed. This takes the actual semantics rejections the retained runs
// produced, classifies each one the way the application does, and asserts that
// none of them is reachable by the demotion machinery. If a later edit widened
// the demotion to semantics, these five real causes are what would slip
// through, and this is where it shows.
func TestPIPE147v_NoRetainedSemanticsRejectionIsDemotable(t *testing.T) {
	rejections, reports := readRetainedRejections(t)
	if reports == 0 {
		t.Skip("no retained run reports under .artifacts/ladder")
	}
	semantics := 0
	for _, rejection := range rejections {
		phase, class := classifyRetainedRejection(rejection.phase, rejection.cause)
		if phase != "semantics" {
			continue
		}
		semantics++
		if permitted, _ := validatorDemotionPermitted(phase, class); permitted {
			t.Fatalf("a retained semantics rejection is demotable under the recorded decision: %.120s",
				rejection.cause)
		}
		// And the demotion machinery itself must not claim it. The interface gate
		// policy is the only thing that can demote, and it has no semantics rows.
		if policy, matched := interfaceGateClassFor(rejection.cause); matched &&
			(policy.Class == interfaceGateAdvisoryAnnotate ||
				policy.Class == interfaceGateMechanicalCorrectable) {
			t.Fatalf("semantics rejection %.80s matched interface gate %q as %q; the interface "+
				"demotion has leaked into another phase", rejection.cause, policy.Name, policy.Class)
		}
	}
	if semantics == 0 {
		// Its own sentence says it: a window holding no semantics rejection
		// proves nothing, and proving nothing is a skip, not a failure. The
		// runs carrying the five recorded rejections have rotated out of
		// retention.
		t.Skip("no semantics rejection remains in the retained window, so this proves nothing; " +
			"the measurement recorded five")
	}
}

// TestPIPE147v_TheKeptSemanticsRuleStillExplainsItself. An unactionable refusal
// is the cost PIPE-147u was measuring in the first place: a model that cannot
// tell what would satisfy the rule burns turns guessing. Keeping the rule means
// keeping the part that makes it answerable.
func TestPIPE147v_TheKeptSemanticsRuleStillExplainsItself(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "planning"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(filepath.Join(root, "graph.go"))
	if err != nil {
		t.Fatalf("read the planning graph validator: %v", err)
	}
	body := string(source)
	if !strings.Contains(body, "does not satisfy the rule for kind") {
		t.Fatal("the semantics role-composition diagnostic is gone; the decision for semantics " +
			"was keep, and a silent removal is the one outcome PIPE-147v must not allow")
	}
	// It still states what the rule requires, not merely that it was violated.
	for _, required := range []string{"The rule is:", "subject_source_id must be a source with role"} {
		if !strings.Contains(body, required) {
			t.Fatalf("the semantics diagnostic no longer states the rule (%q missing)", required)
		}
	}
}

// TestPIPE147v_NoPhaseWasDemotedByThisApplication. The whole point: acting on
// the decision meant changing nothing outside interface, and that has to be
// visible as a result rather than as an absence.
func TestPIPE147v_NoPhaseWasDemotedByThisApplication(t *testing.T) {
	retained := retainedValidatorPhases()
	for _, phase := range []string{"semantics", "architecture", "behavior", "verification"} {
		reason, present := retained[phase]
		if !present {
			t.Fatalf("%s is not recorded as retained; PIPE-147v must state what it did "+
				"to every phase, including nothing", phase)
		}
		if strings.TrimSpace(reason) == "" {
			t.Fatalf("%s is retained with no reason", phase)
		}
	}
	summary := summarizeValidatorDecisionApplication()
	if len(summary) == 0 {
		t.Fatal("the application summarises to nothing at all")
	}
	joined := strings.Join(summary, "\n")
	if !strings.Contains(joined, "retained unchanged") {
		t.Fatalf("the summary does not report the retentions: %q", joined)
	}
	// Interface WAS demoted, in PIPE-147b and PIPE-147c. The summary has to
	// attribute that to those tickets rather than claim it here.
	if !strings.Contains(joined, "PIPE-147b") {
		t.Fatalf("the summary claims the interface demotion without attributing it: %q", joined)
	}
}
