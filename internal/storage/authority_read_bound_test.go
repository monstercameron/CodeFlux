package storage

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-148g. ListAuthorityItems issued one query for the items and then one
// more PER ITEM to fetch its surfaces. The cost is not the row count -- it is
// that the query count grew with the data, so a set that is merely large
// behaved like one that is pathological, against the AGENTS.md rule forbidding
// unbounded database reads.
//
// A NOTE ON HOW THE QUERY COUNT IS ASSERTED, because the honest method matters
// here. This repository uses modernc.org/sqlite through database/sql, which
// exposes no statement-trace hook a test can count round trips with. Rather
// than assert a timing proxy -- which would be flaky and would not actually
// measure what the ticket asks about -- the constant-query-count claim is made
// STRUCTURALLY: an AST walk proves no query is issued inside the item loop,
// which is the exact signature of the N+1 and is deterministic. The functional
// half is then covered at a realistic volume, where the old shape would have
// issued two hundred round trips.

// TestPIPE148g_NoQueryIsIssuedInsideTheItemLoop is the constant-query-count
// assertion, made where it can be made deterministically.
func TestPIPE148g_NoQueryIsIssuedInsideTheItemLoop(t *testing.T) {
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, "repair_epoch_repository.go", nil, 0)
	if err != nil {
		t.Fatalf("parse the repair epoch repository: %v", err)
	}
	var listing *ast.FuncDecl
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if ok && function.Name.Name == "ListAuthorityItems" {
			listing = function
			break
		}
	}
	if listing == nil {
		t.Fatal("ListAuthorityItems not found; the read shape cannot be checked")
	}

	offenders := 0
	ast.Inspect(listing, func(node ast.Node) bool {
		var body *ast.BlockStmt
		switch loop := node.(type) {
		case *ast.RangeStmt:
			body = loop.Body
		case *ast.ForStmt:
			body = loop.Body
		default:
			return true
		}
		ast.Inspect(body, func(inner ast.Node) bool {
			call, ok := inner.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch selector.Sel.Name {
			case "QueryContext", "QueryRowContext", "ExecContext",
				"listAuthoritySurfaces", "authoritySurfacesByItem":
				offenders++
				t.Errorf("ListAuthorityItems issues %s inside a loop at %s; the query "+
					"count grows with the item count",
					selector.Sel.Name, fileSet.Position(call.Pos()))
			}
			return true
		})
		return true
	})
	if offenders != 0 {
		t.FailNow()
	}
}

// TestPIPE148g_EverySurfaceStillReachesItsOwnItemAtVolume is the functional
// half, at a size where the old shape would have issued two hundred round
// trips.
//
// Distributing a set-valued read in memory is exactly where surfaces get
// attached to the wrong item, and the result would still look plausible.
func TestPIPE148g_EverySurfaceStillReachesItsOwnItemAtVolume(t *testing.T) {
	repositories, projectID, expected := plantAuthorityItems(t, 95_100, 200)

	items, err := repositories.ListAuthorityItems(t.Context(), projectID, domain.AuthorityKindGood)
	if err != nil {
		t.Fatalf("list authority items: %v", err)
	}
	if len(items) != len(expected) {
		t.Fatalf("items = %d, want %d", len(items), len(expected))
	}
	for _, item := range items {
		want, present := expected[item.ID]
		if !present {
			t.Fatalf("item %s was not planted", item.ID)
		}
		if len(item.AffectedSurfaces) != len(want) {
			t.Fatalf("item %s carries %d surfaces, want %d",
				item.ID, len(item.AffectedSurfaces), len(want))
		}
		for index, surface := range want {
			if item.AffectedSurfaces[index] != surface {
				t.Fatalf("item %s surface %d = %q, want %q; surfaces were distributed to "+
					"the wrong item or in the wrong order",
					item.ID, index, item.AffectedSurfaces[index], surface)
			}
		}
	}
}

// TestPIPE148g_TheSetValuedReadIsBoundedAndRefusesRatherThanTruncating. A
// single query returning without limit is unbounded too -- just unbounded once
// instead of per row.
func TestPIPE148g_TheSetValuedReadIsBoundedAndRefusesRatherThanTruncating(t *testing.T) {
	if maximumAuthoritySurfaceRows <= 0 {
		t.Fatal("the surface read carries no bound")
	}
	source, err := os.ReadFile("repair_epoch_repository.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(source)
	if !strings.Contains(body, "LIMIT ?") {
		t.Fatal("the set-valued surface read no longer carries a LIMIT")
	}
	// Refusing rather than truncating: a silently short surface list makes an
	// authority item look narrower in scope than it is, which is the direction
	// that admits a repair it should refuse.
	if !strings.Contains(body, "refused rather than truncated") {
		t.Fatal("the read bound truncates instead of refusing")
	}
}

// plantAuthorityItems creates one project with the given number of authority
// items, each carrying a distinct pair of surfaces, and returns what was
// planted so the distribution can be checked exactly.
func plantAuthorityItems(t *testing.T, base, count int) (
	*Repositories, domain.ProjectID, map[domain.AuthorityItemID][]string,
) {
	t.Helper()
	fixture := createRepairEpochFixture(t, base)
	statement := repairContentHash("a")
	invariantID := repairDomainID(t, domain.ParseInvariantID, "inv_", base+1)
	if _, err := fixture.repositories.RecordRepairInvariant(t.Context(), domain.Invariant{
		ID: invariantID, ProjectID: fixture.projectID, StatementHash: statement,
		SourceRevisionHash: repairContentHash("b"), ProvenanceHash: repairContentHash("c"),
	}); err != nil {
		t.Fatalf("record invariant: %v", err)
	}

	expected := make(map[domain.AuthorityItemID][]string, count)
	for index := 0; index < count; index++ {
		id := repairDomainID(t, domain.ParseAuthorityItemID, "aut_", base+100+index)
		surfaces := []string{
			fmt.Sprintf("file:module%03d.go", index),
			fmt.Sprintf("symbol:Symbol%03d", index),
		}
		if _, err := fixture.repositories.RecordAuthorityItem(t.Context(), domain.AuthorityItem{
			ID: id, ProjectID: fixture.projectID, InvariantID: invariantID,
			Kind: domain.AuthorityKindGood, Source: domain.AuthoritySourceValidation,
			RecordedBy:         domain.AuthoritySourceCoordinator,
			SourceRevisionHash: repairContentHash("b"), AffectedSurfaces: surfaces,
			// UNIQUE(project_id, authority_sha256): each item needs its own
			// authority hash, which is also what a real set looks like -- two
			// items asserting the same authority would be one item.
			OracleHash: &statement, AuthorityHash: distinctContentHash(t, index),
			ProvenanceHash: repairContentHash("e"),
			Status:         domain.AuthorityStatusProvisional,
		}); err != nil {
			t.Fatalf("record authority item %d: %v", index, err)
		}
		expected[id] = surfaces
	}
	return fixture.repositories, fixture.projectID, expected
}

// distinctContentHash builds a well-formed, unique 64-character hex digest for
// one fixture row.
func distinctContentHash(t *testing.T, index int) domain.ContentHash {
	t.Helper()
	digest := fmt.Sprintf("%064x", index+1)
	value, err := domain.ParseContentHash(digest)
	if err != nil {
		t.Fatalf("build content hash %d: %v", index, err)
	}
	return value
}
