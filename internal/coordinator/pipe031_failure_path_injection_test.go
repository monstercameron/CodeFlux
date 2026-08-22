package coordinator

import (
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/storage"
)

// TestPIPE031_EvaluateFailurePathInjection covers the decision function in
// isolation, against hand-built reports, so the verdict logic and the
// evidence-gathering that assembles a real report fail different tests.
//
// Proven to discriminate: EvaluateFailurePathInjection did not exist before
// this ticket, so every assertion below is proof by a function that could
// not previously have been called (SHARED2 §5).
func TestPIPE031_EvaluateFailurePathInjection(t *testing.T) {
	t.Run("a program declaring zero failure paths reports honestly", func(t *testing.T) {
		outcome := EvaluateFailurePathInjection(FailurePathInjectionReport{})
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("zero declared paths = %+v, want Skipped and not Held", outcome)
		}
	})

	t.Run("every declared failure path forced and matching its obligation holds", func(t *testing.T) {
		report := FailurePathInjectionReport{Outcomes: []FailurePathOutcome{
			{
				Obligation:     FailurePathObligation{AtomName: "Divide", CaseID: "returned_error"},
				Forceable:      true,
				Forced:         true,
				ObligationHeld: true,
			},
			{
				Obligation:     FailurePathObligation{AtomName: "Connect", CaseID: "returned_error"},
				Forceable:      true,
				Forced:         true,
				ObligationHeld: true,
			},
		}}
		outcome := EvaluateFailurePathInjection(report)
		if !outcome.Held || outcome.Skipped {
			t.Fatalf("every path forced and matched = %+v, want Held", outcome)
		}
		if !strings.Contains(outcome.Detail, "2 of 2") {
			t.Errorf("detail does not count the forced paths: %q", outcome.Detail)
		}
	})

	t.Run("a path that cannot be forced is reported as such rather than silently passing", func(t *testing.T) {
		report := FailurePathInjectionReport{Outcomes: []FailurePathOutcome{
			{
				Obligation:      FailurePathObligation{AtomName: "Withdraw", CaseID: "returned_error"},
				Forceable:       false,
				ForceableDetail: "the declaring function no longer exists in the produced source",
			},
		}}
		outcome := EvaluateFailurePathInjection(report)
		if outcome.Held {
			t.Fatal("an unforceable path was counted as satisfied")
		}
		if outcome.Cause != "failure-path-cannot-be-forced" {
			t.Errorf("cause = %q, want failure-path-cannot-be-forced", outcome.Cause)
		}
		if !strings.Contains(outcome.Detail, "Withdraw") ||
			!strings.Contains(outcome.Detail, "no longer exists") {
			t.Errorf("detail does not name the unforceable path and why: %q", outcome.Detail)
		}
	})

	t.Run("a declared path never forced by any test fails, distinct from cannot-be-forced", func(t *testing.T) {
		report := FailurePathInjectionReport{Outcomes: []FailurePathOutcome{
			{
				Obligation: FailurePathObligation{AtomName: "Parse", CaseID: "returned_error"},
				Forceable:  true,
				Forced:     false,
			},
		}}
		outcome := EvaluateFailurePathInjection(report)
		if outcome.Held {
			t.Fatal("a path no test forces was counted as satisfied")
		}
		if outcome.Cause != "failure-path-never-forced" {
			t.Errorf("cause = %q, want failure-path-never-forced", outcome.Cause)
		}
		if !strings.Contains(outcome.Detail, "Parse") {
			t.Errorf("detail does not name the unforced path: %q", outcome.Detail)
		}
	})

	t.Run("a path whose behaviour contradicts its obligation fails and names both", func(t *testing.T) {
		report := FailurePathInjectionReport{Outcomes: []FailurePathOutcome{
			{
				Obligation: FailurePathObligation{
					AtomName: "Connect", CaseID: "returned_error", Representation: "ErrQuotaExceeded",
				},
				Forceable:        true,
				Forced:           true,
				ObligationHeld:   false,
				ObligationDetail: "forced, but the observed test never establishes the declared representation (ErrQuotaExceeded)",
			},
		}}
		outcome := EvaluateFailurePathInjection(report)
		if outcome.Held {
			t.Fatal("a path whose observed behaviour contradicts its declaration was counted as satisfied")
		}
		if outcome.Cause != "failure-path-obligation-violated" {
			t.Errorf("cause = %q, want failure-path-obligation-violated", outcome.Cause)
		}
		// Names both the path (Connect) and how the observed behaviour
		// diverges from what was declared (the missing representation).
		if !strings.Contains(outcome.Detail, "Connect") ||
			!strings.Contains(outcome.Detail, "ErrQuotaExceeded") {
			t.Errorf("detail does not name both the path and the divergence: %q", outcome.Detail)
		}
	})
}

// TestPIPE031_FailureForcingIsDetectedFromProducedTests exercises the actual
// forcing mechanism, buildFailurePathInjectionReport, against a real
// produced worktree: one atom whose test genuinely forces its declared
// failure and matches a generic obligation, one exercised only on its happy
// path, one whose declaring function no longer exists, one no test calls at
// all, and one that is forced but whose forcing test never establishes the
// sentinel its declaration names.
//
// Proven to discriminate: buildFailurePathInjectionReport is a function this
// ticket adds; a test naming it is valid proof it exists and returns the
// classification below rather than a placeholder (SHARED2 §5).
func TestPIPE031_FailureForcingIsDetectedFromProducedTests(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/failurepaths\n\ngo 1.26.0\n",
		"lib.go": `package lib

import "errors"

var ErrQuotaExceeded = errors.New("quota exceeded")

func Divide(a, b int) (int, error) {
	if b == 0 {
		return 0, errors.New("division by zero")
	}
	return a / b, nil
}

func Parse(input string) (int, error) {
	if input == "" {
		return 0, errors.New("empty input")
	}
	return len(input), nil
}

func Connect(quota int) error {
	if quota <= 0 {
		return ErrQuotaExceeded
	}
	return nil
}

func Untouched(value int) error {
	if value < 0 {
		return errors.New("negative")
	}
	return nil
}
`,
		"lib_test.go": `package lib

import "testing"

func TestDivide(t *testing.T) {
	if _, err := Divide(10, 2); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// This is the shape that FORCES the declared failure path: the branch
	// only fails the test when Divide actually returned a non-nil error.
	if _, err := Divide(10, 0); err == nil {
		t.Fatal("expected division by zero to fail")
	}
}

func TestParse(t *testing.T) {
	// Happy path only. Nothing here requires Parse to ever fail, so its
	// declared failure path is never forced.
	if _, err := Parse("hello"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestConnect(t *testing.T) {
	if err := Connect(1); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Forces SOME error, but never names the declared sentinel
	// ErrQuotaExceeded -- an injected failure that produces a
	// wrong-but-non-empty error message has not satisfied its obligation.
	if err := Connect(0); err == nil {
		t.Fatal("expected quota exceeded to fail")
	}
}
`,
	})

	obligations := []FailurePathObligation{
		{AtomName: "Divide", CaseID: "returned_error", Representation: "non-nil Go error"},
		{AtomName: "Parse", CaseID: "returned_error", Representation: "non-nil Go error"},
		{AtomName: "Connect", CaseID: "returned_error", Representation: "ErrQuotaExceeded"},
		{AtomName: "Untouched", CaseID: "returned_error", Representation: "non-nil Go error"},
		{AtomName: "Withdraw", CaseID: "returned_error", Representation: "non-nil Go error"},
	}

	report, err := buildFailurePathInjectionReport(worktree, obligations)
	if err != nil {
		t.Fatalf("buildFailurePathInjectionReport: %v", err)
	}
	if len(report.Outcomes) != len(obligations) {
		t.Fatalf("got %d outcome(s), want %d: %+v", len(report.Outcomes), len(obligations), report.Outcomes)
	}

	byAtom := map[string]FailurePathOutcome{}
	for _, outcome := range report.Outcomes {
		byAtom[outcome.Obligation.AtomName] = outcome
	}

	if divide := byAtom["Divide"]; !divide.Forceable || !divide.Forced || !divide.ObligationHeld {
		t.Errorf("Divide = %+v, want forced and obligation held", divide)
	}
	if parse := byAtom["Parse"]; !parse.Forceable || parse.Forced {
		t.Errorf("Parse = %+v, want forceable but never forced", parse)
	}
	if connect := byAtom["Connect"]; !connect.Forceable || !connect.Forced || connect.ObligationHeld {
		t.Errorf("Connect = %+v, want forced but obligation NOT held (wrong representation)", connect)
	} else if !strings.Contains(connect.ObligationDetail, "ErrQuotaExceeded") {
		t.Errorf("Connect's obligation detail does not name the missing representation: %q",
			connect.ObligationDetail)
	}
	if untouched := byAtom["Untouched"]; untouched.Forceable {
		t.Errorf("Untouched = %+v, want not forceable (no produced test calls it)", untouched)
	} else if !strings.Contains(untouched.ForceableDetail, "Untouched") {
		t.Errorf("Untouched's detail does not name it: %q", untouched.ForceableDetail)
	}
	if withdraw := byAtom["Withdraw"]; withdraw.Forceable {
		t.Errorf("Withdraw = %+v, want not forceable (declaring function does not exist)", withdraw)
	} else if !strings.Contains(withdraw.ForceableDetail, "no longer exists") {
		t.Errorf("Withdraw's detail does not name the stale declaration: %q", withdraw.ForceableDetail)
	}

	// The end-to-end decision over this exact report fails, and for the
	// reason a reader should see first: an obligation violated, not merely
	// an unforced or unforceable path.
	outcome := EvaluateFailurePathInjection(report)
	if outcome.Held {
		t.Fatal("a report mixing cannot-be-forced, never-forced, and obligation-violated paths held")
	}
	if outcome.Cause != "failure-path-obligation-violated" {
		t.Errorf("cause = %q, want failure-path-obligation-violated", outcome.Cause)
	}
}

// TestPIPE031_DeclaredFailurePathsAreReadFromTheSemanticContractRegistry
// proves declaredFailurePaths is a real read against real SQLite -- the
// atom_semantic_contracts rows atom registration (PIPE-048/PIPE-049)
// already writes through RecordAtomSemanticContract -- not a map fake, and
// that a project with no registered atom declares no failure path.
func TestPIPE031_DeclaredFailurePathsAreReadFromTheSemanticContractRegistry(t *testing.T) {
	ctx := t.Context()
	fixture := newProjectApplicationFixture(t, 0)

	scope, err := fixture.repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "failure-paths"),
		strings.Repeat("a", 40), "failure-paths")
	if err != nil {
		t.Fatal(err)
	}

	atomID := collapseTestAtomID(t)
	revision := seededProjectAtomRevision(t, atomID, 1, "first")
	persisted, err := fixture.repositories.CreateAtomDocumentationRevision(ctx,
		storage.CreateAtomDocumentationRevision{ProjectID: scope.ProjectID, Revision: revision})
	if err != nil {
		t.Fatal(err)
	}

	artifact, err := fixture.repositories.RecordProducedArtifact(ctx, storage.RecordArtifact{
		ProjectID: scope.ProjectID, Type: "generated-source", Path: "inventory.go",
		Content:      []byte(projectAtomFixtureSource),
		MediaType:    "text/x-go",
		StorageClass: storage.ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}

	implementation, err := fixture.repositories.RecordAtomImplementation(ctx, storage.RecordAtomImplementation{
		ProjectID: scope.ProjectID, DocumentationRevisionID: persisted.RevisionID,
		SourceArtifactID: artifact.ID, DeclarationName: "HoldStock", Language: "go",
		Implementation: "func HoldStock(session string, count int, available int) error { return nil }",
	})
	if err != nil {
		t.Fatal(err)
	}

	facts := semanticFactsForFunction(
		producedFunction{Name: "HoldStock", ReturnsError: true}, atomdoc.Document{})
	if _, err := fixture.repositories.RecordAtomSemanticContract(ctx, storage.RecordAtomSemanticContract{
		DocumentationRevisionID: persisted.RevisionID, ProjectID: scope.ProjectID,
		SourceArtifactID: artifact.ID, ImplementationHash: implementation.ImplementationHash,
		Facts: facts,
	}); err != nil {
		t.Fatal(err)
	}

	obligations, err := declaredFailurePaths(ctx, fixture.repositories, scope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if len(obligations) != 1 {
		t.Fatalf("declaredFailurePaths returned %d obligation(s), want 1: %+v",
			len(obligations), obligations)
	}
	if obligations[0].AtomName != "HoldStock" || obligations[0].CaseID != "returned_error" ||
		obligations[0].Representation != "non-nil Go error" {
		t.Fatalf("obligation = %+v, want HoldStock/returned_error/\"non-nil Go error\"", obligations[0])
	}

	otherScope, err := fixture.repositories.EnsureLocalBootstrap(
		ctx, filepath.Join(t.TempDir(), "empty"), strings.Repeat("b", 40), "empty")
	if err != nil {
		t.Fatal(err)
	}
	empty, err := declaredFailurePaths(ctx, fixture.repositories, otherScope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("a project with no registered atom declared %d failure path(s): %+v", len(empty), empty)
	}
}
