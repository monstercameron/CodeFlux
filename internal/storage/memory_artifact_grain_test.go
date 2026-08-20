package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-044. The grain is enforced in Go rather than by a CHECK constraint,
// because adding one to memory_artifacts needs a rebuild that would drop and
// recreate ten triggers verbatim -- seven of them project-boundary triggers,
// where one typo is a silent cross-project leak. That trade puts the whole
// burden on these types, so they are tested as though nothing else guards them,
// because nothing else does.

func TestMemoryArtifactGrain_RefusesEveryUndeclaredValue(t *testing.T) {
	valid := MemoryArtifactGrain{
		Level: 1, Polarity: MemoryPolarityPositive,
		Domain: MemoryDomainCorrectness, AdmittedUnder: MemoryAdmittedGated,
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("a well-formed grain was refused: %v", err)
	}

	for name, mutate := range map[string]func(*MemoryArtifactGrain){
		"polarity": func(g *MemoryArtifactGrain) { g.Polarity = "sideways" },
		"domain":   func(g *MemoryArtifactGrain) { g.Domain = "vibes" },
		"cohort":   func(g *MemoryArtifactGrain) { g.AdmittedUnder = "maybe" },
		"level 0":  func(g *MemoryArtifactGrain) { g.Level = 0 },
		"level -1": func(g *MemoryArtifactGrain) { g.Level = -1 },
	} {
		grain := valid
		mutate(&grain)
		if err := grain.Validate(); err == nil {
			t.Fatalf("%s: an undeclared value was accepted", name)
		}
	}
}

// TestMemoryArtifactGrain_NegativeCannotClimb is the polarity/level
// relationship, and the reason Validate checks the pair together: a validator
// that checked each field alone would accept a level-4 negative.
func TestMemoryArtifactGrain_NegativeCannotClimb(t *testing.T) {
	for level := 1; level <= 4; level++ {
		grain := MemoryArtifactGrain{
			Level: level, Polarity: MemoryPolarityNegative,
			Domain: MemoryDomainCorrectness, AdmittedUnder: MemoryAdmittedGated,
		}
		err := grain.Validate()
		if level <= 2 && err != nil {
			t.Fatalf("negative at level %d was refused: %v", level, err)
		}
		if level > 2 && err == nil {
			t.Fatalf("negative at level %d was accepted; a compressed counterexample is a destroyed one", level)
		}
	}
	// Everything else may climb to the ceiling.
	for _, polarity := range []MemoryPolarity{
		MemoryPolarityPositive, MemoryPolarityConstraint, MemoryPolarityDescriptive,
	} {
		grain := MemoryArtifactGrain{
			Level: 4, Polarity: polarity,
			Domain: MemoryDomainCorrectness, AdmittedUnder: MemoryAdmittedGated,
		}
		if err := grain.Validate(); err != nil {
			t.Fatalf("%s at level 4 was refused: %v", polarity, err)
		}
	}
}

// TestMemoryAdmissibilityDomain_OnlyCorrectnessReachesAGate is the structural
// form of MEM-030. Made a predicate rather than a literal comparison so a
// callsite cannot get it subtly wrong.
func TestMemoryAdmissibilityDomain_OnlyCorrectnessReachesAGate(t *testing.T) {
	if !MemoryDomainCorrectness.MayInformCorrectness() {
		t.Fatal("correctness must reach a gate")
	}
	for _, domainValue := range []MemoryAdmissibilityDomain{
		MemoryDomainSpend, MemoryDomainNavigation, "unknown",
	} {
		if domainValue.MayInformCorrectness() {
			t.Fatalf("%q reached a correctness gate", domainValue)
		}
	}
}

// TestMemoryGrainForKind_MatchesTheMigrationBackfill: the schema, the renderer,
// and new writes must agree, or an artifact minted today gets a different
// polarity from one backfilled yesterday and the two are indistinguishable
// afterwards.
func TestMemoryGrainForKind_MatchesTheMigrationBackfill(t *testing.T) {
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
		grain := MemoryGrainForKind(kind)
		if grain.Polarity != want {
			t.Fatalf("MemoryGrainForKind(%q).Polarity = %q, want %q", kind, grain.Polarity, want)
		}
		if err := grain.Validate(); err != nil {
			t.Fatalf("MemoryGrainForKind(%q) produced an invalid grain: %v", kind, err)
		}
		if grain.Level != 1 {
			t.Fatalf("a freshly extracted fact must start at level 1, got %d", grain.Level)
		}
		if grain.AdmittedUnder != MemoryAdmittedGated {
			t.Fatalf("a new write must be gated, not pre-gates")
		}
	}
	// A hypothesis claims nothing yet, so it may inform what to look at next
	// and nothing else.
	if MemoryGrainForKind(domain.MemoryArtifactKindObservationHypothesis).Domain != MemoryDomainNavigation {
		t.Fatal("an observation-hypothesis must be navigation domain")
	}
	if !MemoryGrainForKind(domain.MemoryArtifactKindReviewedCommand).Domain.MayInformCorrectness() {
		t.Fatal("a reviewed command must be able to inform a gate")
	}
}

// TestCreateMemoryArtifact_WritesItsGrain: a new artifact carries its real
// polarity from the moment it exists, rather than the fail-safe default the
// column falls back to.
func TestCreateMemoryArtifact_WritesItsGrain(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6400)
	repositoryID := testRepositoryID(t, 6400)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 6400)

	grain, found, err := repositories.GetMemoryArtifactGrain(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("the artifact just created has no grain row")
	}
	if grain.Level != 1 {
		t.Fatalf("Level = %d, want 1", grain.Level)
	}
	if grain.AdmittedUnder != MemoryAdmittedGated {
		t.Fatalf("AdmittedUnder = %q, want gated for a new write", grain.AdmittedUnder)
	}
	if err := grain.Validate(); err != nil {
		t.Fatalf("the stored grain does not validate: %v", err)
	}
}

// TestSetMemoryArtifactGrain_ValidatesBeforeWriting: the schema carries NOT
// NULL and the negative ceiling but not the closed value sets, so an
// undeclared value must be stopped here or it reaches a row the retrieval
// filter reads.
func TestSetMemoryArtifactGrain_ValidatesBeforeWriting(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6410)
	repositoryID := testRepositoryID(t, 6410)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 6410)

	if err := repositories.SetMemoryArtifactGrain(ctx, artifactID, MemoryArtifactGrain{
		Level: 1, Polarity: "sideways",
		Domain: MemoryDomainCorrectness, AdmittedUnder: MemoryAdmittedGated,
	}); err == nil {
		t.Fatal("an undeclared polarity reached the database")
	}
	if err := repositories.SetMemoryArtifactGrain(ctx, artifactID, MemoryArtifactGrain{
		Level: 4, Polarity: MemoryPolarityNegative,
		Domain: MemoryDomainCorrectness, AdmittedUnder: MemoryAdmittedGated,
	}); err == nil {
		t.Fatal("a level-4 negative reached the database")
	}
}

// TestMemoryArtifacts_NegativeCeilingIsAlsoATrigger: the Go check is the
// readable half; the database enforces it too, so a future writer that bypasses
// SetMemoryArtifactGrain still cannot create a climbing negative.
func TestMemoryArtifacts_NegativeCeilingIsAlsoATrigger(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6420)
	repositoryID := testRepositoryID(t, 6420)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 6420)

	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_artifacts SET polarity = 'negative', level = 4 WHERE id = ?`, artifactID,
	); err == nil {
		t.Fatal("raw SQL created a level-4 negative; the trigger is not enforcing the ceiling")
	}
	// And the legal shape still goes through.
	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_artifacts SET polarity = 'negative', level = 2 WHERE id = ?`, artifactID,
	); err != nil {
		t.Fatalf("a level-2 negative was refused: %v", err)
	}
}

// TestMemoryArtifacts_AdmittedUnderIsForwardOnly: relabelling a gated artifact
// pre-gates would move it back into the cohort efficacy analysis excludes,
// which is a way to hide a result.
func TestMemoryArtifacts_AdmittedUnderIsForwardOnly(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6430)
	repositoryID := testRepositoryID(t, 6430)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 6430)

	// A new artifact is gated. Going back to pre-gates must be refused.
	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_artifacts SET admitted_under = 'pre-gates' WHERE id = ?`, artifactID,
	); err == nil {
		t.Fatal("a gated artifact was relabelled pre-gates")
	}
}

// TestMemoryArtifacts_GrainSurvivesTheIdentityTrigger: level and polarity are
// properties of the fact, so an artifact that changed either would be a
// different fact wearing the same identity. They must remain writable through
// SetMemoryArtifactGrain, which is how narrowing and re-derivation record a
// change, so the identity trigger must not have been widened to freeze them.
func TestMemoryArtifacts_GrainSurvivesTheIdentityTrigger(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6440)
	repositoryID := testRepositoryID(t, 6440)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 6440)

	if err := repositories.SetMemoryArtifactGrain(ctx, artifactID, MemoryArtifactGrain{
		Level: 2, Polarity: MemoryPolarityConstraint,
		Domain: MemoryDomainNavigation, AdmittedUnder: MemoryAdmittedGated,
	}); err != nil {
		t.Fatalf("a legitimate grain change was refused: %v", err)
	}
	grain, _, err := repositories.GetMemoryArtifactGrain(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if grain.Level != 2 || grain.Polarity != MemoryPolarityConstraint || grain.Domain != MemoryDomainNavigation {
		t.Fatalf("grain = %#v, want the values just written", grain)
	}
}
