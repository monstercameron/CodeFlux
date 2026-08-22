package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrievalgate"
)

// -----------------------------------------------------------------------
// MEM-011: invalidate on revision, toolchain binding, or dependency version
// moving, tested independently.
// -----------------------------------------------------------------------
//
// All three triggers share ONE mechanism, deliberately: UpsertExtractedMemoryFact
// (memory_fact_extraction_repository.go) reconciles by comparing the FULL
// content hash (canonicalMemoryArtifactContent marshals the entire
// domain.MemoryArtifactContent, domain.RevisionBinding included) against the
// live artifact sharing the same normalized identity
// (domain.NormalizedMemoryFactIdentity, which for a reviewed command is keyed
// by repository+purpose, NOT by the binding). A changed ExactRevision,
// ToolchainBindingHash, or DependencyVersionHash each change that hash the
// same way, so each independently triggers the same M21-048 invalidate-and-
// remint path TestChangedTestRunnerInvalidatesItsStoredCommand already
// proves for a changed Argv. These three tests isolate each trigger by
// holding the other two fixed.
func mem011ReviewedCommandContent(t *testing.T, repositoryID domain.RepositoryID, binding domain.RevisionBinding) domain.MemoryArtifactContent {
	t.Helper()
	content, err := domain.NewReviewedCommandMemoryContent(domain.ReviewedCommandContent{
		Repository: repositoryID, Purpose: domain.CommandPurposeBuild,
		Argv: []string{"go", "build", "./..."}, Binding: binding,
	})
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// TestMEM011_RevisionMovingInvalidatesTheExtractedFact isolates the
// REVISION trigger: identical Argv, identical (empty) toolchain and
// dependency bindings, only ExactRevision changes.
func TestMEM011_RevisionMovingInvalidatesTheExtractedFact(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 11_000)
	repositoryID := testRepositoryID(t, 11_001)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	original, err := repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID: projectID, DeterministicSeed: "mem011-revision-1",
		Content: mem011ReviewedCommandContent(t, repositoryID, domain.RevisionBinding{Known: true, ExactRevision: repeat("1", 40)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	moved, err := repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID: projectID, DeterministicSeed: "mem011-revision-2",
		Content: mem011ReviewedCommandContent(t, repositoryID, domain.RevisionBinding{Known: true, ExactRevision: repeat("2", 40)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertMEM011Invalidated(t, repositories, original, moved)
}

// TestMEM011_ToolchainBindingMovingInvalidatesTheExtractedFact isolates the
// TOOLCHAIN trigger: identical Argv, identical ExactRevision and dependency
// binding, only ToolchainBindingHash changes.
func TestMEM011_ToolchainBindingMovingInvalidatesTheExtractedFact(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 11_100)
	repositoryID := testRepositoryID(t, 11_101)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	revision := repeat("3", 40)

	original, err := repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID: projectID, DeterministicSeed: "mem011-toolchain-1",
		Content: mem011ReviewedCommandContent(t, repositoryID, domain.RevisionBinding{
			Known: true, ExactRevision: revision, ToolchainBindingHash: repeat("t1", 32),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	moved, err := repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID: projectID, DeterministicSeed: "mem011-toolchain-2",
		Content: mem011ReviewedCommandContent(t, repositoryID, domain.RevisionBinding{
			// SAME revision, DIFFERENT toolchain -- e.g. a Go point release.
			Known: true, ExactRevision: revision, ToolchainBindingHash: repeat("t2", 32),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertMEM011Invalidated(t, repositories, original, moved)
}

// TestMEM011_DependencyVersionMovingInvalidatesTheExtractedFact isolates the
// DEPENDENCY trigger: identical Argv, identical ExactRevision and toolchain
// binding, only DependencyVersionHash changes.
func TestMEM011_DependencyVersionMovingInvalidatesTheExtractedFact(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 11_200)
	repositoryID := testRepositoryID(t, 11_201)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	revision := repeat("4", 40)

	original, err := repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID: projectID, DeterministicSeed: "mem011-dependency-1",
		Content: mem011ReviewedCommandContent(t, repositoryID, domain.RevisionBinding{
			Known: true, ExactRevision: revision, DependencyVersionHash: repeat("d1", 32),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	moved, err := repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID: projectID, DeterministicSeed: "mem011-dependency-2",
		Content: mem011ReviewedCommandContent(t, repositoryID, domain.RevisionBinding{
			// SAME revision, DIFFERENT dependency lockfile digest -- e.g. a
			// bumped go.sum entry with no source-revision change of its own.
			Known: true, ExactRevision: revision, DependencyVersionHash: repeat("d2", 32),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertMEM011Invalidated(t, repositories, original, moved)
}

// TestMEM011_UnchangedBindingReconfirmsRatherThanInvalidates is the negative
// counterpart the three tests above need to actually discriminate: supplying
// the EXACT SAME revision, toolchain, and dependency binding twice must
// reconfirm the existing fact, never invalidate it -- proving the trigger
// fires on a genuine MOVE, not merely on being re-extracted.
func TestMEM011_UnchangedBindingReconfirmsRatherThanInvalidates(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 11_300)
	repositoryID := testRepositoryID(t, 11_301)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	binding := domain.RevisionBinding{
		Known: true, ExactRevision: repeat("5", 40),
		ToolchainBindingHash: repeat("t", 32), DependencyVersionHash: repeat("d", 32),
	}

	first, err := repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID: projectID, DeterministicSeed: "mem011-stable-1",
		Content: mem011ReviewedCommandContent(t, repositoryID, binding),
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID: projectID, DeterministicSeed: "mem011-stable-2",
		Content: mem011ReviewedCommandContent(t, repositoryID, binding),
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Created || !second.Reconfirmed {
		t.Fatalf("second upsert with an unchanged binding = %#v, want a reconfirmation, not a new fact", second)
	}
	if second.ArtifactID != first.ArtifactID {
		t.Fatalf("second artifact = %s, want the same identity as %s", second.ArtifactID, first.ArtifactID)
	}
}

// assertMEM011Invalidated is the shared decisive assertion for all three
// trigger tests: the original revision reached MaturityStateInvalidated, can
// never reach an authority-bearing state again, and -- the requirement that
// matters, "an invalidated fact is not served to a later run" -- the REAL
// production eligibility gate (internal/retrievalgate.EvaluateAuthorityBearing,
// the same gate internal/retrieval's pre-work service calls before any
// candidate reaches a run) refuses it, while the successor is freshly minted
// and distinct.
func assertMEM011Invalidated(t *testing.T, repositories *Repositories, original, moved UpsertExtractedMemoryFactOutcome) {
	t.Helper()
	if !moved.Created {
		t.Fatalf("moved-binding upsert = %#v, want a freshly minted identity", moved)
	}
	if moved.ArtifactID == original.ArtifactID {
		t.Fatalf("moved artifact = %s, want a NEW identity distinct from the original %s", moved.ArtifactID, original.ArtifactID)
	}
	if moved.InvalidatedPriorArtifactID == nil || *moved.InvalidatedPriorArtifactID != original.ArtifactID {
		t.Fatalf("invalidated prior = %#v, want the original artifact %s", moved.InvalidatedPriorArtifactID, original.ArtifactID)
	}

	invalidated, err := repositories.GetMemoryArtifactRevision(t.Context(), original.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.Maturity != domain.MaturityStateInvalidated {
		t.Fatalf("original maturity after the binding moved = %s, want invalidated", invalidated.Maturity)
	}
	if invalidated.Maturity.CanReachAuthority() {
		t.Fatal("an invalidated fact must never regain authority")
	}

	// THE ASSERTION THAT MATTERS: the real eligibility gate a later run's
	// pre-work retrieval actually calls refuses this maturity outright.
	outcome, err := retrievalgate.EvaluateAuthorityBearing(invalidated.Maturity)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Eligible {
		t.Fatalf("EvaluateAuthorityBearing(%s) = %#v, want refused -- an invalidated fact must not be served to a later run",
			invalidated.Maturity, outcome)
	}
}
