package retrieval

import (
	"context"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// TestEXT006BudgetDefaultsTreatZeroAsUnsetNeverAsUnlimited is the invariant the
// whole type rests on.
//
// A budget field left at zero is overwhelmingly likely to be a caller that did
// not think about it, not a caller asking for no limit. Reading zero as
// "unlimited" would mean the default construction of the struct disables the
// bound this exists to impose, which is the failure mode dressed as a feature.
func TestEXT006BudgetDefaultsTreatZeroAsUnsetNeverAsUnlimited(t *testing.T) {
	t.Parallel()

	applied := RecallBudget{}.withDefaults()
	if applied.MaximumPresentedItems != MaximumPresentedItems {
		t.Errorf("presented items = %d, want the package bound %d",
			applied.MaximumPresentedItems, MaximumPresentedItems)
	}
	if applied.MaximumCharacters <= 0 ||
		applied.MaximumCharactersPerItem <= 0 ||
		applied.MaximumDuration <= 0 {
		t.Fatalf("a zero budget produced an unbounded one: %+v", applied)
	}
	if applied.MaximumCharactersPerItem > applied.MaximumCharacters {
		t.Errorf("per-item bound %d exceeds the total bound %d, so one item "+
			"could consume more than the whole allowance",
			applied.MaximumCharactersPerItem, applied.MaximumCharacters)
	}

	// An explicitly set field must survive, or the defaults would silently
	// override every caller that did think about it.
	explicit := RecallBudget{
		MaximumPresentedItems: 3, MaximumCharacters: 40,
		MaximumCharactersPerItem: 10, MaximumDuration: time.Second,
	}.withDefaults()
	if explicit.MaximumPresentedItems != 3 || explicit.MaximumCharacters != 40 ||
		explicit.MaximumCharactersPerItem != 10 || explicit.MaximumDuration != time.Second {
		t.Fatalf("explicit budget was overwritten by defaults: %+v", explicit)
	}
}

// TestEXT006TruncationIsMarkedAndNeverSplitsARune covers the two ways silent
// truncation causes damage.
//
// Unmarked, a shortened string is indistinguishable from a short one, and a
// reader deciding whether a candidate matches cannot tell it is looking at part
// of the answer. Split mid-rune, the result is invalid UTF-8 that then travels
// into a prompt or a database column and fails somewhere unrelated.
func TestEXT006TruncationIsMarkedAndNeverSplitsARune(t *testing.T) {
	t.Parallel()

	budget := RecallBudget{MaximumCharactersPerItem: 8}.withDefaults()
	budget.MaximumCharactersPerItem = 8

	// Multi-byte runes placed so a naive byte cut lands inside one.
	text := map[storage.MemoryRetrievalCandidateSource]string{
		storage.RetrievalCandidateExactMatch:        strings.Repeat("é", 12),
		storage.RetrievalCandidateApplicabilityPass: "short",
	}
	truncated, cost := budget.truncateMatchedText(text)

	long := truncated[storage.RetrievalCandidateExactMatch]
	if !strings.HasSuffix(long, TruncationMarker) {
		t.Errorf("truncated text = %q, want the explicit marker %q", long, TruncationMarker)
	}
	if !isValidUTF8(long) {
		t.Errorf("truncated text is not valid UTF-8: %q", long)
	}
	if got := truncated[storage.RetrievalCandidateApplicabilityPass]; got != "short" {
		t.Errorf("text within the bound was altered: %q", got)
	}
	if cost <= 0 {
		t.Error("truncation reported no character cost, so the total budget " +
			"below could never be reached")
	}
}

// TestEXT006PresentationStopsAtTheItemBoundAndSaysSo proves the bound is
// reported rather than merely applied.
//
// The count bound existed before this ticket and was silent: a caller received
// twenty items with no way to tell whether that was all of the answer or as
// much of it as fitted. Those two justify different next moves.
func TestEXT006PresentationStopsAtTheItemBoundAndSaysSo(t *testing.T) {
	ctx := context.Background()
	repositories := newTestRepositories(t)
	service, err := NewService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	projectID, repositoryID := mustCreateProjectAndRepository(t, repositories)
	task := mustBuildTaskFingerprint(t, projectID, repositoryID, domain.AssuranceLevelRuntimeOnly)
	episodeID := mustCreateClosedEpisode(t, repositories, projectID, repositoryID, task)

	// Two eligible candidates, presented one at a time.
	for _, command := range []string{"go vet ./...", "go build ./..."} {
		artifactID, _ := mustCreateRepositoryFactArtifact(
			t, repositories, projectID, repositoryID, command)
		if err := repositories.RecordMemoryArtifactSupportingEpisode(
			ctx, artifactID, episodeID); err != nil {
			t.Fatal(err)
		}
	}

	result, err := service.RunPreWorkGate(ctx, PreWorkGateInput{
		QueryID: newTestQueryID(t, "ext006-items"), ProjectID: projectID,
		Boundary: domain.MemoryQueryProjectBoundary{Project: projectID},
		Task:     task,
		Budget:   RecallBudget{MaximumPresentedItems: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Eligible) != 1 {
		t.Fatalf("eligible = %d, want the budget's 1", len(result.Eligible))
	}
	if result.BudgetStop != RecallBudgetStopItems {
		t.Errorf("budget stop = %q, want %q", result.BudgetStop, RecallBudgetStopItems)
	}
	// Discovery is NOT bounded: Considered is evidence about what retrieval saw,
	// and a budget that quietly shrank it would corrupt the recall measurement
	// EXT-003 depends on.
	if result.Considered < 2 {
		t.Errorf("considered = %d, want every candidate still evaluated and "+
			"recorded regardless of what was presented", result.Considered)
	}
}

// TestEXT006TheDurationBoundStopsTheWholePassAndIsReported covers the one stop
// reason that also cuts evaluation short.
//
// Driven through the clock seam rather than by waiting, so the check is
// deterministic and costs nothing. A test that slept would be slow and would
// still flake on a loaded machine.
func TestEXT006TheDurationBoundStopsTheWholePassAndIsReported(t *testing.T) {
	ctx := context.Background()
	repositories := newTestRepositories(t)
	service, err := NewService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	projectID, repositoryID := mustCreateProjectAndRepository(t, repositories)
	task := mustBuildTaskFingerprint(t, projectID, repositoryID, domain.AssuranceLevelRuntimeOnly)
	artifactID, _ := mustCreateRepositoryFactArtifact(
		t, repositories, projectID, repositoryID, "go vet ./...")
	episodeID := mustCreateClosedEpisode(t, repositories, projectID, repositoryID, task)
	if err := repositories.RecordMemoryArtifactSupportingEpisode(
		ctx, artifactID, episodeID); err != nil {
		t.Fatal(err)
	}

	// The clock jumps past the deadline between construction and the first
	// iteration, which is exactly the shape of a pass that has run too long.
	start := time.Now()
	calls := 0
	service.clock = func() time.Time {
		calls++
		if calls == 1 {
			return start
		}
		return start.Add(time.Hour)
	}

	result, err := service.RunPreWorkGate(ctx, PreWorkGateInput{
		QueryID: newTestQueryID(t, "ext006-duration"), ProjectID: projectID,
		Boundary: domain.MemoryQueryProjectBoundary{Project: projectID},
		Task:     task,
		Budget:   RecallBudget{MaximumDuration: time.Second},
	})
	if err != nil {
		t.Fatalf("an exhausted duration budget must not be an error: %v", err)
	}
	if result.BudgetStop != RecallBudgetStopDuration {
		t.Fatalf("budget stop = %q, want %q", result.BudgetStop, RecallBudgetStopDuration)
	}
	if len(result.Eligible) != 0 {
		t.Errorf("eligible = %d, want nothing presented after the deadline passed",
			len(result.Eligible))
	}
	// Zero eligible items is a fallback, and the fallback must still be durably
	// recorded: a caller that plans from scratch because retrieval ran out of
	// time is exactly the case §31 wants on the record.
	if !result.FellBack {
		t.Error("a pass that presented nothing did not record a fallback")
	}
}

// isValidUTF8 reports whether every byte sequence in the string is a valid
// rune, without importing unicode/utf8 into the production file for one call.
func isValidUTF8(value string) bool {
	for _, r := range value {
		if r == '�' {
			return false
		}
	}
	return true
}
