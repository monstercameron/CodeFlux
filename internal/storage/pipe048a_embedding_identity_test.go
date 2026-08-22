package storage

import (
	"context"
	"errors"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-048a covers §7's requirement that every derived vector bind to the
// exact documentation revision, contract hash, repository revision, and
// embedding configuration it was produced under, and that any one of those
// four changing produces a different recorded embedding identity rather than
// silently reusing an old one. These tests exercise
// RecordAtomDocumentationEmbedding and the new
// GetActiveAtomDocumentationEmbedding read path directly against a real
// SQLite database, the way TestGateEvidenceG06* and the surrounding suite
// already do; production wiring of "for each registered atom" is a separate,
// still-gated concern -- see cmd/codeflux-dev/vector_branch_test.go and
// internal/retrieval/recallkey's package doc comment for why calling
// RecordAtomDocumentationEmbedding from a live pipeline stage is not
// authorized until AUDIT-026's deterministic-retrieval recall measurement
// exists; nothing in this file calls it from anywhere but a test.

// mustAdmittedAtomDocumentationRevisionAt is like
// mustAdmittedAtomDocumentationRevision but lets the caller choose the
// source text and the source repository revision independently, so a test
// can hold every other axis fixed while varying exactly one.
func mustAdmittedAtomDocumentationRevisionAt(
	t *testing.T,
	source string,
	atomID domain.AtomID,
	atomVersionNumber uint32,
	contractHash atomdoc.ContractHash,
	sourceRepositoryRevision string,
) atomdoc.DocumentationRevision {
	t.Helper()
	atomVersion, err := atomdoc.NewAtomVersionID(atomID, atomVersionNumber)
	if err != nil {
		t.Fatalf("new atom version id: %v", err)
	}
	result, err := atomdoc.AdmitSourceAtomDocumentation(context.Background(), atomdoc.SourceAdmissionInput{
		Candidate:                mustAtomDocumentationCandidate(t, source),
		AtomID:                   atomID,
		AtomVersion:              atomVersion,
		SourceRepositoryRevision: sourceRepositoryRevision,
		ContractHash:             contractHash,
		DependencyBindings: []atomdoc.DependencyBinding{
			{Name: "inventory-ledger", Version: "v3"},
		},
		RedactionPipeline: mustTestRedactionPipeline(t),
	})
	if err != nil {
		t.Fatalf("admit atom documentation: %v", err)
	}
	if result.Status != atomdoc.AdmissionStatusAdmitted || result.Revision == nil {
		t.Fatalf("admission result = %#v", result)
	}
	return *result.Revision
}

// pipe048aFixture bundles the plumbing every scenario below needs: a project,
// a real admitted documentation revision, and a real embedding model/space
// (an "embedding configuration" in §7's terms) to record a vector against.
type pipe048aFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
}

func newPIPE048aFixture(t *testing.T, seed int) pipe048aFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	return pipe048aFixture{repositories: repositories, projectID: projectID}
}

func (fixture pipe048aFixture) createRevision(t *testing.T, revision atomdoc.DocumentationRevision) AtomDocumentationRevision {
	t.Helper()
	stored, err := fixture.repositories.CreateAtomDocumentationRevision(t.Context(), CreateAtomDocumentationRevision{
		ProjectID: fixture.projectID, Revision: revision,
	})
	if err != nil {
		t.Fatalf("create atom documentation revision: %v", err)
	}
	return stored
}

func (fixture pipe048aFixture) createEmbeddingSpace(t *testing.T, idSuffix string, dimensions int, inputSchemaVersion int) string {
	t.Helper()
	modelID := "pipe048a-model-" + idSuffix
	model, err := fixture.repositories.CreateMemoryEmbeddingModel(t.Context(), CreateMemoryEmbeddingModel{
		ID: modelID, Provider: "test-provider", ModelName: "test-model", ModelVersion: "v" + idSuffix,
		Dimensions: dimensions, NumericEncoding: "float32", Normalization: "l2",
	})
	if err != nil {
		t.Fatalf("create memory embedding model: %v", err)
	}
	space, err := fixture.repositories.CreateMemoryEmbeddingSpace(t.Context(), CreateMemoryEmbeddingSpace{
		ID: "pipe048a-space-" + idSuffix, EmbeddingModelID: model.ID, InputSchemaVersion: inputSchemaVersion,
		ProjectID: fixture.projectID, SecurityScope: "project-local",
	})
	if err != nil {
		t.Fatalf("create memory embedding space: %v", err)
	}
	return space.ID
}

// TestPIPE048a_ActiveEmbeddingRoundTripsAllFourBindings proves the happy
// path: a recorded embedding traces, through GetActiveAtomDocumentationEmbedding,
// back to the exact documentation revision, contract hash, repository
// revision, and embedding configuration §7 requires -- all four, not merely
// the ones convenient to check.
func TestPIPE048a_ActiveEmbeddingRoundTripsAllFourBindings(t *testing.T) {
	fixture := newPIPE048aFixture(t, 48100)
	contractHash := testAtomContractHash(t, 'a')
	repositoryRevision := strings.Repeat("1", 40)
	revision := mustAdmittedAtomDocumentationRevisionAt(
		t, atomDocumentationFixtureSource, testAtomID(t, 48101), 1, contractHash, repositoryRevision,
	)
	stored := fixture.createRevision(t, revision)
	spaceID := fixture.createEmbeddingSpace(t, "roundtrip", 8, 1)

	recorded, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
		ID: "pipe048a-embedding-roundtrip", RevisionID: stored.RevisionID, EmbeddingSpaceID: spaceID,
		SourceContentSHA256: stored.NormalizedInputHash.String(), Vector: []byte{1, 2, 3, 4},
	})
	if err != nil {
		t.Fatalf("record atom documentation embedding: %v", err)
	}

	served, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), stored.RevisionID, spaceID)
	if err != nil {
		t.Fatalf("get active atom documentation embedding: %v", err)
	}
	if served.ID != recorded.ID || served.RevisionID != stored.RevisionID || served.EmbeddingSpaceID != spaceID {
		t.Fatalf("served embedding = %#v, want id/revision/space to match what was recorded", served)
	}

	// (1) documentation revision, (2) contract hash, (3) repository revision:
	// all reached by tracing served.RevisionID back to the immutable row.
	tracedRevision, err := fixture.repositories.GetAtomDocumentationRevision(t.Context(), served.RevisionID)
	if err != nil {
		t.Fatalf("get atom documentation revision: %v", err)
	}
	if tracedRevision.ContractHash != contractHash {
		t.Fatalf("traced contract hash = %v, want %v", tracedRevision.ContractHash, contractHash)
	}
	if tracedRevision.SourceRepositoryRevision != repositoryRevision {
		t.Fatalf("traced repository revision = %q, want %q", tracedRevision.SourceRepositoryRevision, repositoryRevision)
	}
	// (4) embedding configuration: the space id is matched exactly, and its
	// own model/schema-version columns are exactly what createEmbeddingSpace
	// declared.
	modelID, inputSchemaVersion := traceEmbeddingSpaceForTest(t, fixture.repositories, served.EmbeddingSpaceID)
	if modelID != "pipe048a-model-roundtrip" || inputSchemaVersion != 1 {
		t.Fatalf("traced embedding configuration = (%s, %d), want (pipe048a-model-roundtrip, 1)", modelID, inputSchemaVersion)
	}
}

// TestPIPE048a_EmbeddingIdentityChangesWithDocumentationRevision proves that
// two genuinely different documentation contents for the same atom produce
// two distinct, independently servable embedding rows -- the second does not
// silently reuse or overwrite the first.
func TestPIPE048a_EmbeddingIdentityChangesWithDocumentationRevision(t *testing.T) {
	fixture := newPIPE048aFixture(t, 48110)
	atomID := testAtomID(t, 48111)
	contractHash := testAtomContractHash(t, 'b')
	spaceID := fixture.createEmbeddingSpace(t, "docrev", 8, 1)

	original := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
		t, atomDocumentationFixtureSource, atomID, 1, contractHash, strings.Repeat("2", 40),
	))
	reworded := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
		t, gateEvidenceG08RenamedFixtureSource, atomID, 1, contractHash, strings.Repeat("2", 40),
	))
	if original.RevisionID == reworded.RevisionID {
		t.Fatal("differently worded documentation produced the same revision identity")
	}

	embeddingA, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
		ID: "pipe048a-embedding-docrev-a", RevisionID: original.RevisionID, EmbeddingSpaceID: spaceID,
		SourceContentSHA256: original.NormalizedInputHash.String(), Vector: []byte{1},
	})
	if err != nil {
		t.Fatalf("record embedding A: %v", err)
	}
	embeddingB, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
		ID: "pipe048a-embedding-docrev-b", RevisionID: reworded.RevisionID, EmbeddingSpaceID: spaceID,
		SourceContentSHA256: reworded.NormalizedInputHash.String(), Vector: []byte{2},
	})
	if err != nil {
		t.Fatalf("record embedding B: %v", err)
	}
	if embeddingA.ID == embeddingB.ID {
		t.Fatal("two different documentation revisions recorded the same embedding row")
	}

	servedA, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), original.RevisionID, spaceID)
	if err != nil || servedA.ID != embeddingA.ID {
		t.Fatalf("serving revision A = (%#v, %v), want embedding A untouched by B", servedA, err)
	}
	servedB, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), reworded.RevisionID, spaceID)
	if err != nil || servedB.ID != embeddingB.ID {
		t.Fatalf("serving revision B = (%#v, %v), want embedding B untouched by A", servedB, err)
	}
}

// TestPIPE048a_EmbeddingIdentityChangesWithContractHash proves that a
// contract-hash change alone -- everything else about the documentation held
// fixed -- produces a different documentation-revision identity and
// therefore a distinct, independently servable embedding, never a silent
// reuse of the old contract's vector.
func TestPIPE048a_EmbeddingIdentityChangesWithContractHash(t *testing.T) {
	fixture := newPIPE048aFixture(t, 48120)
	atomID := testAtomID(t, 48121)
	repositoryRevision := strings.Repeat("3", 40)
	spaceID := fixture.createEmbeddingSpace(t, "contract", 8, 1)

	oldContract := testAtomContractHash(t, 'c')
	newContract := testAtomContractHash(t, 'd')
	oldRevision := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
		t, atomDocumentationFixtureSource, atomID, 1, oldContract, repositoryRevision,
	))
	newRevision := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
		t, atomDocumentationFixtureSource, atomID, 1, newContract, repositoryRevision,
	))
	if oldRevision.RevisionID == newRevision.RevisionID {
		t.Fatal("two different contract hashes produced the same revision identity")
	}

	if _, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
		ID: "pipe048a-embedding-contract-old", RevisionID: oldRevision.RevisionID, EmbeddingSpaceID: spaceID,
		SourceContentSHA256: oldRevision.NormalizedInputHash.String(), Vector: []byte{5},
	}); err != nil {
		t.Fatalf("record embedding for old contract: %v", err)
	}
	newEmbedding, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
		ID: "pipe048a-embedding-contract-new", RevisionID: newRevision.RevisionID, EmbeddingSpaceID: spaceID,
		SourceContentSHA256: newRevision.NormalizedInputHash.String(), Vector: []byte{6},
	})
	if err != nil {
		t.Fatalf("record embedding for new contract: %v", err)
	}

	served, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), newRevision.RevisionID, spaceID)
	if err != nil || served.ID != newEmbedding.ID {
		t.Fatalf("serving the new-contract revision = (%#v, %v), want the new embedding, not the old one", served, err)
	}
	tracedContractHash, err := fixture.repositories.GetAtomDocumentationRevision(t.Context(), served.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if tracedContractHash.ContractHash != newContract {
		t.Fatalf("served embedding traces to contract hash %v, want %v", tracedContractHash.ContractHash, newContract)
	}
}

// TestPIPE048a_EmbeddingIdentityChangesWithRepositoryRevision proves that an
// embedding correctly distinguishes two documentation revisions that differ
// in the repository revision they were verified at, and never reports one
// revision's repository binding for the other's embedding.
func TestPIPE048a_EmbeddingIdentityChangesWithRepositoryRevision(t *testing.T) {
	fixture := newPIPE048aFixture(t, 48130)
	spaceID := fixture.createEmbeddingSpace(t, "reporev", 8, 1)
	contractHash := testAtomContractHash(t, 'e')

	// The atom-documentation-revision identity is content-addressed over
	// (atom, atom version, schema version, normalized documentation, contract
	// hash) and deliberately does not include the repository revision (an
	// unchanged atom re-verified at a later commit is the same revision, not
	// a new one -- see internal/atomdoc/identity.go's deriveDocumentationRevisionID
	// and CreateAtomDocumentationRevision's idempotent-retry contract). So two
	// revisions that differ ONLY in repository revision cannot both exist;
	// admission is idempotent for identical content, and correctly keeps the
	// original repository revision rather than overwriting it (checked by
	// the second half of this test). To exercise the repository-revision
	// binding as an independent axis, this test uses two different atoms
	// admitted at two different repository revisions and confirms neither
	// embedding's traced binding ever reports the other's revision.
	revisionAtOldCommit := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
		t, atomDocumentationFixtureSource, testAtomID(t, 48131), 1, contractHash, strings.Repeat("7", 40),
	))
	revisionAtNewCommit := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
		t, gateEvidenceG08RenamedFixtureSource, testAtomID(t, 48132), 1, contractHash, strings.Repeat("8", 40),
	))

	embeddingOld, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
		ID: "pipe048a-embedding-reporev-old", RevisionID: revisionAtOldCommit.RevisionID, EmbeddingSpaceID: spaceID,
		SourceContentSHA256: revisionAtOldCommit.NormalizedInputHash.String(), Vector: []byte{7},
	})
	if err != nil {
		t.Fatal(err)
	}
	embeddingNew, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
		ID: "pipe048a-embedding-reporev-new", RevisionID: revisionAtNewCommit.RevisionID, EmbeddingSpaceID: spaceID,
		SourceContentSHA256: revisionAtNewCommit.NormalizedInputHash.String(), Vector: []byte{8},
	})
	if err != nil {
		t.Fatal(err)
	}
	if embeddingOld.ID == embeddingNew.ID {
		t.Fatal("embeddings for two different repository revisions collapsed into one row")
	}

	tracedOld, err := fixture.repositories.GetAtomDocumentationRevision(t.Context(), embeddingOld.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	tracedNew, err := fixture.repositories.GetAtomDocumentationRevision(t.Context(), embeddingNew.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if tracedOld.SourceRepositoryRevision != strings.Repeat("7", 40) {
		t.Fatalf("old embedding traced repository revision = %q, want the old commit", tracedOld.SourceRepositoryRevision)
	}
	if tracedNew.SourceRepositoryRevision != strings.Repeat("8", 40) {
		t.Fatalf("new embedding traced repository revision = %q, want the new commit", tracedNew.SourceRepositoryRevision)
	}

	// Idempotent-retry half: re-admitting byte-identical content at yet
	// another repository revision must NOT silently overwrite the original
	// binding -- it is a no-op that keeps the original repository revision,
	// proving the system never quietly relabels an existing revision's
	// repository binding rather than creating a new identity.
	retried := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
		t, atomDocumentationFixtureSource, testAtomID(t, 48131), 1, contractHash, strings.Repeat("9", 40),
	))
	if retried.RevisionID != revisionAtOldCommit.RevisionID {
		t.Fatalf("retry with identical content produced a different revision identity: %s vs %s", retried.RevisionID, revisionAtOldCommit.RevisionID)
	}
	if retried.SourceRepositoryRevision != strings.Repeat("7", 40) {
		t.Fatalf("idempotent retry silently overwrote the repository revision: got %q, want the original %q",
			retried.SourceRepositoryRevision, strings.Repeat("7", 40))
	}
}

// TestPIPE048a_EmbeddingIdentityChangesWithEmbeddingConfiguration proves that
// the same documentation revision embedded under two different embedding
// configurations (§7's embedding model, dimensions, normalization rule, and
// input-schema version) produces two distinct, independently servable rows,
// never one configuration's vector silently standing in for the other's.
func TestPIPE048a_EmbeddingIdentityChangesWithEmbeddingConfiguration(t *testing.T) {
	fixture := newPIPE048aFixture(t, 48140)
	revision := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
		t, atomDocumentationFixtureSource, testAtomID(t, 48141), 1, testAtomContractHash(t, 'f'), strings.Repeat("a", 40),
	))

	spaceV1 := fixture.createEmbeddingSpace(t, "cfg-v1", 8, 1)
	spaceV2 := fixture.createEmbeddingSpace(t, "cfg-v2", 16, 2)

	embeddingV1, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
		ID: "pipe048a-embedding-cfg-v1", RevisionID: revision.RevisionID, EmbeddingSpaceID: spaceV1,
		SourceContentSHA256: revision.NormalizedInputHash.String(), Vector: []byte{1, 2, 3, 4, 5, 6, 7, 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	embeddingV2, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
		ID: "pipe048a-embedding-cfg-v2", RevisionID: revision.RevisionID, EmbeddingSpaceID: spaceV2,
		SourceContentSHA256: revision.NormalizedInputHash.String(), Vector: []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
	})
	if err != nil {
		t.Fatal(err)
	}
	if embeddingV1.ID == embeddingV2.ID {
		t.Fatal("two different embedding configurations for the same revision collapsed into one row")
	}

	servedV1, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), revision.RevisionID, spaceV1)
	if err != nil || servedV1.ID != embeddingV1.ID {
		t.Fatalf("serving space v1 = (%#v, %v), want embedding v1", servedV1, err)
	}
	servedV2, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), revision.RevisionID, spaceV2)
	if err != nil || servedV2.ID != embeddingV2.ID {
		t.Fatalf("serving space v2 = (%#v, %v), want embedding v2", servedV2, err)
	}

	// Invalidating v1's embedding must never affect v2's: each embedding
	// configuration is an independent binding.
	if err := fixture.repositories.InvalidateAtomDocumentationEmbedding(t.Context(), embeddingV1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), revision.RevisionID, spaceV1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("serving invalidated space v1 error = %v, want ErrNotFound", err)
	}
	stillServedV2, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), revision.RevisionID, spaceV2)
	if err != nil || stillServedV2.ID != embeddingV2.ID {
		t.Fatalf("serving space v2 after v1 invalidated = (%#v, %v), want embedding v2 unaffected", stillServedV2, err)
	}
}

// TestPIPE048a_StaleEmbeddingRefusedRatherThanServed is the refusal-side
// test the storage layer previously had no read path to prove at all:
// GetActiveAtomDocumentationEmbedding must refuse, not merely warn about, a
// vector that has gone stale along either axis this package can make stale
// -- its own explicit invalidation, or a later invalidation of the
// documentation revision it was derived from (which
// InvalidateAtomDocumentationRevision deliberately does not cascade to the
// embedding row itself, per TestGateEvidenceG06_ActiveAtomVectorIsTraceableToAllFiveFacts).
func TestPIPE048a_StaleEmbeddingRefusedRatherThanServed(t *testing.T) {
	fixture := newPIPE048aFixture(t, 48150)
	spaceID := fixture.createEmbeddingSpace(t, "stale", 8, 1)

	t.Run("nonexistent embedding is refused", func(t *testing.T) {
		revision := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
			t, atomDocumentationFixtureSource, testAtomID(t, 48151), 1, testAtomContractHash(t, '1'), strings.Repeat("b", 40),
		))
		if _, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), revision.RevisionID, spaceID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("error = %v, want ErrNotFound", err)
		}
	})

	t.Run("explicitly invalidated embedding is refused", func(t *testing.T) {
		revision := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
			t, atomDocumentationFixtureSource, testAtomID(t, 48152), 1, testAtomContractHash(t, '2'), strings.Repeat("b", 40),
		))
		embedding, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
			ID: "pipe048a-embedding-stale-explicit", RevisionID: revision.RevisionID, EmbeddingSpaceID: spaceID,
			SourceContentSHA256: revision.NormalizedInputHash.String(), Vector: []byte{9},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), revision.RevisionID, spaceID); err != nil {
			t.Fatalf("serving before invalidation: %v", err)
		}
		if err := fixture.repositories.InvalidateAtomDocumentationEmbedding(t.Context(), embedding.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), revision.RevisionID, spaceID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("error after explicit invalidation = %v, want ErrNotFound", err)
		}
	})

	t.Run("embedding whose documentation revision was later invalidated is refused even though the embedding row itself was never touched", func(t *testing.T) {
		revision := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
			t, atomDocumentationFixtureSource, testAtomID(t, 48153), 1, testAtomContractHash(t, '3'), strings.Repeat("b", 40),
		))
		embedding, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
			ID: "pipe048a-embedding-stale-revision", RevisionID: revision.RevisionID, EmbeddingSpaceID: spaceID,
			SourceContentSHA256: revision.NormalizedInputHash.String(), Vector: []byte{10},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := fixture.repositories.InvalidateAtomDocumentationRevision(t.Context(), InvalidateAtomDocumentationRevision{
			RevisionID: revision.RevisionID, Reason: "PIPE-048a: documentation superseded, prove the embedding read path refuses to serve it",
		}); err != nil {
			t.Fatal(err)
		}
		// The embedding row itself is untouched (M21-135 lineage retention).
		var valid bool
		if scanErr := fixture.repositories.database.sql.QueryRowContext(
			t.Context(), `SELECT valid FROM atom_documentation_embeddings WHERE id = ?`, embedding.ID,
		).Scan(&valid); scanErr != nil {
			t.Fatal(scanErr)
		}
		if !valid {
			t.Fatal("invalidating the revision must not itself flip the embedding's own valid column (that would contradict M21-135 lineage retention)")
		}
		// But the serving path must refuse it anyway.
		if _, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), revision.RevisionID, spaceID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("error after revision invalidated = %v, want ErrNotFound", err)
		}
	})

	t.Run("a superseded embedding configuration is never substituted for the one requested", func(t *testing.T) {
		revision := fixture.createRevision(t, mustAdmittedAtomDocumentationRevisionAt(
			t, atomDocumentationFixtureSource, testAtomID(t, 48154), 1, testAtomContractHash(t, '4'), strings.Repeat("b", 40),
		))
		staleSpace := fixture.createEmbeddingSpace(t, "stale-cfg-old", 8, 1)
		currentSpace := fixture.createEmbeddingSpace(t, "stale-cfg-new", 8, 2)
		if _, err := fixture.repositories.RecordAtomDocumentationEmbedding(t.Context(), RecordAtomDocumentationEmbedding{
			ID: "pipe048a-embedding-stale-cfg-old", RevisionID: revision.RevisionID, EmbeddingSpaceID: staleSpace,
			SourceContentSHA256: revision.NormalizedInputHash.String(), Vector: []byte{11},
		}); err != nil {
			t.Fatal(err)
		}
		// No embedding was ever recorded under the current (input-schema v2)
		// configuration. Asking for it must refuse, never silently fall back
		// to the older configuration's vector.
		if _, err := fixture.repositories.GetActiveAtomDocumentationEmbedding(t.Context(), revision.RevisionID, currentSpace); !errors.Is(err, ErrNotFound) {
			t.Fatalf("error requesting the current configuration = %v, want ErrNotFound (no silent fallback to the stale configuration)", err)
		}
	})
}
