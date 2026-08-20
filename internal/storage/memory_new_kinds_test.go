package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-051. The three new kinds against REAL SQLite: the CHECK on both tables,
// the kind-matches-artifact trigger across the rebuild, the binding rule per
// kind, and the derived grain.
//
// The rebuild these kinds needed is the thing worth testing hardest. A table
// rebuild that drops a trigger and forgets to recreate it leaves a schema that
// works for every test that only writes correct rows -- so the assertions below
// deliberately write WRONG rows and require the refusal.

type newKindFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
}

func newNewKindFixture(t *testing.T, seed int) *newKindFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	return &newKindFixture{repositories: repositories, projectID: projectID, repositoryID: repositoryID}
}

func (fixture *newKindFixture) mint(
	t *testing.T, content domain.MemoryArtifactContent, key string,
) domain.MemoryArtifactID {
	t.Helper()
	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateMemoryArtifact(t.Context(), CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: fixture.projectID,
		Content: content, IdempotencyKey: key,
	}); err != nil {
		t.Fatalf("mint %s: %v", content.Kind, err)
	}
	return artifactID
}

// TestMEM051_EachNewKindRoundTripsThroughRealSQLite is the ticket's own Verify.
func TestMEM051_EachNewKindRoundTripsThroughRealSQLite(t *testing.T) {
	ctx := t.Context()
	fixture := newNewKindFixture(t, 12200)

	for name, content := range map[string]domain.MemoryArtifactContent{
		"mechanical rule":  mechanicalRuleContent(t, fixture.repositoryID),
		"routing evidence": routingEvidenceContent(t, fixture.repositoryID),
		"advisory pattern": advisoryPatternContent(t, fixture.repositoryID),
	} {
		artifactID := fixture.mint(t, content, "roundtrip-"+name)
		revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if revision.Content.Kind != content.Kind {
			t.Fatalf("%s: read back as %q", name, revision.Content.Kind)
		}
		if err := revision.Content.Validate(); err != nil {
			t.Fatalf("%s: the stored payload does not validate on the way out: %v", name, err)
		}
	}
}

// TestMEM051_TheRebuiltTablesStillRefuseAnUndeclaredKind.
//
// The CHECK is the whole reason this was a rebuild. A rebuild that widened the
// vocabulary and lost the closure would admit anything, and every test that
// only writes declared kinds would still pass.
func TestMEM051_TheRebuiltTablesStillRefuseAnUndeclaredKind(t *testing.T) {
	ctx := t.Context()
	fixture := newNewKindFixture(t, 12210)
	_, err := fixture.repositories.database.sql.ExecContext(ctx,
		`INSERT INTO memory_artifacts (id, kind, project_id, created_at_unix_micros)
		 VALUES ('x', 'invented-kind', ?, 1)`, fixture.projectID)
	if err == nil {
		t.Fatal("the rebuilt memory_artifacts admitted an undeclared kind")
	}
}

// TestMEM051_TheRebuiltTablesKeptTheirTriggers.
//
// Every trigger on these two tables was dropped with them and recreated by
// hand, which is exactly the step a rebuild loses silently. Each of these
// writes is one the schema must refuse; a lost trigger turns them into
// successes and nothing else in the suite would notice.
func TestMEM051_TheRebuiltTablesKeptTheirTriggers(t *testing.T) {
	ctx := t.Context()
	fixture := newNewKindFixture(t, 12220)
	artifactID := fixture.mint(t, mechanicalRuleContent(t, fixture.repositoryID), "triggers")
	revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}

	for name, statement := range map[string]string{
		"artifacts reject delete":     `DELETE FROM memory_artifacts`,
		"revisions reject delete":     `DELETE FROM memory_artifact_revisions`,
		"artifact identity immutable": `UPDATE memory_artifacts SET kind = 'repository-fact'`,
		// A genuinely different digest, not `|| ''`: concatenating an empty
		// string leaves the value equal to itself, the trigger's WHEN clause is
		// correctly false, and the write is legitimately a no-op -- which reads
		// as a missing trigger and is not one.
		"revision content immutable":  `UPDATE memory_artifact_revisions SET content_sha256 = '` + testContentDigest + `'`,
		"maturity needs a transition": `UPDATE memory_artifact_revisions SET maturity = 'validated'`,
		"origin immutable":            `UPDATE memory_artifact_revisions SET revision_origin = 'narrowing'`,
	} {
		if _, err := fixture.repositories.database.sql.ExecContext(ctx, statement); err == nil {
			t.Errorf("%s: the write was accepted, so the trigger did not survive the rebuild", name)
		}
	}

	// The negative-level ceiling, which is the one guard an advisory pattern
	// depends on to stay un-compressible.
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_artifacts SET polarity = 'negative', level = 4 WHERE id = ?`,
		artifactID); err == nil {
		t.Error("a negative artifact reached level 4")
	}

	// And a cross-table trigger, which was dropped in one part of the migration
	// and recreated in another -- the ordering most likely to lose one. A
	// citation reaching into a SECOND project is what it exists to refuse.
	otherProject := testProjectID(t, 12229)
	otherRepository := testRepositoryID(t, 12228)
	mustCreateProjectRepository(t, fixture.repositories, otherProject, otherRepository)
	foreignArtifact, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	foreignRevision, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateMemoryArtifact(ctx, CreateMemoryArtifact{
		ArtifactID: foreignArtifact, RevisionID: foreignRevision, ProjectID: otherProject,
		Content: mechanicalRuleContent(t, otherRepository), IdempotencyKey: "foreign",
	}); err != nil {
		t.Fatal(err)
	}
	const citationInsert = `INSERT INTO memory_artifact_statement_citations
		 (revision_id, statement_ordinal, cited_artifact_id, cited_revision_id,
		  cited_field_sha256, recorded_at_unix_micros)
		 VALUES (?, ?, ?, ?, '` + testContentDigest + `', 1)`

	// A POSITIVE CONTROL first, and it is not optional here: the earlier version
	// of this assertion named columns the table does not have, so the insert
	// failed for a reason that had nothing to do with the boundary and the test
	// passed while proving nothing. A same-project citation succeeding is what
	// makes the refusal below evidence.
	citedID := fixture.mint(t, advisoryPatternContent(t, fixture.repositoryID), "cited")
	cited, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, citedID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx, citationInsert,
		revision.RevisionID, 0, citedID, cited.RevisionID); err != nil {
		t.Fatalf("a citation within one project was refused, so the refusal below proves nothing: %v", err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx, citationInsert,
		revision.RevisionID, 1, foreignArtifact, foreignRevision); err == nil {
		t.Error("a statement citation reached across the project boundary, so the " +
			"cross-table trigger did not survive the rebuild")
	}
}

// TestMEM051_GrainFollowsTheKind.
//
// The grain is what the admissibility axis reads, so a wrong grain is not a
// cosmetic defect: routing evidence landing in `correctness` would let a cost
// observation clear a gate about whether a program is right.
func TestMEM051_GrainFollowsTheKind(t *testing.T) {
	for name, testCase := range map[string]struct {
		kind     domain.MemoryArtifactKind
		polarity MemoryPolarity
		domain   MemoryAdmissibilityDomain
	}{
		"a mechanical rule constrains, in correctness": {
			domain.MemoryArtifactKindMechanicalRule,
			MemoryPolarityConstraint, MemoryDomainCorrectness,
		},
		"routing evidence describes, in spend": {
			domain.MemoryArtifactKindRoutingEvidence,
			MemoryPolarityDescriptive, MemoryDomainSpend,
		},
		"an advisory pattern is negative, in navigation": {
			domain.MemoryArtifactKindAdvisoryPattern,
			MemoryPolarityNegative, MemoryDomainNavigation,
		},
	} {
		grain := MemoryGrainForKind(testCase.kind)
		if grain.Polarity != testCase.polarity || grain.Domain != testCase.domain {
			t.Errorf("%s: grain = %+v", name, grain)
		}
		if err := grain.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	// An advisory pattern is negative, so the L2 ceiling applies to it without
	// anybody remembering to apply it -- which is what "never L4" has to mean
	// to be true.
	pattern := MemoryGrainForKind(domain.MemoryArtifactKindAdvisoryPattern)
	pattern.Level = 4
	if err := pattern.Validate(); err == nil {
		t.Fatal("an advisory pattern reached L4")
	}
	rule := MemoryGrainForKind(domain.MemoryArtifactKindMechanicalRule)
	rule.Level = 4
	if err := rule.Validate(); err != nil {
		t.Fatalf("a mechanical rule could not climb to L4: %v", err)
	}
}

// TestMEM051_OnlyTheMechanicalRuleCarriesARevisionBinding.
//
// The revisions table's CHECK is the enforcement, and it cuts both ways: an
// exempt kind that supplied a binding, and a bound kind that did not, are both
// refused. The bidirectionality is the point -- a one-way rule would let every
// kind quietly become unbound.
func TestMEM051_OnlyTheMechanicalRuleCarriesARevisionBinding(t *testing.T) {
	ctx := t.Context()
	fixture := newNewKindFixture(t, 12230)

	// The exempt kinds store with no binding at all.
	for name, content := range map[string]domain.MemoryArtifactContent{
		"routing evidence": routingEvidenceContent(t, fixture.repositoryID),
		"advisory pattern": advisoryPatternContent(t, fixture.repositoryID),
	} {
		artifactID := fixture.mint(t, content, "unbound-"+name)
		var known *int
		if err := fixture.repositories.database.sql.QueryRowContext(ctx,
			`SELECT binding_known FROM memory_artifact_revisions WHERE artifact_id = ?`,
			artifactID).Scan(&known); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if known != nil {
			t.Errorf("%s: stored a revision binding it has no business carrying", name)
		}
	}

	// And the mechanical rule stores with one.
	ruleID := fixture.mint(t, mechanicalRuleContent(t, fixture.repositoryID), "bound-rule")
	var known *int
	if err := fixture.repositories.database.sql.QueryRowContext(ctx,
		`SELECT binding_known FROM memory_artifact_revisions WHERE artifact_id = ?`,
		ruleID).Scan(&known); err != nil {
		t.Fatal(err)
	}
	if known == nil || *known != 1 {
		t.Fatal("a mechanical rule stored without the revision binding it replays against")
	}

	// The CHECK refuses the other direction too: an exempt kind cannot smuggle
	// a binding in through raw SQL.
	patternID := fixture.mint(t, advisoryPatternContent(t, fixture.repositoryID), "smuggle")
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = fixture.repositories.database.sql.ExecContext(ctx,
		`INSERT INTO memory_artifact_revisions
		 (id, artifact_id, revision_number, kind, content_repository_id, content_json,
		  content_sha256, binding_known, binding_exact_revision, created_from_correction,
		  idempotency_key, created_at_unix_micros)
		 VALUES (?, ?, 9, 'advisory-pattern', ?, '{}', ?, 1, 'abc', 0, 'smuggled', 1)`,
		revisionID, patternID, fixture.repositoryID, testContentDigest)
	if err == nil {
		t.Fatal("an advisory-pattern revision was stored with a revision binding")
	}
}

// TestMEM051_DeduplicationWorksForTheNewKinds.
//
// A kind with no fact identity mints a fresh artifact on every extraction, and
// the store grows without bound while every retrieval pays for it. This is the
// storage-level half of the domain exhaustiveness test.
func TestMEM051_DeduplicationWorksForTheNewKinds(t *testing.T) {
	ctx := t.Context()
	fixture := newNewKindFixture(t, 12240)

	for name, content := range map[string]domain.MemoryArtifactContent{
		"mechanical rule":  mechanicalRuleContent(t, fixture.repositoryID),
		"routing evidence": routingEvidenceContent(t, fixture.repositoryID),
		"advisory pattern": advisoryPatternContent(t, fixture.repositoryID),
	} {
		var first domain.MemoryArtifactID
		for attempt := 0; attempt < 3; attempt++ {
			result, err := fixture.repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
				ProjectID: fixture.projectID, Content: content,
				DeterministicSeed: "dedupe-" + name,
			})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if attempt == 0 {
				first = result.ArtifactID
				continue
			}
			if result.ArtifactID != first {
				t.Errorf("%s: extraction %d minted a second artifact for one fact", name, attempt+1)
			}
		}
	}
}

// -----------------------------------------------------------------------
// Fixtures.
// -----------------------------------------------------------------------

const testContentDigest = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

func mechanicalRuleContent(t *testing.T, repository domain.RepositoryID) domain.MemoryArtifactContent {
	t.Helper()
	content, err := domain.NewMechanicalRuleMemoryContent(domain.MechanicalRuleContent{
		Repository:        repository,
		PredicateKind:     "repository-match",
		PredicateJSON:     `{"path_glob":"migrations/**"}`,
		StatementRedacted: "A rebuilt table recreates every trigger it dropped.",
		Mode:              domain.MechanicalRuleModeWarn,
		Binding:           domain.RevisionBinding{Known: true, ExactRevision: "0123456789abcdef"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func routingEvidenceContent(t *testing.T, repository domain.RepositoryID) domain.MemoryArtifactContent {
	t.Helper()
	content, err := domain.NewRoutingEvidenceMemoryContent(domain.RoutingEvidenceContent{
		Repository:        repository,
		RoutingKey:        "schema-widening/medium",
		ProjectionVersion: "v1",
		RungObserved:      "rung-2",
		ReachedBy:         domain.RoutingEvidenceClimbed,
		Attempts:          2,
		Accepted:          true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func advisoryPatternContent(t *testing.T, repository domain.RepositoryID) domain.MemoryArtifactContent {
	t.Helper()
	origin, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewAdvisoryPatternMemoryContent(domain.AdvisoryPatternContent{
		Repository:        repository,
		IndexedGate:       "end-to-end-tests",
		StatementRedacted: "An empty input is the case the example never covers.",
		OriginHypothesis:  origin,
		PromotedVia:       domain.AdvisoryPatternPromotedByCorroboration,
	})
	if err != nil {
		t.Fatal(err)
	}
	return content
}
