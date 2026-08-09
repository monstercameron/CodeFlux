package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// lexicalActivationMarkers name a lexical or fused ranking channel.
//
// Matched as substrings rather than as calls, because unlike the vector branch
// there is no existing implementation in the retrieval path whose declarations
// must be tolerated: inside the scanned packages, any occurrence at all is the
// branch being opened.
var lexicalActivationMarkers = []string{
	"bm25",
	"BM25",
	"ReciprocalRank",
	"reciprocalRank",
	"RankFusion",
	"rankFusion",
}

// lexicalGatedPackages are the packages the gate is actually about: the ones
// that decide what a run retrieves before it plans.
//
// Scoped rather than repository-wide, because BM25 is already in production and
// correctly so. internal/coordinator/code_collection_search.go ranks an atom
// browser's results with SQLite FTS5 `bm25(atoms, ...)` for a person who typed
// a query into a search box. Nothing about that reaches eligibility: a person
// reading a list decides what to do with it, and §31's rule is about what a
// machine may put into an agent's context and call applicable.
//
// It is also the standing proof that the technology is available -- FTS5 works
// under modernc.org/sqlite in this repository today, and `atomSchemaStatement`
// creates a virtual table with it. What is gated is the evidence for adding a
// second channel to the pre-work gate, never the availability of a ranking
// function.
var lexicalGatedPackages = []string{
	filepath.Join("internal", "retrieval"),
	filepath.Join("internal", "retrievalgate"),
	filepath.Join("internal", "vectorsearch"),
	filepath.Join("internal", "fingerprint"),
}

// TestEXT003_TheLexicalRetrievalBranchRemainsClosedUntilRecallIsMeasured covers
// EXT-003 and EXT-004.
//
// A machine-generated integration proposal recommended adding BM25 as a second
// retrieval channel and then gating it on a Recall@5 improvement. The gate it
// names cannot currently be evaluated: DeterministicRetrievalRecallMeasurement
// needs human reviewer verdicts over real fallbacks from real runs, no run has
// produced one, and AUDIT-026 already recorded that the measurement reports
// "not answered" rather than a miss rate.
//
// That is the same evidence on which docs/plan.md §0 keeps vector discovery
// closed. A lexical channel added now would re-open, for BM25, exactly the
// branch that was closed for vectors, and would arrive with the same absence of
// evidence -- so it is closed on the same terms and by the same mechanism.
// TestAUDIT026_TheVectorBranchRemainsClosedUntilItsGateIsMeasured is this
// test's sibling and the two are meant to be read together.
//
// The distinction this preserves is not "no new retrieval". It is that a
// retrieval channel is admitted on a measured deficit rather than on the
// plausibility of the idea, which is the whole difference between §31 and a
// feature that seemed reasonable.
func TestEXT003_TheLexicalRetrievalBranchRemainsClosedUntilRecallIsMeasured(t *testing.T) {
	root := repositoryRootForCommandGraph(t)

	openers := scanForLexicalMarkers(root, lexicalGatedPackages)
	if len(openers) > 0 {
		t.Fatalf(
			"a lexical or fused retrieval channel has entered production at %d site(s):\n  %s\n\n"+
				"TODOS.md EXT-003 requires an answerable deterministic-retrieval recall "+
				"window before any second retrieval channel is justified, and AUDIT-026 "+
				"records that the measurement is currently unanswerable because no run has "+
				"produced a reviewer verdict over a real fallback. docs/plan.md §35.6 states "+
				"the same condition. Before this may land, produce that window and record the "+
				"deficit that justifies the channel. If the branch is being opened "+
				"deliberately, update EXT-003, EXT-004, §35.6, and this test together rather "+
				"than deleting this test.",
			len(openers), strings.Join(openers, "\n  "))
	}
}

// scanForLexicalMarkers reports every production occurrence of a lexical
// ranking marker beneath the given repository-relative directories.
func scanForLexicalMarkers(root string, directories []string) []string {
	var found []string
	for _, directory := range directories {
		_ = filepath.WalkDir(filepath.Join(root, directory),
			func(path string, entry os.DirEntry, err error) error {
				if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") {
					return nil
				}
				// Tests may name the mechanism freely; the branch is about what
				// production does. This file is itself the reason that matters:
				// it lists every marker and must not trip over its own list.
				if strings.HasSuffix(path, "_test.go") {
					return nil
				}
				content, readErr := os.ReadFile(path)
				if readErr != nil {
					return nil
				}
				body := string(content)
				for _, marker := range lexicalActivationMarkers {
					if !strings.Contains(body, marker) {
						continue
					}
					relative, _ := filepath.Rel(root, path)
					found = append(found, filepath.ToSlash(relative)+": "+marker)
				}
				return nil
			})
	}
	sort.Strings(found)
	return found
}

// TestEXT003_TheLexicalScanDetectsWhatItClaimsTo keeps the gate above from
// passing vacuously.
//
// A scanner that finds nothing anywhere is indistinguishable from a branch that
// is closed, and the difference is the entire value of the check. Pointed at
// internal/coordinator, which genuinely does rank with FTS5 bm25 for the atom
// browser, it must find that -- so when it reports the retrieval packages clean,
// that is a measurement rather than a silence.
func TestEXT003_TheLexicalScanDetectsWhatItClaimsTo(t *testing.T) {
	root := repositoryRootForCommandGraph(t)

	found := scanForLexicalMarkers(root, []string{filepath.Join("internal", "coordinator")})
	if len(found) == 0 {
		t.Fatal("the lexical marker scan found nothing in internal/coordinator, " +
			"where code_collection_search.go ranks with bm25. Either that search " +
			"was removed -- in which case update this test and the scoping comment " +
			"on lexicalGatedPackages -- or the scan no longer detects anything, " +
			"which would make the gate above meaningless")
	}
	if !strings.Contains(strings.Join(found, "\n"), "code_collection_search.go") {
		t.Fatalf("the scan found %v, but not the atom browser search it is "+
			"calibrated against", found)
	}
}

// TestEXT003_TheDeferralCannotBeLiftedOnAnEmptyWindow pins the reason the
// lexical branch is closed to the same instrument that closes the vector one.
//
// Without this, EXT-003 could be declared satisfied by a measurement that ran
// over no reviewed fallbacks at all and reported a comfortable zero. A zero
// would read as "deterministic retrieval never misses", which is the opposite
// of what an empty window means, and it would open both branches at once.
func TestEXT003_TheDeferralCannotBeLiftedOnAnEmptyWindow(t *testing.T) {
	root := repositoryRootForCommandGraph(t)
	source, err := os.ReadFile(filepath.Join(root,
		"internal", "storage", "memory_retrieval_recall_repository.go"))
	if err != nil {
		t.Fatalf("the recall measurement instrument is missing: %v", err)
	}
	if !strings.Contains(string(source), "ok bool") {
		t.Fatal("MissRate does not report whether it was answerable, so EXT-003 " +
			"could be closed on an empty window and EXT-004 opened on nothing")
	}
}
