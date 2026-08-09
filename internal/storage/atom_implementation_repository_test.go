package storage

import (
	"strings"
	"testing"
)

func TestLAD069AtomImplementationPersistsExactCodeAndProvenance(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6940)
	repositoryID := testRepositoryID(t, 6941)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 6942)
	artifact, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &taskID,
		Type: "generated-source", Path: "distance.go",
		Content:   []byte("package distance\n\nfunc CountEdits(a, b []string) int { return len(a) + len(b) }\n"),
		MediaType: "text/x-go", StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}
	atomID := testAtomID(t, 6943)
	documentation := mustAdmittedAtomDocumentationRevision(
		t, atomID, 1, testAtomContractHash(t, 'b'))
	persistedDocumentation, err := repositories.CreateAtomDocumentationRevision(ctx,
		CreateAtomDocumentationRevision{ProjectID: projectID, Revision: documentation})
	if err != nil {
		t.Fatal(err)
	}

	const implementation = "func CountEdits(a, b []string) int { return len(a) + len(b) }"
	input := RecordAtomImplementation{
		ProjectID:               projectID,
		DocumentationRevisionID: persistedDocumentation.RevisionID,
		SourceArtifactID:        artifact.ID, DeclarationName: "CountEdits",
		Language: "go", Implementation: implementation,
	}
	first, err := repositories.RecordAtomImplementation(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if first.Implementation != implementation || first.DeclarationName != "CountEdits" ||
		first.SourceArtifactID != artifact.ID || first.AtomID != atomID ||
		first.DocumentationRevisionID != persistedDocumentation.RevisionID ||
		len(first.ImplementationHash) != 64 || !strings.HasPrefix(first.ID, "aim_") {
		t.Fatalf("atom implementation = %#v", first)
	}
	retried, err := repositories.RecordAtomImplementation(ctx, input)
	if err != nil || retried.ID != first.ID {
		t.Fatalf("idempotent retry = %#v, %v", retried, err)
	}
	read, err := repositories.GetAtomImplementationByDocumentationRevision(
		ctx, persistedDocumentation.RevisionID)
	if err != nil || read.Implementation != implementation {
		t.Fatalf("read implementation = %#v, %v", read, err)
	}
	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE atom_implementations SET implementation_text = 'tampered' WHERE id = ?`,
		first.ID); err == nil {
		t.Fatal("immutable atom implementation accepted an update")
	}
}

func TestLAD069AtomImplementationCannotCrossProjectBoundary(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectA, repositoryA := testProjectID(t, 6950), testRepositoryID(t, 6951)
	projectB, repositoryB := testProjectID(t, 6952), testRepositoryID(t, 6953)
	mustCreateProjectRepository(t, repositories, projectA, repositoryA)
	mustCreateProjectRepository(t, repositories, projectB, repositoryB)
	taskB := mustCreateArtifactTask(t, repositories, projectB, repositoryB, 6954)
	foreignArtifact, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectB, RepositoryID: &repositoryB, TaskID: &taskB,
		Type: "generated-source", Path: "foreign.go",
		Content:   []byte("package foreign\nfunc Foreign() {}\n"),
		MediaType: "text/x-go", StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}
	documentation := mustAdmittedAtomDocumentationRevision(
		t, testAtomID(t, 6955), 1, testAtomContractHash(t, 'c'))
	persisted, err := repositories.CreateAtomDocumentationRevision(ctx,
		CreateAtomDocumentationRevision{ProjectID: projectA, Revision: documentation})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.RecordAtomImplementation(ctx, RecordAtomImplementation{
		ProjectID: projectA, DocumentationRevisionID: persisted.RevisionID,
		SourceArtifactID: foreignArtifact.ID, DeclarationName: "Foreign",
		Language: "go", Implementation: "func Foreign() {}",
	}); err == nil {
		t.Fatal("cross-project source artifact was accepted")
	}
}
