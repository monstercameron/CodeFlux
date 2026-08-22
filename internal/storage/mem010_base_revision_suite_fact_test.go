package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// TestMEM010_ExtractsBaseRevisionSuiteResultAsRegressionOracleWorkspaceFact
// is the happy path: a real, already-observed PreChangeSuiteResult mints a
// domain.MemoryArtifactKindRepositoryFact fact under
// domain.RepositoryFactCategoryRegressionOracle, bound to the exact
// revision, with a stable statement naming every failing test.
func TestMEM010_ExtractsBaseRevisionSuiteResultAsRegressionOracleWorkspaceFact(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 10_000)
	repositoryID := testRepositoryID(t, 10_001)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	result := pipeline.PreChangeSuiteResult{
		Revision: repeat("a", 40), Failing: []string{"pkg.TestB", "pkg.TestA"},
	}
	fact, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		ProjectID: projectID, Repository: repositoryID, Result: result,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !fact.Upsert.Created {
		t.Fatalf("upsert = %#v, want a freshly created fact", fact.Upsert)
	}
	if fact.Upsert.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("maturity = %s, want candidate: a bare suite result carries no declared evidence source yet", fact.Upsert.Maturity)
	}
	repositoryFact := fact.Content.RepositoryFact
	if repositoryFact == nil {
		t.Fatalf("content = %#v, not a repository fact", fact.Content)
	}
	if repositoryFact.Category != domain.RepositoryFactCategoryRegressionOracle {
		t.Fatalf("category = %s, want regression-oracle", repositoryFact.Category)
	}
	if repositoryFact.Binding.ExactRevision != result.Revision {
		t.Fatalf("binding = %#v, want bound to the exact observed revision", repositoryFact.Binding)
	}
	// Statement names both failing tests, sorted -- proven precisely by the
	// determinism test below, checked loosely here.
	if repositoryFact.Statement == "" {
		t.Fatal("statement must not be empty")
	}
}

// TestMEM010_BuildFailedProducesADistinctStatementFromFailingTests proves the
// same asymmetry pipeline.PreChangeSuiteResult itself states: "the suite
// never ran because it did not compile" must never be recorded as though it
// were silence (zero failing tests) or conflated with a real failing-test
// list.
func TestMEM010_BuildFailedProducesADistinctStatementFromFailingTests(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 10_100)
	repositoryID := testRepositoryID(t, 10_101)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	buildFailed, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		ProjectID: projectID, Repository: repositoryID,
		Result: pipeline.PreChangeSuiteResult{Revision: repeat("b", 40), BuildFailed: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if buildFailed.Content.RepositoryFact.Statement == "" {
		t.Fatal("build-failed statement must not be empty")
	}

	cleanPass, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		ProjectID: projectID, Repository: repositoryID,
		Result: pipeline.PreChangeSuiteResult{Revision: repeat("c", 40)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cleanPass.Content.RepositoryFact.Statement == buildFailed.Content.RepositoryFact.Statement {
		t.Fatalf("a build failure and a clean pass produced the SAME statement %q; "+
			"a consumer cannot tell 'nothing failed because nothing ran' from 'everything passed'",
			cleanPass.Content.RepositoryFact.Statement)
	}
}

// TestMEM010_RejectsAnInvalidSuiteResult proves this extractor defers to
// pipeline.PreChangeSuiteResult.Validate rather than re-deriving its own,
// weaker rule -- a result claiming BOTH a build failure and named failing
// tests cannot have come from a real execution.
func TestMEM010_RejectsAnInvalidSuiteResult(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 10_200)
	repositoryID := testRepositoryID(t, 10_201)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	_, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		ProjectID: projectID, Repository: repositoryID,
		Result: pipeline.PreChangeSuiteResult{
			Revision: repeat("d", 40), BuildFailed: true, Failing: []string{"pkg.TestA"},
		},
	})
	if err == nil {
		t.Fatal("expected an error for a build-failed result that also names failing tests")
	}
}

// TestMEM010_IdenticalFailingSetInADifferentOrderReconfirmsRatherThanMints is
// the determinism proof regressionOracleStatement's own doc comment
// promises: the same observed failing set, supplied in a different order,
// must normalize to byte-identical content and therefore reconfirm the
// existing fact rather than mint a spurious duplicate.
func TestMEM010_IdenticalFailingSetInADifferentOrderReconfirmsRatherThanMints(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 10_300)
	repositoryID := testRepositoryID(t, 10_301)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	revision := repeat("e", 40)

	first, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		ProjectID: projectID, Repository: repositoryID,
		Result: pipeline.PreChangeSuiteResult{Revision: revision, Failing: []string{"pkg.TestA", "pkg.TestB"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !first.Upsert.Created {
		t.Fatalf("first upsert = %#v, want a fresh creation", first.Upsert)
	}

	second, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		ProjectID: projectID, Repository: repositoryID,
		// Same revision, same set, reordered and with an accidental repeat.
		Result: pipeline.PreChangeSuiteResult{Revision: revision, Failing: []string{"pkg.TestB", "pkg.TestA", "pkg.TestB"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Upsert.Created || !second.Upsert.Reconfirmed {
		t.Fatalf("second upsert = %#v, want a reconfirmation of the same fact, not a new one", second.Upsert)
	}
	if second.Upsert.ArtifactID != first.Upsert.ArtifactID {
		t.Fatalf("second artifact = %s, want the same identity as %s", second.Upsert.ArtifactID, first.Upsert.ArtifactID)
	}
}

// TestMEM010_ANewRevisionsDifferentResultInvalidatesThePriorOracle is
// MEM-011's revision-invalidation trigger, proven for this fact type
// specifically: domain.NormalizedMemoryFactIdentity keys a repository fact by
// (repository, category) alone, so a later revision's DIFFERENT suite result
// invalidates the prior regression-oracle fact and mints a fresh identity --
// the same M21-048 mechanism TestChangedTestRunnerInvalidatesItsStoredCommand
// proves for a changed test runner, exercised here for "the regression
// stage's oracle is established once per revision."
func TestMEM010_ANewRevisionsDifferentResultInvalidatesThePriorOracle(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 10_400)
	repositoryID := testRepositoryID(t, 10_401)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	original, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		ProjectID: projectID, Repository: repositoryID,
		Result: pipeline.PreChangeSuiteResult{Revision: repeat("1", 40), Failing: []string{"pkg.TestFlaky"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	originalArtifactID := original.Upsert.ArtifactID

	// A new base revision, all tests now passing -- a genuinely different
	// suite result for the SAME repository.
	next, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		ProjectID: projectID, Repository: repositoryID,
		Result: pipeline.PreChangeSuiteResult{Revision: repeat("2", 40)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !next.Upsert.Created {
		t.Fatalf("next upsert = %#v, want a freshly minted identity", next.Upsert)
	}
	if next.Upsert.ArtifactID == originalArtifactID {
		t.Fatalf("next artifact = %s, want a NEW identity distinct from %s", next.Upsert.ArtifactID, originalArtifactID)
	}
	if next.Upsert.InvalidatedPriorArtifactID == nil || *next.Upsert.InvalidatedPriorArtifactID != originalArtifactID {
		t.Fatalf("invalidated prior = %#v, want the original artifact %s", next.Upsert.InvalidatedPriorArtifactID, originalArtifactID)
	}

	invalidated, err := repositories.GetMemoryArtifactRevision(t.Context(), original.Upsert.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.Maturity != domain.MaturityStateInvalidated {
		t.Fatalf("original maturity after a new revision's different result = %s, want invalidated", invalidated.Maturity)
	}
	if invalidated.Maturity.CanReachAuthority() {
		t.Fatal("an invalidated regression-oracle fact must never regain authority")
	}
}

// TestMEM010_RequiresProjectAndRepository is a required boundary test: the
// extractor must refuse rather than mint an unscoped fact.
func TestMEM010_RequiresProjectAndRepository(t *testing.T) {
	repositories := openTestRepositories(t)
	repositoryID := testRepositoryID(t, 10_501)
	result := pipeline.PreChangeSuiteResult{Revision: repeat("9", 40)}

	if _, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		Repository: repositoryID, Result: result,
	}); err == nil {
		t.Fatal("expected an error for a zero project ID")
	}
	projectID := testProjectID(t, 10_500)
	if _, err := repositories.ExtractBaseRevisionSuiteResultWorkspaceFact(t.Context(), ExtractBaseRevisionSuiteResult{
		ProjectID: projectID, Result: result,
	}); err == nil {
		t.Fatal("expected an error for a zero repository ID")
	}
}
