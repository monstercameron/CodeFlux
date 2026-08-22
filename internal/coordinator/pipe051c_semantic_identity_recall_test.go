package coordinator

import (
	"context"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/retrieval/recallkey"
)

// pipe051cSemanticVariantSource renders a schema-v1-documented, pure,
// single-parameter/single-result Go function named identifier whose
// Semantics field is semantics and whose function body is body. Every other
// field is declaredAtomComment's minimal filler, so two calls with the same
// identifier and body but different semantics differ in EXACTLY one
// dimension: what the atom is documented to promise.
func pipe051cSemanticVariantSource(identifier, semantics, body string) string {
	comment := strings.Replace(
		declaredAtomComment(identifier, "None: pure atom for this fixture's purposes."),
		"//     Does exactly what its function body does.\n",
		"//     "+semantics+"\n", 1)
	return "package solve\n\n" + comment +
		"func " + identifier + "(input string) string {\n" + body + "\n}\n"
}

// TestPIPE051c_IdenticalShapeAndEffectsWithDifferentSemanticsDoesNotMatch is
// the exact fixture PIPE-051c's own ticket text asks for: two atoms sharing
// a name, a signature, and a declared effect set (an old signature-and-effect
// proxy's entire input), but documented to promise different behavior --
// mirroring the Rung-25 replay finding that surfaced unrelated same-shaped
// implementations, including shortest-path code presented for a
// text-difference task.
//
// Driven end to end through recallKnownAtoms against a real SQLite database,
// not merely at the recallkey unit level: the project's earlier stored work
// is a same-named, same-shaped "Solve" documented as computing a shortest
// graph path; the worktree's own "Solve" is the same name and shape,
// documented as computing a Levenshtein edit distance. A signature-and-effect
// proxy has nothing left to disagree on and would authorize reuse; the exact
// semantic contract identity must refuse it.
func TestPIPE051c_IdenticalShapeAndEffectsWithDifferentSemanticsDoesNotMatch(t *testing.T) {
	shortestPathSource := pipe051cSemanticVariantSource("Solve",
		"Computes the shortest path between two labeled nodes named in the "+
			"input graph, returning the path length as text.",
		"\treturn input")
	editDistanceSource := pipe051cSemanticVariantSource("Solve",
		"Computes the Levenshtein edit distance between two lines of the "+
			"input text, returning the distance as text.",
		"\treturn input")

	// Confirm the fixture actually isolates the one dimension this test
	// claims to isolate, before asking recall anything: same name, same
	// shape, same declared effects and return-error handling -- everything
	// an old signature-and-effect proxy would compare -- and DIFFERENT
	// semantic identity, which only the validated documentation carries.
	shortestPathFunctions, err := parseKnownContracts(shortestPathSource)
	if err != nil || len(shortestPathFunctions) != 1 {
		t.Fatalf("parse shortest-path fixture: functions=%v err=%v", shortestPathFunctions, err)
	}
	editDistanceFunctions, err := parseKnownContracts(editDistanceSource)
	if err != nil || len(editDistanceFunctions) != 1 {
		t.Fatalf("parse edit-distance fixture: functions=%v err=%v", editDistanceFunctions, err)
	}
	shortestPath, editDistance := shortestPathFunctions[0], editDistanceFunctions[0]

	if shortestPath.Name != editDistance.Name {
		t.Fatalf("fixture names differ: %q vs %q", shortestPath.Name, editDistance.Name)
	}
	shortestPathContract := normalizeWantedContract(shortestPath)
	editDistanceContract := normalizeWantedContract(editDistance)
	if shortestPathContract.Shape() != editDistanceContract.Shape() {
		t.Fatalf("fixture shapes differ, so this is not the same-shape case "+
			"PIPE-051c is about: %q vs %q",
			shortestPathContract.Shape(), editDistanceContract.Shape())
	}
	if shortestPathContract.ReturnsError != editDistanceContract.ReturnsError {
		t.Fatal("fixture return-error handling differs")
	}
	if len(shortestPathContract.Effects) != 0 || len(editDistanceContract.Effects) != 0 {
		t.Fatalf("fixtures are not pure: %v / %v",
			shortestPathContract.Effects, editDistanceContract.Effects)
	}
	if shortestPathContract.SemanticIdentity == "" || editDistanceContract.SemanticIdentity == "" {
		t.Fatal("fixture produced no semantic identity; the schema-v1 comment did not validate")
	}
	if shortestPathContract.SemanticIdentity == editDistanceContract.SemanticIdentity {
		t.Fatal("fixture semantic identities agree; this fixture does not isolate a semantic difference")
	}

	// PROOF THAT AN OLD SIGNATURE-AND-EFFECT PROXY WOULD HAVE MATCHED THIS
	// FIXTURE. This does not modify or bypass any production code -- it
	// independently recomputes, from the same NormalizedContract values
	// already asserted equal above, exactly what recallkey.ComputeContractHash
	// would have produced before PIPE-051c added SemanticIdentity to its
	// input: the shape, the return-error flag, and the sorted declared
	// effects, with no semantic term in the hash at all. Both fixtures
	// produce the same v1-shaped digest, which is the defect PIPE-051c's own
	// ticket names -- "the completed PIPE-051 implementation is a useful
	// shape filter but is not the exact semantic contract its wording
	// claims" -- reproduced here as a fixture rather than only asserted in
	// prose.
	proxyDigest := func(contract recallkey.NormalizedContract) string {
		return string(contract.Shape()) + "|" +
			boolString(contract.ReturnsError) + "|" +
			strings.Join(contract.Effects, ",")
	}
	if proxyDigest(shortestPathContract) != proxyDigest(editDistanceContract) {
		t.Fatalf("fixture does not reproduce the old proxy's false match: %q vs %q",
			proxyDigest(shortestPathContract), proxyDigest(editDistanceContract))
	}

	// THE ACTUAL CLAIM: the exact contract hash, which does include semantic
	// identity, disagrees where the proxy above agreed.
	if recallkey.ComputeContractHash(shortestPathContract) ==
		recallkey.ComputeContractHash(editDistanceContract) {
		t.Fatal("exact contract hash matched two atoms with identical shape " +
			"and effects but different documented semantics")
	}

	// End to end, through a real SQLite database: the project's earlier
	// stored work is the shortest-path "Solve"; this run needs the
	// edit-distance "Solve". Recall must not report it reused.
	execution, scope := recallFixture(t)
	storeKnownArtifact(t, execution, scope.projectID, shortestPathSource)
	worktree := recallWorktree(t, editDistanceSource)

	outcome, _ := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	reused, _ := outcome.Evidence["already_in_project"].([]string)
	for _, name := range reused {
		if name == "Solve" {
			t.Fatalf("a same-named, same-shaped, same-effect atom with "+
				"different documented semantics was admitted as reused: %v",
				outcome.Evidence)
		}
	}
	decisions, ok := outcome.Evidence["decisions"].(map[string]recallDecision)
	if !ok {
		t.Fatalf("evidence carries no decision map: %v", outcome.Evidence)
	}
	decision, ok := decisions["Solve"]
	if !ok || decision.Decision != "write" {
		t.Fatalf("expected a write decision for the semantically different "+
			"atom, got %+v", decision)
	}
}

// TestPIPE051c_EmptySemanticIdentityCannotAuthorizeReuse covers the other
// half of PIPE-051c's own wording: "refuse legacy/empty semantic identities
// as reuse authority". A produced function with an ordinary (non-schema-v1)
// comment carries no semantic identity at all -- exactly the shape of a
// pre-PIPE-051c ("migration-era") registry row -- and must never be admitted
// as a reuse candidate merely because its shape and effects agree with
// something already known, driven end to end through recallKnownAtoms.
func TestPIPE051c_EmptySemanticIdentityCannotAuthorizeReuse(t *testing.T) {
	documented := pipe051cSemanticVariantSource("Solve",
		"Computes the shortest path between two labeled nodes.", "\treturn input")
	undocumented := "package solve\n\n" +
		"// Solve has an ordinary comment, not a schema-v1 one.\n" +
		"func Solve(input string) string {\n\treturn input\n}\n"

	execution, scope := recallFixture(t)
	storeKnownArtifact(t, execution, scope.projectID, documented)
	worktree := recallWorktree(t, undocumented)

	outcome, _ := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	decisions, ok := outcome.Evidence["decisions"].(map[string]recallDecision)
	if !ok {
		t.Fatalf("evidence carries no decision map: %v", outcome.Evidence)
	}
	decision, ok := decisions["Solve"]
	if !ok || decision.Decision != "write" {
		t.Fatalf("expected a write decision for an undocumented contract, got %+v", decision)
	}
	if decision.Justification == "" {
		t.Fatal("a write decision must carry a justification")
	}
	// The undocumented "Solve" shares its shape with the documented one
	// stored as prior work (same parameter/result types, both pure), so
	// bindRecallDecisions' justification names the shape-candidate count
	// rather than the empty-semantic-identity reason specifically -- either
	// way, this asserts the claim that actually matters: no validated
	// semantic identity means no contract hash, and no contract hash means
	// no reuse, confirmed directly below rather than by parsing prose.
	if hash := recallkey.ComputeContractHash(normalizeWantedContract(
		producedFunctionFor(t, undocumented, "Solve"))); !hash.IsZero() {
		t.Fatalf("an undocumented function produced a non-zero contract hash: %s", hash.String())
	}
}

// producedFunctionFor parses source and returns the single named function's
// producedFunction, failing the test if it is not found or the source does
// not parse.
func producedFunctionFor(t *testing.T, source, name string) producedFunction {
	t.Helper()
	functions, err := parseKnownContracts(source)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	for _, function := range functions {
		if function.Name == name {
			return function
		}
	}
	t.Fatalf("fixture declares no function named %q", name)
	return producedFunction{}
}

func boolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// TestPIPE051c_TheOldProxyNoLongerAuthorizesReuse is the source-level half
// of PIPE-051c's "old proxy no longer authorizes reuse" requirement: proves
// that ComputeContractHash's exported surface offers no way to authorize a
// match using only shape, return-error handling, and effects -- the old
// proxy's entire input -- without a non-empty SemanticIdentity, which is
// exactly what makes the behavioural fixture above possible in the first
// place rather than merely asserted.
func TestPIPE051c_TheOldProxyNoLongerAuthorizesReuse(t *testing.T) {
	proxyOnly := recallkey.NormalizedContract{
		Parameters: []string{"string"}, Results: []string{"string"},
	}
	if hash := recallkey.ComputeContractHash(proxyOnly); !hash.IsZero() {
		t.Fatalf("a shape/effect-only contract produced a non-zero, "+
			"authorizing contract hash: %s", hash.String())
	}
	// Two shape/effect-only contracts that would have been indistinguishable
	// under the old proxy both collapse to the same zero value, which
	// bindRecallDecisions (agent_stage_recall.go) treats as "never a reuse
	// candidate" -- never looked up in the contract index at all.
	var zero atomdoc.ContractHash
	other := proxyOnly
	other.Effects = []string{"reaches outside its arguments"}
	if recallkey.ComputeContractHash(other) != zero {
		t.Fatalf("a different shape/effect-only contract did not also collapse to zero")
	}
}
