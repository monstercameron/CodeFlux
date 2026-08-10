package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
)

func TestAtomSemanticContractPersistsPrimitiveFactsAndRecomputedProperties(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 7540)
	repositoryID := testRepositoryID(t, 7541)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 7542)
	artifact, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &taskID,
		Type: "generated-source", Path: "normalize.go",
		Content:   []byte("package normalize\nfunc Normalize(value int64) int64 { return value }\n"),
		MediaType: "text/x-go", StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}
	documentation := mustAdmittedAtomDocumentationRevision(
		t, testAtomID(t, 7543), 1, testAtomContractHash(t, 'e'))
	persisted, err := repositories.CreateAtomDocumentationRevision(ctx,
		CreateAtomDocumentationRevision{ProjectID: projectID, Revision: documentation})
	if err != nil {
		t.Fatal(err)
	}
	implementation, err := repositories.RecordAtomImplementation(ctx, RecordAtomImplementation{
		ProjectID: projectID, DocumentationRevisionID: persisted.RevisionID,
		SourceArtifactID: artifact.ID, DeclarationName: "Normalize", Language: "go",
		Implementation: "func Normalize(value int64) int64 { return value }",
	})
	if err != nil {
		t.Fatal(err)
	}

	input := RecordAtomSemanticContract{
		DocumentationRevisionID: persisted.RevisionID, ProjectID: projectID,
		SourceArtifactID: artifact.ID, ImplementationHash: implementation.ImplementationHash,
		Facts: semanticRepositoryFixture(),
	}
	first, err := repositories.RecordAtomSemanticContract(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Contract.Derived.Pure || !first.Contract.Derived.Memoizable ||
		first.Contract.SchemaVersion != atomdoc.SemanticContractSchemaVersion {
		t.Fatalf("derived contract = %#v", first.Contract)
	}
	retried, err := repositories.RecordAtomSemanticContract(ctx, input)
	if err != nil || retried.Contract.FactsHash != first.Contract.FactsHash {
		t.Fatalf("idempotent retry = %#v, %v", retried, err)
	}
	read, found, err := repositories.GetAtomSemanticContract(ctx, persisted.RevisionID)
	if err != nil || !found || read.Contract.Derived != first.Contract.Derived {
		t.Fatalf("read contract = %#v, found=%t, err=%v", read, found, err)
	}
	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE atom_semantic_contracts SET derived_properties_json = '{}' WHERE documentation_revision_id = ?`,
		persisted.RevisionID.String()); err == nil {
		t.Fatal("immutable semantic contract accepted an update")
	}
	changed := input
	changed.Facts.Identity.Purpose = "Normalize one fixed-width signed value."
	if _, err := repositories.RecordAtomSemanticContract(ctx, changed); err == nil {
		t.Fatal("changed primitive facts were accepted under one documentation revision")
	}

	// Simulate disk/adapter corruption behind the immutable write boundary and
	// prove the read path recomputes rather than trusting stored derived JSON.
	if _, err := repositories.database.sql.ExecContext(ctx,
		`DROP TRIGGER atom_semantic_contracts_immutable_update`); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE atom_semantic_contracts SET derived_properties_json = '{}' WHERE documentation_revision_id = ?`,
		persisted.RevisionID.String()); err != nil {
		t.Fatal(err)
	}
	if _, found, err := repositories.GetAtomSemanticContract(ctx, persisted.RevisionID); err == nil || found {
		t.Fatalf("corrupt derived properties were trusted: found=%t err=%v", found, err)
	}
}

func TestAtomSemanticContractMustMatchExactPersistedImplementation(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 7550)
	repositoryID := testRepositoryID(t, 7551)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, 7552)
	artifact, err := repositories.RecordProducedArtifact(ctx, RecordArtifact{
		ProjectID: projectID, RepositoryID: &repositoryID, TaskID: &taskID,
		Type: "generated-source", Path: "atom.go", Content: []byte("package atom\nfunc Atom() {}\n"),
		MediaType: "text/x-go", StorageClass: ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}
	documentation := mustAdmittedAtomDocumentationRevision(
		t, testAtomID(t, 7553), 1, testAtomContractHash(t, 'f'))
	persisted, err := repositories.CreateAtomDocumentationRevision(ctx,
		CreateAtomDocumentationRevision{ProjectID: projectID, Revision: documentation})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.RecordAtomImplementation(ctx, RecordAtomImplementation{
		ProjectID: projectID, DocumentationRevisionID: persisted.RevisionID,
		SourceArtifactID: artifact.ID, DeclarationName: "Atom", Language: "go",
		Implementation: "func Atom() {}",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.RecordAtomSemanticContract(ctx, RecordAtomSemanticContract{
		DocumentationRevisionID: persisted.RevisionID, ProjectID: projectID,
		SourceArtifactID:   artifact.ID,
		ImplementationHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Facts:              semanticRepositoryFixture(),
	}); err == nil {
		t.Fatal("semantic contract accepted a different implementation hash")
	}
}

func semanticRepositoryFixture() atomdoc.SemanticFacts {
	no := func(basis string) atomdoc.Fact {
		return atomdoc.Fact{State: atomdoc.KnowledgeNo, Basis: basis}
	}
	yes := func(basis string) atomdoc.Fact {
		return atomdoc.Fact{State: atomdoc.KnowledgeYes, Basis: basis}
	}
	return atomdoc.SemanticFacts{
		Identity: atomdoc.SemanticIdentity{
			Name: "Normalize", Purpose: "Normalize one signed value.", SemanticDomain: "signed value normalization",
			UseWhen: []string{"canonical signed output is required"}, DoNotUseWhen: []string{"input order must be retained"},
			RetrievalConcepts: []string{"value normalization"},
		},
		Inputs: []atomdoc.InputFact{{
			Name: "value", Type: "int64", Role: "value to normalize", Ownership: "caller owned",
			MutationAllowed: no("int64 is passed by value"), AliasingConstraints: "cannot alias mutable state",
			ValidDomain: "all signed 64-bit integers", SizeConstraints: "fixed width value",
		}},
		Output: atomdoc.OutputFacts{
			Type: "signed 64-bit integer", Ownership: "returned value", AliasesInput: no("value result has no referent"),
			Ordering: "not applicable", CanonicalForm: yes("the specification declares normalized output"),
		},
		Execution: atomdoc.ExecutionFacts{
			Totality: atomdoc.TotalityTotal, Domain: "all signed 64-bit integers",
			Termination: yes("straight-line implementation"),
		},
		Failures: atomdoc.FailureFacts{
			PanicPossible: no("all operations are total"), PartialSuccess: no("there is one returned value"),
			PartialSemantics: "not applicable",
		},
		Effects: atomdoc.EffectFacts{
			InputMutation: no("value input cannot be mutated"), ReceiverReads: no("not a method"),
			ReceiverWrites: no("not a method"), LocalMutation: no("body directly returns its input"),
			FreshAllocation: no("body directly returns its input"),
			GlobalReads:     no("body has no global read"), GlobalWrites: no("body has no global write"),
			Atomicity: "not applicable", Rollback: "not applicable",
		},
		Arithmetic: atomdoc.ArithmeticFacts{NumericDomain: "signed 64-bit integer domain"},
		Portability: atomdoc.PortabilityFacts{
			ArchitectureIndependent: yes("int64 has fixed width"), OSIndependent: yes("no OS operations"),
			EndiannessSensitive: no("no byte representation is observed"),
		},
		Resources: atomdoc.ResourceFacts{
			TimeComplexity: "O(1)", TimeMeasure: "one input value", MemoryComplexity: "O(1)", MemoryMeasure: "one input value",
			AllocationBound: "constant", CopiesInput: no("no aggregate input exists"), RecursionUsed: no("no call occurs"),
			MaximumDepth: "zero", BlockingPossible: no("no blocking operation occurs"),
			UnboundedBehavior: no("straight-line fixed-width computation"), Amplification: "constant output",
		},
		Security: atomdoc.SecurityFacts{
			AcceptsUntrustedInput: yes("every int64 value is admitted"), DenialOfService: no("work is constant"),
		},
		Dependencies: atomdoc.DependencyFacts{LanguageRuntime: "Go language runtime"},
		Substitutability: atomdoc.SubstitutabilityFacts{
			ObservableBehavior: []string{"same signed result"}, EquivalenceRelation: []string{"equal returned value"},
			ReplacementRequires: []string{"same accepted domain"},
		},
	}
}
