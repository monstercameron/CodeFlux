package coordinator

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrieval"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-G14. Three claims, each held by its own test:
//
//  1. no json.Marshal output reaches any prompt path;
//  2. every presented item renders in the §4.20 grammar with its evidence
//     strength stated;
//  3. a rejected memory demonstrably ranks lower on the NEXT retrieval.
//
// The third is the one that cannot be shown by a unit test: ranking is a pure
// function and was already covered, but "the next retrieval sees the earlier
// run's verdict" is a property of the whole loop.

// TestMemoryG14_NoMarshalledJSONReachesAPromptPath reads the source, because
// this is a claim about what the code can do rather than about one execution.
//
// A behavioural test would only prove that today's fixture renders prose; a
// json.Marshal reintroduced beside it would pass. The prompt path is a small,
// named set of files, so the check is exact rather than heuristic.
func TestMemoryG14_NoMarshalledJSONReachesAPromptPath(t *testing.T) {
	// The files that build memory context items. Enumerated rather than
	// globbed: a new file added to this path should have to be named here,
	// which is the moment to ask whether it marshals anything.
	for _, path := range []string{
		"eligible_memory_preflight.go",
		"memory_ranking.go",
		"memory_context_assembly.go",
	} {
		fileSet := token.NewFileSet()
		parsed, err := parser.ParseFile(fileSet, path, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			call, isCall := node.(*ast.CallExpr)
			if !isCall {
				return true
			}
			selector, isSelector := call.Fun.(*ast.SelectorExpr)
			if !isSelector {
				return true
			}
			pkg, isIdent := selector.X.(*ast.Ident)
			if !isIdent || pkg.Name != "json" {
				return true
			}
			if strings.HasPrefix(selector.Sel.Name, "Marshal") {
				t.Errorf("%s:%d calls json.%s on the prompt path: a JSON object reads as data to transform, "+
					"an imperative sentence reads as something to do",
					path, fileSet.Position(call.Pos()).Line, selector.Sel.Name)
			}
			return true
		})
	}
}

// TestMemoryG14_PresentedItemsRenderInTheGrammar drives the real preflight and
// inspects what a run would actually be shown.
func TestMemoryG14_PresentedItemsRenderInTheGrammar(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./..."}, "one")

	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "g14-grammar-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if len(flight.presented) != 1 {
		t.Fatalf("presented = %#v, want the one learned fact", flight.presented)
	}
	content := flight.presented[0].content
	switch {
	case strings.HasPrefix(strings.TrimSpace(content), "{"):
		t.Fatalf("presented item is a JSON object: %q", content)
	case !strings.Contains(content, "ev:"):
		t.Fatalf("presented item states no evidence strength: %q", content)
	case !strings.Contains(content, flight.presented[0].candidateID):
		t.Fatalf("presented item does not carry its own candidate id: %q", content)
	case !strings.Contains(content, "Use `go test ./...`"):
		t.Fatalf("presented item carries no imperative lead sentence: %q", content)
	}
}

// TestMemoryG14_ARejectedMemoryRanksLowerOnTheNextRetrieval is the loop.
//
// Two facts identical on every ranking key above influence. One run declines
// one of them; the next run sees the declined one last. Without this, the
// ranker's influence tier is a pure function nothing ever feeds.
func TestMemoryG14_ARejectedMemoryRanksLowerOnTheNextRetrieval(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	// Two purposes, because two commands of the same purpose share one identity
	// slot and the second would invalidate the first rather than sit beside it.
	declined := fixture.learnPurpose(t, firstTask, firstEpisode,
		domain.CommandPurposeBuild, []string{"go", "build", "./..."}, "declined")
	kept := fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./..."}, "kept")

	// ---- Run two sees both and declines one.
	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "g14-first-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if len(flight.presented) != 2 {
		t.Fatalf("presented = %#v, want both facts", flight.presented)
	}
	var report strings.Builder
	report.WriteString("Done.\n")
	for _, item := range flight.presented {
		action := "used"
		if item.revisionID == declined.RevisionID.String() {
			action = "rejected"
		}
		report.WriteString("codeflux-memory-influence {\"candidate_id\":\"" + item.candidateID +
			"\",\"action\":\"" + action + "\",\"justification\":\"the run decided this at the time\"}\n")
	}
	if recorded, refused := execution.recordReportedInfluence(
		ctx, secondEpisode, flight, report.String()); recorded != 2 {
		t.Fatalf("recorded = %d refused = %d, want both dispositions recorded", recorded, refused)
	}

	// ---- Run three: a fresh retrieval, and the earlier verdict shows.
	thirdTask := fixture.newTask(t, "three")
	thirdEpisode := fixture.openEpisode(t, thirdTask, "three")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "g14-second-query", ProjectID: fixture.projectID, TaskID: thirdTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	next := execution.loadEligibleMemoryPreflight(ctx, thirdTask, thirdEpisode)
	if len(next.presented) != 2 {
		t.Fatalf("presented = %#v, want both facts offered again", next.presented)
	}
	if next.presented[0].revisionID != kept.RevisionID.String() {
		t.Fatalf("first presented = %q, want the fact an earlier run used", next.presented[0].revisionID)
	}
	if next.presented[1].revisionID != declined.RevisionID.String() {
		t.Fatalf("second presented = %q, want the declined fact ranked last", next.presented[1].revisionID)
	}
}

// TestMemoryG14_RejectionDemotesRatherThanRemoves: a run declining a fact is an
// effectiveness signal, not a truth verdict. Demoting it is right; hiding it
// would let one run's opinion silently retire a fact nothing has refuted.
func TestMemoryG14_RejectionDemotesRatherThanRemoves(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")
	declined := fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./..."}, "declined")

	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "g14-solo-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if len(flight.presented) != 1 {
		t.Fatalf("presented = %#v", flight.presented)
	}
	if recorded, _ := execution.recordReportedInfluence(ctx, secondEpisode, flight,
		"codeflux-memory-influence {\"candidate_id\":\""+flight.presented[0].candidateID+
			"\",\"action\":\"rejected\",\"justification\":\"did not apply to this task\"}"); recorded != 1 {
		t.Fatal("the rejection was not recorded")
	}

	thirdTask := fixture.newTask(t, "three")
	thirdEpisode := fixture.openEpisode(t, thirdTask, "three")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "g14-solo-second-query", ProjectID: fixture.projectID, TaskID: thirdTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	next := execution.loadEligibleMemoryPreflight(ctx, thirdTask, thirdEpisode)
	if len(next.presented) != 1 || next.presented[0].revisionID != declined.RevisionID.String() {
		t.Fatalf("presented = %#v, want the declined fact still offered: one run's opinion is not a refutation",
			next.presented)
	}
	// And the maturity is untouched: only evidence retires a fact.
	revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, declined.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if revision.Maturity != domain.MaturityStateValidated {
		t.Fatalf("maturity = %q after one rejection, want validated", revision.Maturity)
	}
}

// TestMemoryG14_AHypothesisIsNeverPresented is MEM-054's second Verify.
//
// A hypothesis claims nothing, which is exactly why admitting one is safe: it
// is inert until promoted. "Inert" has to mean something, and what it means is
// that no attempt -- first or otherwise -- is ever shown one.
func TestMemoryG14_AHypothesisIsNeverPresented(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	firstTask := fixture.newTask(t, "one")
	firstEpisode := fixture.openEpisode(t, firstTask, "one")

	captured, kept, err := fixture.repositories.CaptureAgentObservation(ctx, storage.CaptureAgentObservation{
		Episode: firstEpisode, Source: storage.AgentObservationClarification,
		Statement: "The request does not say what an empty input should produce.",
	})
	if err != nil || !kept {
		t.Fatalf("capture: %v (kept=%v)", err, kept)
	}
	// Alongside a real fact, so an empty presented set cannot pass this test by
	// accident.
	fixture.learn(t, firstTask, firstEpisode, []string{"go", "test", "./..."}, "alongside")

	secondTask := fixture.newTask(t, "two")
	secondEpisode := fixture.openEpisode(t, secondTask, "two")
	if _, err := fixture.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID: "hypothesis-query", ProjectID: fixture.projectID, TaskID: secondTask,
		Boundary: domain.MemoryQueryProjectBoundary{Project: fixture.projectID},
		Task:     fixture.fingerprint(t),
	}); err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: fixture.repositories}
	flight := execution.loadEligibleMemoryPreflight(ctx, secondTask, secondEpisode)
	if len(flight.presented) == 0 {
		t.Fatalf("nothing was presented at all, so this proves nothing: %s", flight.summary())
	}
	for _, item := range flight.presented {
		if item.revisionID == captured.Upsert.RevisionID.String() {
			t.Fatal("a hypothesis reached a run's context: inert must mean never shown")
		}
	}
}
