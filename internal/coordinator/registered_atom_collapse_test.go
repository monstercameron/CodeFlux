package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// TestRegisteredAtomsCollapseToOneRowPerAtom is the defect a live ladder
// database exposed in the browser.
//
// ListRegisteredAtoms emitted one row per DOCUMENTATION REVISION and called
// the result registered atoms. An atom is re-documented every time a run
// refines its own output, so a project holding four atoms across seven
// admitted revisions drew seven rows: one atom three times, another twice,
// every duplicate carrying the same identity and a different promise, with
// nothing marking which was current.
func TestRegisteredAtomsCollapseToOneRowPerAtom(t *testing.T) {
	first := collapseTestAtomID(t)
	second := collapseTestAtomID(t)
	base := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)

	// Newest-first, which is the order the store returns.
	collapsed := currentAtomDocumentation([]storage.AtomDocumentationRevision{
		collapseTestRevision(t, first, "rev-first-newest", base.Add(3*time.Minute)),
		collapseTestRevision(t, second, "rev-second-newest", base.Add(2*time.Minute)),
		collapseTestRevision(t, first, "rev-first-middle", base.Add(time.Minute)),
		collapseTestRevision(t, first, "rev-first-oldest", base),
	})

	if len(collapsed) != 2 {
		t.Fatalf("collapsed to %d entries, want 2 atoms from 4 revisions", len(collapsed))
	}
	if collapsed[0].revision.AtomID != first || collapsed[1].revision.AtomID != second {
		t.Fatalf("input order was not preserved: %v then %v",
			collapsed[0].revision.AtomID, collapsed[1].revision.AtomID)
	}
	if got := collapsed[0].revision.RevisionID; got != collapseTestRevisionID(t, "rev-first-newest") {
		t.Fatalf("the surviving revision is %q, want the newest "+
			"(rev-first-newest = %q); a superseded revision presented as "+
			"current is worse than none, because nothing marks it as history",
			got, collapseTestRevisionID(t, "rev-first-newest"))
	}
	if collapsed[0].count != 3 || collapsed[1].count != 1 {
		t.Fatalf("revision counts = %d and %d, want 3 and 1",
			collapsed[0].count, collapsed[1].count)
	}
}

// TestTheNewestRevisionWinsRegardlessOfInputOrder: the store's ordering clause
// lives in another file, and a listing whose correctness depends on it breaks
// silently the day that clause is tuned.
func TestTheNewestRevisionWinsRegardlessOfInputOrder(t *testing.T) {
	atomID := collapseTestAtomID(t)
	base := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)

	for _, ordering := range []struct {
		name      string
		revisions []storage.AtomDocumentationRevision
	}{
		{"newest first", []storage.AtomDocumentationRevision{
			collapseTestRevision(t, atomID, "newest", base.Add(time.Minute)),
			collapseTestRevision(t, atomID, "oldest", base),
		}},
		{"oldest first", []storage.AtomDocumentationRevision{
			collapseTestRevision(t, atomID, "oldest", base),
			collapseTestRevision(t, atomID, "newest", base.Add(time.Minute)),
		}},
	} {
		t.Run(ordering.name, func(t *testing.T) {
			collapsed := currentAtomDocumentation(ordering.revisions)
			if len(collapsed) != 1 {
				t.Fatalf("collapsed to %d entries, want 1", len(collapsed))
			}
			if got := collapsed[0].revision.RevisionID; got != collapseTestRevisionID(t, "newest") {
				t.Fatalf("kept %q, want the newest revision (%q)",
					got, collapseTestRevisionID(t, "newest"))
			}
		})
	}
}

// TestRevisionsRecordedInTheSameInstantCollapseDeterministically.
//
// Two revisions written in the same microsecond have no real order, and
// picking whichever the map happened to yield would make the surface answer
// differently on identical data -- the same nondeterminism FE-001 removed from
// the front door.
func TestRevisionsRecordedInTheSameInstantCollapseDeterministically(t *testing.T) {
	atomID := collapseTestAtomID(t)
	instant := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)

	forward := currentAtomDocumentation([]storage.AtomDocumentationRevision{
		collapseTestRevision(t, atomID, "aaa", instant),
		collapseTestRevision(t, atomID, "zzz", instant),
	})
	reverse := currentAtomDocumentation([]storage.AtomDocumentationRevision{
		collapseTestRevision(t, atomID, "zzz", instant),
		collapseTestRevision(t, atomID, "aaa", instant),
	})
	if len(forward) != 1 || len(reverse) != 1 {
		t.Fatalf("collapsed to %d and %d entries, want 1 each", len(forward), len(reverse))
	}
	if forward[0].revision.RevisionID != reverse[0].revision.RevisionID {
		t.Fatalf("the same two revisions collapsed to %q one way and %q the "+
			"other", forward[0].revision.RevisionID, reverse[0].revision.RevisionID)
	}
}

// TestAnEmptyRevisionListCollapsesToNothing guards the boundary: a project with
// no documented atoms must report none rather than one empty row.
func TestAnEmptyRevisionListCollapsesToNothing(t *testing.T) {
	if got := currentAtomDocumentation(nil); len(got) != 0 {
		t.Fatalf("an empty revision list collapsed to %d entries", len(got))
	}
}

func collapseTestAtomID(t *testing.T) domain.AtomID {
	t.Helper()
	id, err := domain.NewAtomID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// collapseTestRevision builds only the fields the collapse reads. It is
// deliberately not a full admission: what is under test is the choice between
// revisions, and an admission fixture here would test atomdoc instead.
func collapseTestRevision(
	t *testing.T,
	atomID domain.AtomID,
	revisionID string,
	createdAt time.Time,
) storage.AtomDocumentationRevision {
	t.Helper()
	return storage.AtomDocumentationRevision{
		AtomID:     atomID,
		RevisionID: collapseTestRevisionID(t, revisionID),
		CreatedAt:  createdAt,
	}
}

// collapseTestRevisionID turns a readable label into a canonical revision
// identity, so a failure names "newest" rather than sixty-four hex characters.
//
// The mapping is a hash of the label, which keeps the identities canonical
// while leaving the ordering tie-break checkable: two labels give two
// identities, and the same label always gives the same one.
func collapseTestRevisionID(t *testing.T, label string) atomdoc.DocumentationRevisionID {
	t.Helper()
	digest := sha256.Sum256([]byte("collapse-test:" + label))
	id, err := atomdoc.ParseDocumentationRevisionID("adr_" + hex.EncodeToString(digest[:]))
	if err != nil {
		t.Fatal(err)
	}
	return id
}
