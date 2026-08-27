package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

// PIPE-171v3. Adversarial tests for PIPE-169a's virtual output store.

// TestPIPE171v3_ARefMustNotBeDerivableFromAnotherOutputsIdentity attacks the
// derived ref itself.
//
// newVirtualOutputRef joins run, kind, name and content digest with NUL bytes
// and hashes the result, but nothing rejects a NUL inside kind or name. The
// delimiter is therefore forgeable: ("report\x00alpha", "beta") and
// ("report", "alpha\x00beta") hash the same bytes and produce the same ref.
//
// The consequence is the exact failure the store exists to prevent. The second
// output's INSERT hits ON CONFLICT (ref) DO NOTHING, so no row is written for
// it -- and PutVirtualOutput still returns nil and a ref. The producer is told
// its export is durable; what the ref resolves to is a different output, under
// a different name, that the producer never asked for. "An export must not
// silently vanish" is the file's own headline claim.
func TestPIPE171v3_ARefMustNotBeDerivableFromAnotherOutputsIdentity(t *testing.T) {
	fixture := newVirtualOutputFixture(t, 1710)
	content := []byte("bytes shared by both identities")

	first, err := fixture.repositories.PutVirtualOutput(t.Context(), PutVirtualOutput{
		ProjectID: fixture.projectID, RunID: fixture.runID,
		Kind: "report\x00alpha", Name: "beta", Content: content,
		StorageClass: ArtifactPermanentEvidence,
	})
	second, secondErr := fixture.repositories.PutVirtualOutput(
		t.Context(), PutVirtualOutput{
			ProjectID: fixture.projectID, RunID: fixture.runID,
			Kind: "report", Name: "alpha\x00beta", Content: content,
			StorageClass: ArtifactPermanentEvidence,
		})

	// Refusing either identity is a correct outcome: a name whose bytes can
	// impersonate a different name has no business in a derived handle. What
	// is not correct is accepting both and storing one.
	if err != nil && secondErr != nil {
		return
	}
	if err == nil && secondErr == nil && first == second {
		t.Fatalf("two distinct outputs were given the same ref %s; the second "+
			"was reported durable and never stored", first)
	}
	listed, listErr := fixture.repositories.ListVirtualOutputs(
		t.Context(), fixture.runID, "")
	if listErr != nil {
		t.Fatal(listErr)
	}
	accepted := 0
	if err == nil {
		accepted++
	}
	if secondErr == nil {
		accepted++
	}
	if len(listed) != accepted {
		t.Fatalf("%d outputs were accepted but %d rows exist: an accepted "+
			"export was silently dropped", accepted, len(listed))
	}
}

// TestPIPE171v3_AnUnstorableNameIsRefusedByThisStoreNotByASchemaDeepBelowIt
// is the same validation gap seen from the caller's side.
//
// A name beginning with a NUL passes validatePutVirtualOutput -- NUL is not
// whitespace, and the byte length is non-zero -- and then fails four layers
// down against the artifacts table's own repository_relative_path CHECK, since
// SQLite's length() stops at the NUL and reports zero. The caller gets a
// constraint error naming a column it has never heard of, and the failure
// rolls back a batch transaction shared with unrelated writers.
func TestPIPE171v3_AnUnstorableNameIsRefusedByThisStoreNotByASchemaDeepBelowIt(
	t *testing.T,
) {
	fixture := newVirtualOutputFixture(t, 1720)
	_, err := fixture.repositories.PutVirtualOutput(t.Context(), PutVirtualOutput{
		ProjectID: fixture.projectID, RunID: fixture.runID,
		Kind: "run-report", Name: "\x00hidden", Content: []byte("x"),
		StorageClass: ArtifactPermanentEvidence,
	})
	if err == nil {
		t.Fatal("a name SQLite measures as empty was accepted")
	}
	if strings.Contains(err.Error(), "repository_relative_path") ||
		strings.Contains(err.Error(), "CHECK constraint") {
		t.Fatalf("the name was refused by a schema four layers down rather "+
			"than by this store's own validation: %v", err)
	}
	if !strings.Contains(err.Error(), "name") {
		t.Errorf("the refusal does not name the field at fault: %v", err)
	}
}

// TestPIPE171v3_AnExportHandedOverIsDurableEvenIfItsCallerWalksAway is the
// store's central promise under the one condition that breaks it.
//
// PutVirtualOutput's write closure runs inside a batch transaction shared with
// other callers, and it carries the caller's own context into every statement
// it runs there. A context cancelled after the record is queued therefore does
// not merely stop this caller waiting: it fails the statement and rolls back
// the whole batch. The export is lost, unrelated records are lost with it, and
// EnqueueAwaitable's comment -- "the record stays queued and will still be
// written" -- is false.
//
// The ref is recomputed rather than returned, which exercises the other claim
// the derivation makes: a caller that lost the ref can rebuild it from facts it
// still holds.
func TestPIPE171v3_AnExportHandedOverIsDurableEvenIfItsCallerWalksAway(
	t *testing.T,
) {
	fixture := newVirtualOutputFixture(t, 1730)
	content := []byte("the export the caller stopped waiting for")
	digest := sha256.Sum256(content)
	expected := newVirtualOutputRef(
		fixture.runID, "run-report", "walked-away.txt",
		hex.EncodeToString(digest[:]))

	writer := fixture.repositories.database.Writer()

	// An innocent bystander, batched alongside the export below. It has no
	// relationship to the caller that walks away, and rolling it back is the
	// collateral half of the same defect: the export's statements carried a
	// cancellable context into a transaction shared with strangers.
	if _, err := fixture.repositories.database.sql.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS queued_writer_probe (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			payload TEXT NOT NULL
		) STRICT`); err != nil {
		t.Fatal(err)
	}
	accepted := writer.Stats().Accepted
	if !writer.EnqueueObservational(probeWrite("innocent-bystander")) {
		t.Fatal("the bystanding record was refused")
	}

	cancellable, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := fixture.repositories.PutVirtualOutput(cancellable, PutVirtualOutput{
			ProjectID: fixture.projectID, RunID: fixture.runID,
			Kind: "run-report", Name: "walked-away.txt", Content: content,
			StorageClass: ArtifactPermanentEvidence,
		})
		done <- err
	}()
	pipe171v3WaitForAccepted(t, writer, accepted+2)
	cancel()
	<-done

	deadline := time.Now().Add(15 * time.Second)
	var stored VirtualOutput
	var err error
	for time.Now().Before(deadline) {
		stored, err = fixture.repositories.GetVirtualOutput(
			context.Background(), expected)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrVirtualOutputNotFound) {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("the export was accepted onto the queue and then lost when "+
			"its caller stopped waiting: %v", err)
	}
	if !bytes.Equal(stored.Content, content) {
		t.Fatalf("the stored export does not match what was handed over: %q",
			stored.Content)
	}
	var bystanders int
	if err := fixture.repositories.database.sql.QueryRowContext(
		context.Background(),
		`SELECT COUNT(*) FROM queued_writer_probe`).Scan(&bystanders); err != nil {
		t.Fatal(err)
	}
	if bystanders != 1 {
		t.Fatalf("an unrelated observational record batched alongside the "+
			"export was rolled back when the export's caller walked away "+
			"(%d rows)", bystanders)
	}
}
