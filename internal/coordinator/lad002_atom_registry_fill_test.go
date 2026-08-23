package coordinator

import (
	"context"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
)

// TestLAD002_RegisteredRevisionHasAllNineteenDocumentationFieldsPopulated is
// the acceptance criterion LAD-002 names directly: the failure to beat is a
// registry row whose documentation is blank -- PIPE-147m's own closure note
// quotes exactly that shape, `{None:false Reason: Text: Items:[]}` for every
// one of the nineteen fields, on an otherwise-admitted revision. Reachability
// alone (a row exists) does not rule that out; every field has to actually
// carry content or an explained None.
func TestLAD002_RegisteredRevisionHasAllNineteenDocumentationFieldsPopulated(t *testing.T) {
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "identity-fixture-revision"
	worktree := recallWorktree(t, atomRegistrationFixtureSource)

	seedUnitVerificationProvenBy(t, execution, scope, "ReserveFundsForCheckout")
	outcome, registration := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	if !registration.atom.Held {
		t.Fatalf("the atom-registration stage did not hold: %s", registration.atom.Detail)
	}

	revisions, err := execution.repositories.ListAtomDocumentationRevisionsByProject(
		context.Background(), scope.projectID, 10)
	if err != nil {
		t.Fatalf("list atom documentation revisions: %v", err)
	}
	if len(revisions) != 1 {
		t.Fatalf("expected exactly one registered revision, got %d", len(revisions))
	}

	full, err := execution.repositories.GetAtomDocumentationRevision(
		context.Background(), revisions[0].RevisionID)
	if err != nil {
		t.Fatalf("read back full revision: %v", err)
	}

	for _, field := range namedDocumentFields(full.Document) {
		if field.value.IsEmpty() {
			t.Errorf("field %q is empty on an admitted revision: %#v",
				field.label, field.value)
		}
	}
}

// namedField pairs one schema-v1 field with the label a reader would use to
// name it, for a test that must report which of the nineteen is blank rather
// than only that one of them is.
type namedField struct {
	label string
	value atomdoc.Field
}

// namedDocumentFields lists all nineteen schema-v1 fields by name. Written by
// hand rather than by reflection: AGENTS.md fixes both the count and the
// order, and a field added to atomdoc.Document without a matching entry here
// should make this list visibly incomplete in review, not silently skip the
// new field.
func namedDocumentFields(document atomdoc.Document) []namedField {
	return []namedField{
		{"Purpose", document.Purpose},
		{"Use when", document.UseWhen},
		{"Do not use when", document.DoNotUseWhen},
		{"Semantics", document.Semantics},
		{"Inputs", document.Inputs},
		{"Outputs", document.Outputs},
		{"Preconditions", document.Preconditions},
		{"Postconditions", document.Postconditions},
		{"Effects", document.Effects},
		{"Failure semantics", document.FailureSemantics},
		{"Determinism", document.Determinism},
		{"Idempotency and retry", document.IdempotencyAndRetry},
		{"Reconciliation and compensation", document.ReconciliationAndCompensation},
		{"Security and privacy", document.SecurityAndPrivacy},
		{"Dependencies and bindings", document.DependenciesAndBindings},
		{"Complexity and limits", document.ComplexityAndLimits},
		{"Examples", document.Examples},
		{"Verification", document.Verification},
		{"Retrieval concepts", document.RetrievalConcepts},
	}
}

// TestLAD002_DerivedDocumentationAlsoFillsAllNineteenFields proves the same
// thing for the path that actually fills the registry in a live run: the
// nineteen fields deriveAtomDocumentation writes from measured facts (see
// atom_documentation_derive.go), rather than a hand-written fixture comment.
// A derived field going blank would defeat the registry exactly as silently
// as a hand-written one -- deriveAtomDocumentationFromPlan already asserts
// the block attaches and parses, not that every field it wrote survives
// admission with content.
func TestLAD002_DerivedDocumentationAlsoFillsAllNineteenFields(t *testing.T) {
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "derived-fixture-revision"
	worktree := recallWorktree(t, undocumentedAtomSource)

	produced, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("read produced functions: %v", err)
	}
	if _, err := deriveAtomDocumentation(worktree, produced); err != nil {
		t.Fatalf("deriving the schema failed: %v", err)
	}

	seedUnitVerificationProvenBy(t, execution, scope, "AvailableBalance")
	outcome, _ := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}

	revisions, err := execution.repositories.ListAtomDocumentationRevisionsByProject(
		context.Background(), scope.projectID, 10)
	if err != nil || len(revisions) != 1 {
		t.Fatalf("expected exactly one registered revision, got %d (err %v)", len(revisions), err)
	}
	full, err := execution.repositories.GetAtomDocumentationRevision(
		context.Background(), revisions[0].RevisionID)
	if err != nil {
		t.Fatalf("read back full revision: %v", err)
	}
	for _, field := range namedDocumentFields(full.Document) {
		if field.value.IsEmpty() {
			t.Errorf("derived field %q is empty on an admitted revision", field.label)
		}
	}
}

// TestLAD002_UndocumentedAtomRefusalNamesTheReason is the other half of the
// ticket's own framing: "0 of N produced atom(s) reached the registry" told a
// reader that something went wrong without telling them what. A refusal must
// carry a specific, non-generic reason a person can act on.
func TestLAD002_UndocumentedAtomRefusalNamesTheReason(t *testing.T) {
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "identity-fixture-revision"
	worktree := recallWorktree(t, `package reserve

// ReserveFundsForCheckout has an ordinary comment, not a schema-v1 one.
func ReserveFundsForCheckout(amount int) (string, error) {
	return "reservation", nil
}
`)

	seedUnitVerificationProvenBy(t, execution, scope, "ReserveFundsForCheckout")
	_, registration := execution.recallKnownAtoms(context.Background(), scope, worktree)
	reasons, _ := registration.atom.Evidence["refused"].(map[string]string)
	if len(reasons) == 0 {
		t.Fatalf("a refused atom carried no named reason at all: %#v", registration.atom.Evidence)
	}
	const want = "no //codeflux:atom schema-v1 documentation comment is attached to this declaration"
	if reasons["ReserveFundsForCheckout"] != want {
		t.Errorf("refusal reasons = %v, want the specific missing-schema reason", reasons)
	}
}

// TestLAD002_EmptySourceRepositoryRevisionRefusesWithANamedReason covers the
// wave-1 lead named in this ticket: atom-documentation admission refuses an
// empty SourceRepositoryRevision. scope.revision flows straight into
// SourceRepositoryRevision (agent_stage_registration.go's
// prepareProducedDeclaration), and storage.CreateAtomDocumentationRevision
// requires it non-empty (atom_documentation_repository.go's validateBounded).
// In a real run scope.revision is always populated -- resolveScope sets it
// from repository.GitIdentity, which is established at repository creation
// and resynced after every run (task_run_launcher.go) -- so this is not
// expected to fire against a live repository. What has to be true regardless
// is that if it ever did, admission fails loudly with a named reason rather
// than the atom silently vanishing from "N of N registered": a fully
// documented, otherwise-admissible atom must still be refused, and refused
// legibly, when its scope carries no repository revision.
func TestLAD002_EmptySourceRepositoryRevisionRefusesWithANamedReason(t *testing.T) {
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	// Deliberately left empty: scope.revision defaults to "" from recallFixture.
	worktree := recallWorktree(t, atomRegistrationFixtureSource)

	seedUnitVerificationProvenBy(t, execution, scope, "ReserveFundsForCheckout")
	_, registration := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if registration.atom.Held {
		t.Fatalf("registration held with an empty SourceRepositoryRevision: %s",
			registration.atom.Detail)
	}
	reasons, _ := registration.atom.Evidence["refused"].(map[string]string)
	if len(reasons) == 0 {
		t.Fatalf("refused with no named reason at all: %#v", registration.atom.Evidence)
	}
	found := false
	for _, reason := range reasons {
		if strings.Contains(strings.ToLower(reason), "source repository revision") {
			found = true
		}
	}
	if !found {
		t.Errorf("refusal reasons = %v, want one naming the empty source "+
			"repository revision rather than a generic failure", reasons)
	}

	revisions, err := execution.repositories.ListAtomDocumentationRevisionsByProject(
		context.Background(), scope.projectID, 10)
	if err != nil {
		t.Fatalf("list atom documentation revisions: %v", err)
	}
	if len(revisions) != 0 {
		t.Fatalf("a refused atom was nonetheless persisted: %d row(s)", len(revisions))
	}
}
