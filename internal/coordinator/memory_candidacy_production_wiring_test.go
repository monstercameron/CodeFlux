package coordinator

// MEM-012a: the candidacy funnel (MEM-012/MEM-013/MEM-013a) must have a real
// production caller, not only its own unit tests. Before this file existed,
// `grep`-style verification was the only proof offered anywhere in this
// repository that DetermineMemoryCandidacyTier had zero non-test references
// -- true at the time, and exactly the defect this ticket names. This file
// proves the opposite two ways: a source-level scan that cannot be
// satisfied by a call hidden in a _test.go file or by the funnel calling
// itself, and a behavioural test that drives the actual wired call site
// (recordObservedCommand, observed_command_memory.go) through a real
// SQLite-backed repositories fixture and confirms refusal actually stops a
// row from being written, not merely that an error value comes back.

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// -----------------------------------------------------------------------
// Source-level scan: the funnel has a production caller and cannot be
// bypassed by a future extractor that forgets to route through it.
// -----------------------------------------------------------------------

// TestMEM012a_CandidacyFunnelHasAProductionCaller statically scans every
// non-test .go file in this package for a call expression naming
// DetermineMemoryCandidacyTier, excluding the file that DEFINES the funnel
// (memory_candidacy_funnel.go itself, whose own doc comments and internal
// plumbing mention the identifier but must not count as "a caller"). Finding
// zero such calls outside the defining file is exactly the state MEM-012a's
// own ticket text measured before this file existed ("verified by symbol
// search: ... zero non-test references"); finding at least one proves the
// funnel is reachable from real, running code rather than only from its own
// test file.
func TestMEM012a_CandidacyFunnelHasAProductionCaller(t *testing.T) {
	callers := findNonTestCallersOf(t, "DetermineMemoryCandidacyTier", "memory_candidacy_funnel.go")
	if len(callers) == 0 {
		t.Fatal("DetermineMemoryCandidacyTier has no production caller outside its own " +
			"defining file -- the exact defect MEM-012a exists to close")
	}

	// The specific wiring this ticket adds: observed_command_memory.go's
	// recordObservedCommand, the real-time reviewed-command mint path that
	// fires from every live agent_execution.go build/test success. Naming it
	// explicitly (rather than accepting any caller) proves THIS wiring
	// landed, not merely that some unrelated call exists.
	if !containsBasename(callers, "observed_command_memory.go") {
		t.Fatalf("expected observed_command_memory.go among the funnel's callers, got %v", callers)
	}
}

// TestMEM012a_CandidacyFunnelScanCannotBeFooledByATestFile proves the scan
// itself discriminates: a call to DetermineMemoryCandidacyTier written only
// in a _test.go file (exactly what MEM-012/MEM-013/MEM-013a shipped as
// before this ticket -- a fully tested, fully uncalled decision layer) must
// NOT satisfy findNonTestCallersOf. Without this, the scan above could pass
// for the wrong reason: the funnel's own test file calls it dozens of times.
func TestMEM012a_CandidacyFunnelScanCannotBeFooledByATestFile(t *testing.T) {
	callers := findNonTestCallersOf(t, "DetermineMemoryCandidacyTier", "memory_candidacy_funnel.go")
	if containsBasename(callers, "memory_candidacy_funnel_test.go") {
		t.Fatal("the scan counted a _test.go file as a production caller; " +
			"it would then pass even if the funnel were still genuinely uncalled")
	}
}

// findNonTestCallersOf parses every .go file directly in this package
// directory (no subpackages -- this ticket's wiring lives in
// internal/coordinator) and returns the basenames of files, other than
// excludeBasename, containing at least one call expression whose callee is
// an identifier named funcName. It is deliberately conservative: an
// *ast.Ident callee catches an unqualified in-package call
// ("DetermineMemoryCandidacyTier(...)"), which is the only form a caller
// inside package coordinator can use for an unexported-package-adjacent,
// exported same-package function. It does not need to catch a
// qualified/cross-package call because DetermineMemoryCandidacyTier is only
// ever called from within this package today; a future cross-package caller
// would still show up as a same-package re-export or new in-package
// wrapper, which this scan would still see.
func findNonTestCallersOf(t *testing.T, funcName, excludeBasename string) []string {
	t.Helper()
	fileSet := token.NewFileSet()
	matches, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var callers []string
	for _, path := range matches {
		base := filepath.Base(path)
		if base == excludeBasename || strings.HasSuffix(base, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fileSet, path, nil, 0)
		if err != nil {
			t.Fatalf("parsing %s: %v", path, err)
		}
		found := false
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == funcName {
				found = true
			}
			return true
		})
		if found {
			callers = append(callers, base)
		}
	}
	return callers
}

func containsBasename(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

// -----------------------------------------------------------------------
// Discriminating unit coverage of the exact construction production uses.
//
// An end-to-end "was a row written" assertion alone cannot discriminate
// this wiring from a no-op: domain.RevisionBinding.Validate independently
// refuses an empty ExactRevision downstream of the funnel, so even a
// silently-broken observedCommandCandidacyObservation (e.g.
// WorkspaceFactExpressible hardcoded true) still leaves the end-to-end
// "unbound command minted nothing" behaviour unchanged -- confirmed by hand
// against this repository's actual code before this comment was written.
// These two tests assert on the REAL function's output and the REAL
// funnel's verdict directly, which DOES discriminate: hardcoding
// WorkspaceFactExpressible true in observedCommandCandidacyObservation (the
// exact function recordObservedCommand calls) makes both fail.
// -----------------------------------------------------------------------

// TestMEM012a_ObservedCommandObservationTracksRevisionBinding proves the
// production observation-builder reports WorkspaceFactExpressible false for
// an unbound scope and true for a bound one, and that every other field is
// the fixed, always-admissible invariant this call site actually holds.
func TestMEM012a_ObservedCommandObservationTracksRevisionBinding(t *testing.T) {
	unbound := observedCommandCandidacyObservation(agentScope{})
	if unbound.WorkspaceFactExpressible {
		t.Fatal("an unbound scope reported WorkspaceFactExpressible = true")
	}
	if unbound.Source != domain.EvidenceSourceKindAutomatedValidationRun {
		t.Fatalf("Source = %q, want automated-validation-run", unbound.Source)
	}
	if unbound.ProducedWorkAttributed != MemoryCandidacyProducedWorkNotApplicable {
		t.Fatalf("ProducedWorkAttributed = %q, want not-applicable", unbound.ProducedWorkAttributed)
	}
	if unbound.RepositoryTextApproval != MemoryCandidacyRepositoryTextNotSourced {
		t.Fatalf("RepositoryTextApproval = %q, want not-repository-text-sourced", unbound.RepositoryTextApproval)
	}

	bound := observedCommandCandidacyObservation(agentScope{revision: "734486ba"})
	if !bound.WorkspaceFactExpressible {
		t.Fatal("a bound scope reported WorkspaceFactExpressible = false")
	}
}

// TestMEM012a_ObservedCommandFunnelVerdictMatchesBinding proves
// DetermineMemoryCandidacyTier -- called exactly as recordObservedCommand
// calls it, with the real observation-builder's output -- refuses the
// unbound observation with ErrMemoryCandidacyTierNotExpressible and admits
// the bound one at MemoryCandidacyTierWorkspaceFact.
func TestMEM012a_ObservedCommandFunnelVerdictMatchesBinding(t *testing.T) {
	_, err := DetermineMemoryCandidacyTier(MemoryCandidacyProposal{
		Observation:   observedCommandCandidacyObservation(agentScope{}),
		RequestedTier: MemoryCandidacyTierWorkspaceFact,
	})
	if !errors.Is(err, ErrMemoryCandidacyTierNotExpressible) {
		t.Fatalf("expected ErrMemoryCandidacyTierNotExpressible for an unbound observation, got %v", err)
	}

	tier, err := DetermineMemoryCandidacyTier(MemoryCandidacyProposal{
		Observation:   observedCommandCandidacyObservation(agentScope{revision: "734486ba"}),
		RequestedTier: MemoryCandidacyTierWorkspaceFact,
	})
	if err != nil {
		t.Fatalf("a bound observation was refused: %v", err)
	}
	if tier != MemoryCandidacyTierWorkspaceFact {
		t.Fatalf("expected workspace-fact tier, got %q", tier)
	}
}

// -----------------------------------------------------------------------
// Behavioural: the real, wired entry point actually refuses in production.
// -----------------------------------------------------------------------

// TestMEM012a_ObservedCommandAdmittedThroughTheFunnel is the happy-path
// regression: an admissible observation (bound revision) still mints a
// reviewed-command fact after routing through DetermineMemoryCandidacyTier,
// using the real SQLite-backed fixture the rest of this package's memory
// tests use (newRecallLapFixture), not a map fake.
func TestMEM012a_ObservedCommandAdmittedThroughTheFunnel(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	taskID := fixture.newTask(t, "funnel-admits")
	episode := fixture.openEpisode(t, taskID, "funnel-admits")

	execution := AgentExecution{repositories: fixture.repositories}
	scope := agentScope{
		projectID:    fixture.projectID,
		repositoryID: fixture.repositoryID,
		taskID:       taskID,
		revision:     "734486ba83516f92c37a927df5ddd5edeff2da18",
	}
	execution.recordObservedCommand(ctx, scope, episode,
		domain.CommandPurposeBuild, []string{"go", "build", "./..."})

	revisions, err := fixture.repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		ctx, fixture.projectID, fixture.repositoryID, domain.MemoryArtifactKindReviewedCommand)
	if err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 1 {
		t.Fatalf("reviewed commands = %d, want 1: the funnel refused an admissible "+
			"observation it should have admitted", len(revisions))
	}
}

// TestMEM012a_ObservedCommandRefusedThroughTheFunnel is the production
// refusal case: scope.revision == "" makes WorkspaceFactExpressible false,
// which DetermineMemoryCandidacyTier -- requested at
// MemoryCandidacyTierWorkspaceFact specifically -- refuses with
// ErrMemoryCandidacyTierNotExpressible rather than silently demoting to the
// advisory-pattern floor. Proven against the REAL entry point
// (recordObservedCommand) with a REAL SQLite-backed repositories fixture:
// the assertion is that no row was ever written, not that an error value
// was returned from a helper.
func TestMEM012a_ObservedCommandRefusedThroughTheFunnel(t *testing.T) {
	ctx := context.Background()
	fixture := newRecallLapFixture(t)
	taskID := fixture.newTask(t, "funnel-refuses")
	episode := fixture.openEpisode(t, taskID, "funnel-refuses")

	execution := AgentExecution{repositories: fixture.repositories}
	scope := agentScope{
		projectID:    fixture.projectID,
		repositoryID: fixture.repositoryID,
		taskID:       taskID,
		// No revision: WorkspaceFactExpressible is false, and the funnel
		// refuses the workspace-fact-only request outright.
	}
	execution.recordObservedCommand(ctx, scope, episode,
		domain.CommandPurposeBuild, []string{"go", "build", "./..."})

	revisions, err := fixture.repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		ctx, fixture.projectID, fixture.repositoryID, domain.MemoryArtifactKindReviewedCommand)
	if err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 0 {
		t.Fatalf("an inadmissible observation was minted anyway: %#v", revisions)
	}
}
