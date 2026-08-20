package transport

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-040 / MEM-017. The renderer is the surface every memory reaches a run
// through, and `agent_execution.go:1146-1166` records what a bad label cost:
// six attempts on rung 2, with correct content, because the item was named
// after what it used to be. These tests hold the grammar and, more importantly,
// the two properties the rest of the design leans on -- the renderer is PURE,
// and an unrenderable memory is detectable.

func mustRepositoryID(t *testing.T) domain.RepositoryID {
	t.Helper()
	id, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func binding() domain.RevisionBinding {
	return domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"}
}

// TestRenderMemoryItem_LeadsWithAnImperative is the whole point. A memory that
// reads as data gets transformed; one that reads as an instruction gets
// followed.
func TestRenderMemoryItem_LeadsWithAnImperative(t *testing.T) {
	repositoryID := mustRepositoryID(t)
	content, err := domain.NewReviewedCommandMemoryContent(domain.ReviewedCommandContent{
		Repository: repositoryID, Purpose: domain.CommandPurposeTest,
		Argv: []string{"go", "test", "./..."}, WorkingDirectory: ".", Binding: binding(),
	})
	if err != nil {
		t.Fatal(err)
	}

	item := RenderMemoryItem("cand_7f3a", 3, domain.MemoryArtifactKindReviewedCommand, content)
	if !strings.HasPrefix(item.Lead, "Use ") {
		t.Fatalf("Lead = %q, want an imperative opening", item.Lead)
	}
	if !strings.Contains(item.Lead, "go test ./...") {
		t.Fatalf("Lead = %q, want the command it names", item.Lead)
	}
	if item.Header != "[cand_7f3a ev:3]" {
		t.Fatalf("Header = %q, want the machine anchor", item.Header)
	}
	// No JSON reaches a prompt. This is the defect MEM-040 closes.
	rendered := item.String()
	for _, marker := range []string{"{", "}", `":`, "null"} {
		if strings.Contains(rendered, marker) {
			t.Fatalf("rendered output contains JSON punctuation %q:\n%s", marker, rendered)
		}
	}
}

// TestRenderMemoryItem_ConstraintsLeadWithMust: a convention is an invariant,
// and violating one is a defect rather than a missed optimisation. "Use" would
// understate it.
func TestRenderMemoryItem_ConstraintsLeadWithMust(t *testing.T) {
	repositoryID := mustRepositoryID(t)
	content, err := domain.NewRepositoryConventionMemoryContent(domain.RepositoryConventionContent{
		Repository: repositoryID, Scope: "migrations",
		Statement: "every migration carries a project-boundary trigger",
		Binding:   binding(),
	})
	if err != nil {
		t.Fatal(err)
	}
	item := RenderMemoryItem("cand_55de", 11, domain.MemoryArtifactKindRepositoryConvention, content)
	if !strings.Contains(strings.ToLower(item.Lead), "must") {
		t.Fatalf("Lead = %q, want an invariant framing", item.Lead)
	}
}

// TestRenderMemoryItem_DoesNotDoubleAnExistingModal: a statement that already
// reads as an invariant must not become "Must hold: every migration must...".
func TestRenderMemoryItem_DoesNotDoubleAnExistingModal(t *testing.T) {
	repositoryID := mustRepositoryID(t)
	for _, statement := range []string{
		"Every migration must carry a boundary trigger",
		"Never edit files with PowerShell Get-Content",
		"Always run the boundary trigger test",
		"must not delete the tombstone",
	} {
		content, err := domain.NewRepositoryConventionMemoryContent(domain.RepositoryConventionContent{
			Repository: repositoryID, Scope: "migrations", Statement: statement, Binding: binding(),
		})
		if err != nil {
			t.Fatal(err)
		}
		item := RenderMemoryItem("cand", 1, domain.MemoryArtifactKindRepositoryConvention, content)
		if strings.Contains(item.Lead, "Must hold:") {
			t.Fatalf("statement %q was given a redundant modal: %q", statement, item.Lead)
		}
	}
}

// TestRenderMemoryItem_LongKindKeepsTheSentenceAndOffloadsTheRest is the hard
// case: an execution recipe carries two arrays and a validation profile, none
// of which belong in one sentence.
func TestRenderMemoryItem_LongKindKeepsTheSentenceAndOffloadsTheRest(t *testing.T) {
	repositoryID := mustRepositoryID(t)
	content, err := domain.NewExecutionRecipeMemoryContent(domain.ExecutionRecipeContent{
		Repository:                repositoryID,
		ApplicabilityStatement:    "Go packages under internal/storage that add a table",
		PlanSummary:               "add the migration, repository method, and boundary trigger together",
		RequiredCommands:          []string{"go build ./...", "go test ./internal/storage/..."},
		ExpectedFailureSignals:    []string{"no such table", "FOREIGN KEY constraint failed"},
		RequiredValidationProfile: "default",
		ObservedPerformance: domain.ForecastRange{
			LatencyKnown: true, LatencyP50Millis: 210_000, LatencyP90Millis: 540_000,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	item := RenderMemoryItem("cand_4c02", 7, domain.MemoryArtifactKindExecutionRecipe, content)
	if !strings.HasPrefix(item.Lead, "Use this recipe for") {
		t.Fatalf("Lead = %q", item.Lead)
	}
	if len(item.Continuation) == 0 {
		t.Fatal("the arrays and profile must fall to continuation lines")
	}
	rendered := item.String()
	// Arrays render as one joined line, never nested bullets: nesting is where
	// a template stops being a template and becomes a layout engine.
	if strings.Contains(rendered, "\n    -") || strings.Contains(rendered, "\n  -") {
		t.Fatalf("continuation nested instead of joining:\n%s", rendered)
	}
	if !strings.Contains(rendered, "go build ./...; go test ./internal/storage/...") {
		t.Fatalf("required commands were not joined on one line:\n%s", rendered)
	}
}

// TestRenderMemoryItem_HypothesisCarriesItsHedge: an observation carries
// evidence strength none by construction, and a reader must be able to see
// that without looking it up.
func TestRenderMemoryItem_HypothesisCarriesItsHedge(t *testing.T) {
	repositoryID := mustRepositoryID(t)
	content, err := domain.NewObservationHypothesisMemoryContent(mustHypothesis(t, repositoryID))
	if err != nil {
		t.Fatal(err)
	}
	item := RenderMemoryItem("cand_h", 0, domain.MemoryArtifactKindObservationHypothesis, content)
	rendered := strings.ToLower(item.String())
	if !strings.Contains(rendered, "observation only") {
		t.Fatalf("an unproven claim rendered without its hedge:\n%s", item.String())
	}
}

// TestRenderMemoryItem_IsPure is the property the experiment machinery depends
// on. If the surface form varied, identical content would produce different
// bytes across runs and the artifact-set hash would stop identifying anything.
func TestRenderMemoryItem_IsPure(t *testing.T) {
	repositoryID := mustRepositoryID(t)
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "the suite runs from the repository root", Binding: binding(),
	})
	if err != nil {
		t.Fatal(err)
	}
	first := RenderMemoryItem("cand", 4, domain.MemoryArtifactKindRepositoryFact, content).String()
	for range 20 {
		if again := RenderMemoryItem("cand", 4, domain.MemoryArtifactKindRepositoryFact, content).String(); again != first {
			t.Fatalf("the renderer is not pure:\n first = %q\n again = %q", first, again)
		}
	}
}

// TestRenderMemoryItem_EmptyLeadMarksAMalformedMemory is quality gate Q3
// (docs/memory-subsystem.md §4.11b): if the renderer cannot produce an
// imperative from the stored fields, the fields do not describe an actionable
// claim, and the caller drops the item rather than showing it.
func TestRenderMemoryItem_EmptyLeadMarksAMalformedMemory(t *testing.T) {
	// A content union with no payload populated cannot describe anything.
	item := RenderMemoryItem("cand", 1, domain.MemoryArtifactKindRepositoryFact,
		domain.MemoryArtifactContent{Kind: domain.MemoryArtifactKindRepositoryFact})
	if item.Lead != "" {
		t.Fatalf("Lead = %q, want empty for an unrenderable memory", item.Lead)
	}
}

// TestMemoryPolarityForKind_MatchesTheBackfillMapping: the derived polarity has
// to agree with the column MEM-044 will add, or the renderer and the schema
// will disagree the day the column lands.
func TestMemoryPolarityForKind_MatchesTheBackfillMapping(t *testing.T) {
	for kind, want := range map[domain.MemoryArtifactKind]MemoryPolarity{
		domain.MemoryArtifactKindRepositoryFact:          MemoryPolarityPositive,
		domain.MemoryArtifactKindReviewedCommand:         MemoryPolarityPositive,
		domain.MemoryArtifactKindFileToTestMapping:       MemoryPolarityPositive,
		domain.MemoryArtifactKindExecutionRecipe:         MemoryPolarityPositive,
		domain.MemoryArtifactKindRepositoryConvention:    MemoryPolarityConstraint,
		domain.MemoryArtifactKindAcceptedRegressionCase:  MemoryPolarityConstraint,
		domain.MemoryArtifactKindExecutableAtomReference: MemoryPolarityDescriptive,
		domain.MemoryArtifactKindObservationHypothesis:   MemoryPolarityDescriptive,
	} {
		if got := MemoryPolarityForKind(kind); got != want {
			t.Fatalf("MemoryPolarityForKind(%q) = %q, want %q", kind, got, want)
		}
	}
	// accepted-regression-case is a CONSTRAINT and not a negative: it asserts
	// that an input must produce an outcome. Marking it negative would trip the
	// negative level ceiling on the artifact the negative lifecycle produces.
	if MemoryPolarityForKind(domain.MemoryArtifactKindAcceptedRegressionCase) != MemoryPolarityConstraint {
		t.Fatal("accepted-regression-case must be a constraint")
	}
}

// TestRenderMemoryItem_HeaderSurvivesEverything: the header is the citation
// anchor quoted by the influence report and by every traversal address, so it
// must be present even when the claim is empty.
func TestRenderMemoryItem_HeaderSurvivesEverything(t *testing.T) {
	item := RenderMemoryItem("cand_anchor", 0, domain.MemoryArtifactKindRepositoryFact,
		domain.MemoryArtifactContent{})
	if !strings.Contains(item.String(), "cand_anchor") {
		t.Fatalf("the citation anchor was lost: %q", item.String())
	}
}

func mustHypothesis(t *testing.T, repositoryID domain.RepositoryID) domain.ObservationHypothesisContent {
	t.Helper()
	content, err := domain.NewObservationHypothesisContent(repositoryID,
		"a plausible but unproven shortcut")
	if err != nil {
		t.Fatal(err)
	}
	return content
}
