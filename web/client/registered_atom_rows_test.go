package main

import (
	"strings"
	"testing"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
)

// TestTwoRowsNeverShareOneSelectionKey is the bug that actually misinformed
// somebody, seen from the client side.
//
// A registered row's key is its atom identity, and registeredAtomDetail returns
// the FIRST row whose key matches. When the listing carried an atom once per
// documentation revision, three rows shared one key: clicking the third showed
// the first's documentation, confidently and with nothing to indicate it. A
// person reading "sortedWordCounts takes map[string]int and returns
// []wordCount" was shown "Order word frequency records consistently."
//
// The server collapses its own duplicates now. This is the client refusing to
// render one anyway, because a list must not contain two controls that select
// as one while promising different things -- and because the client cannot
// verify that every server it talks to has the fix.
func TestTwoRowsNeverShareOneSelectionKey(t *testing.T) {
	identity := "atm_019fe288-c3fe-7f17-9ffe-4e190b86f3f9"
	answer := appendRegisteredAtoms(atomCollectionAnswer{},
		&codefluxv1.ListRegisteredAtomsResponse{
			Atoms: []*codefluxv1.RegisteredAtomView{
				{AtomId: identity, Purpose: "Order word frequency records consistently."},
				{AtomId: identity, Purpose: "Convert word counts into consistently ordered records."},
				{AtomId: identity, Purpose: "sortedWordCounts takes map[string]int and returns []wordCount."},
			},
		})

	if len(answer.Rows) != 1 {
		t.Fatalf("one atom produced %d rows; those are its documentation "+
			"revisions, not %d atoms", len(answer.Rows), len(answer.Rows))
	}
	if answer.Admitted != 1 {
		t.Fatalf("admitted count = %d, want 1", answer.Admitted)
	}
	// The first is kept, which is the current revision: the server orders
	// newest-first and collapses, so the first row a client sees is the one it
	// should show.
	if got := answer.Rows[0].MatchedPromise; got != "Order word frequency records consistently." {
		t.Fatalf("kept the promise %q, want the first (current) one", got)
	}

	// And the detail for that key is the row that is actually in the list.
	detail := registeredAtomDetail(answer, answer.Rows[0].Key)
	if detail.Row.MatchedPromise != answer.Rows[0].MatchedPromise {
		t.Fatalf("the detail shows %q while the row promises %q",
			detail.Row.MatchedPromise, answer.Rows[0].MatchedPromise)
	}
}

// TestEveryRowsDetailIsItsOwn is the general property, checked across rows
// rather than on the first.
//
// A lookup that returns the first match is right for the first row by
// accident. Only asking every row can tell a correct lookup from a lucky one.
func TestEveryRowsDetailIsItsOwn(t *testing.T) {
	answer := appendRegisteredAtoms(atomCollectionAnswer{},
		&codefluxv1.ListRegisteredAtomsResponse{
			Atoms: []*codefluxv1.RegisteredAtomView{
				{AtomId: "atm_019fe288-c3fe-7f17-9ffe-4e190b86f3f9", Purpose: "Order word frequency records consistently."},
				{AtomId: "atm_019fe29b-f411-7ae3-8490-25a4cfcb6eaa", Purpose: "Count whitespace-separated words deterministically."},
				{AtomId: "atm_019fe2a8-3c54-7e01-9c69-2fc2806891e8", Purpose: "Aggregate record amounts by name."},
			},
		})
	if len(answer.Rows) != 3 {
		t.Fatalf("three distinct atoms produced %d rows", len(answer.Rows))
	}
	for _, row := range answer.Rows {
		detail := registeredAtomDetail(answer, row.Key)
		if detail.Row.Identity != row.Identity {
			t.Fatalf("selecting %s showed %s", row.Identity, detail.Row.Identity)
		}
		if detail.OpeningSentence != row.MatchedPromise {
			t.Fatalf("selecting %s showed the promise %q, want its own %q",
				row.Identity, detail.OpeningSentence, row.MatchedPromise)
		}
	}
}

// TestAnUnnamedAtomIsSaidToBeUnnamed.
//
// The code that builds these rows carried a comment promising that an atom
// documented but never named is "shown by its identity and said to be unnamed,
// rather than silently given the identity as a name". It did the first half and
// wrote the second into Problem -- a field the detail pane renders only for a
// REFUSED declaration, and a registered atom is admitted by definition. The
// note was unreachable, so the surface did precisely what the comment beside it
// said it would not.
func TestAnUnnamedAtomIsSaidToBeUnnamed(t *testing.T) {
	identity := "atm_019fe288-c3fe-7f17-9ffe-4e190b86f3f9"
	answer := appendRegisteredAtoms(atomCollectionAnswer{},
		&codefluxv1.ListRegisteredAtomsResponse{
			Atoms: []*codefluxv1.RegisteredAtomView{
				{AtomId: identity, Purpose: "Order word frequency records consistently."},
			},
		})
	if len(answer.Rows) != 1 {
		t.Fatalf("shaped %d rows, want 1", len(answer.Rows))
	}
	row := answer.Rows[0]
	if !row.Unnamed {
		t.Fatal("an atom with no name was not marked unnamed, so its identity " +
			"reads as a name with nothing saying otherwise")
	}
	if row.Name != identity {
		t.Fatalf("name = %q, want the identity as the only thing there is to show",
			row.Name)
	}
	if row.Identity != identity {
		t.Fatalf("identity = %q, want %q", row.Identity, identity)
	}

	// A named atom is not marked, or the badge would appear on every row and
	// stop meaning anything.
	named := appendRegisteredAtoms(atomCollectionAnswer{},
		&codefluxv1.ListRegisteredAtomsResponse{
			Atoms: []*codefluxv1.RegisteredAtomView{{
				AtomId: identity, Name: "OrderWordFrequencyRecordsConsistently",
				Purpose: "Order word frequency records consistently.",
			}},
		})
	if named.Rows[0].Unnamed {
		t.Fatal("a named atom was marked unnamed")
	}
	if named.Rows[0].Name != "OrderWordFrequencyRecordsConsistently" {
		t.Fatalf("name = %q, want the recorded name", named.Rows[0].Name)
	}
}

// TestTheRevisionCountReachesTheRow keeps collapsing from hiding history.
//
// A project that recorded seven revisions across four atoms now draws four
// rows. Without the count, three revisions vanish with nothing to say they
// existed, and somebody comparing the page to the database finds a discrepancy
// they cannot explain.
func TestTheRevisionCountReachesTheRow(t *testing.T) {
	answer := appendRegisteredAtoms(atomCollectionAnswer{},
		&codefluxv1.ListRegisteredAtomsResponse{
			Atoms: []*codefluxv1.RegisteredAtomView{
				{AtomId: "atm_019fe288-c3fe-7f17-9ffe-4e190b86f3f9", RevisionCount: 3},
				{AtomId: "atm_019fe29b-f411-7ae3-8490-25a4cfcb6eaa", RevisionCount: 1},
			},
		})
	if len(answer.Rows) != 2 {
		t.Fatalf("shaped %d rows, want 2", len(answer.Rows))
	}
	if answer.Rows[0].RevisionCount != 3 || answer.Rows[1].RevisionCount != 1 {
		t.Fatalf("revision counts = %d and %d, want 3 and 1",
			answer.Rows[0].RevisionCount, answer.Rows[1].RevisionCount)
	}
}

// TestARowWithNoIdentityIsDropped: a row that cannot be addressed cannot be
// selected, so offering it offers a control that always fails.
func TestARowWithNoIdentityIsDropped(t *testing.T) {
	answer := appendRegisteredAtoms(atomCollectionAnswer{},
		&codefluxv1.ListRegisteredAtomsResponse{
			Atoms: []*codefluxv1.RegisteredAtomView{
				{AtomId: "", Purpose: "nowhere"},
				{AtomId: "atm_019fe288-c3fe-7f17-9ffe-4e190b86f3f9", Purpose: "somewhere"},
			},
		})
	if len(answer.Rows) != 1 {
		t.Fatalf("shaped %d rows, want the identity-less one dropped", len(answer.Rows))
	}
	if !strings.Contains(answer.Rows[0].Key, "atm_019fe288") {
		t.Fatalf("kept the wrong row: %q", answer.Rows[0].Key)
	}
}

func TestRegisteredAtomInspectionShowsDatabaseImplementation(t *testing.T) {
	identity := "atm_019fe288-c3fe-7f17-9ffe-4e190b86f3f9"
	answer := appendRegisteredAtoms(atomCollectionAnswer{},
		&codefluxv1.ListRegisteredAtomsResponse{Atoms: []*codefluxv1.RegisteredAtomView{{
			AtomId: identity, Purpose: "Reserve funds for a checkout.",
		}}})
	detail := inspectedRegisteredAtomDetail(answer, answer.Rows[0].Key,
		&codefluxv1.InspectRegisteredAtomResponse{
			Atom: &codefluxv1.RegisteredAtomView{AtomId: identity},
			Implementation: &codefluxv1.AtomImplementationView{
				DeclarationName: "ReserveFunds", Language: "go",
				Source: &codefluxv1.RedactedText{Value: "func ReserveFunds() error { return nil }"},
			},
		})
	if detail.Source != "func ReserveFunds() error { return nil }" {
		t.Fatalf("source = %q", detail.Source)
	}
	if detail.Row.Name != "ReserveFunds" || detail.Row.Unnamed {
		t.Fatalf("implementation declaration did not supply the readable fallback: %+v", detail.Row)
	}
}
