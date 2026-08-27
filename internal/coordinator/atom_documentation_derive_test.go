package coordinator

import (
	"context"
	"strings"
	"testing"
)

// undocumentedAtomSource is an atom worth registering that carries no schema.
//
// Pure, takes an argument, returns a value: it passes worthAdmitting, which is
// the population the registry is for. What it does not have is nineteen fields
// of documentation, which is the state every atom every run of this session has
// produced arrived in.
const undocumentedAtomSource = `package reserve

// AvailableBalance returns what is left of a balance after holds are taken off.
func AvailableBalance(balance int, holds []int) (int, error) {
	if balance < 0 {
		return 0, errNegativeBalance
	}
	available := balance
	for _, hold := range holds {
		available -= hold
	}
	return available, nil
}

var errNegativeBalance = errorString("balance must not be negative")

type errorString string

func (message errorString) Error() string { return string(message) }
`

// TestADerivedSchemaReachesTheRegistry is the acceptance criterion for the
// whole compounding-effort thesis: a produced atom, documented from measured
// facts rather than by asking a model, ends up as a row a later run can find.
//
// Every run of this session recorded "0 of N produced atom(s) carried schema-v1
// //codeflux:atom documentation", atom_names held zero rows, and every recall
// searched an empty project. The documentation was the missing link, and asking
// the model for it cost attempts and competed with the delivery gates.
func TestADerivedSchemaReachesTheRegistry(t *testing.T) {
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "abc123def456"
	worktree := recallWorktree(t, undocumentedAtomSource)

	produced, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("the produced source could not be parsed: %v", err)
	}
	// Nothing carries documentation yet, which is the state this exists for.
	if missing := atomsWithoutRegistrableDocumentation(worktree, produced); len(missing) == 0 {
		t.Fatal("the fixture already carries documentation, so this proves nothing")
	}

	documented, err := deriveAtomDocumentation(worktree, produced)
	if err != nil {
		t.Fatalf("deriving the schema failed: %v", err)
	}
	if documented == 0 {
		t.Fatal("no atom was documented, so nothing can be registered")
	}

	// The file must still be Go. Enrichment that breaks the program is worse
	// than no enrichment: a registry row is not worth a working program.
	reparsed, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("the documented source no longer parses: %v", err)
	}
	if len(reparsed) != len(produced) {
		t.Errorf("documenting changed the function count from %d to %d",
			len(produced), len(reparsed))
	}
	if remaining := atomsWithoutRegistrableDocumentation(worktree, reparsed); len(remaining) > 0 {
		t.Errorf("these atoms are still undocumented after deriving: %v", remaining)
	}

	seedUnitVerificationProvenBy(t, execution, scope, "AvailableBalance")
	outcome, registration := execution.recallKnownAtoms(
		context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	if registered, _ := outcome.Evidence["atoms_registered"].(int); registered == 0 {
		t.Fatalf("nothing was registered from a documented atom (detail: %s)",
			registration.atom.Detail)
	}
	// The stage must say so too. Recording it as skipped is how a registry that
	// never filled went unnoticed for a whole session.
	if !registration.atom.Held {
		t.Errorf("the atom-registration stage did not hold: %s",
			registration.atom.Detail)
	}

	revisions, err := execution.repositories.ListAtomDocumentationRevisionsByProject(
		context.Background(), scope.projectID, 10)
	if err != nil {
		t.Fatalf("the registry could not be read: %v", err)
	}
	if len(revisions) == 0 {
		t.Fatal("the registry holds no documentation revision, so a later run " +
			"searching this project would find nothing")
	}
}

func TestDerivedContractsCoverStatefulVoidAndComposedDeclarations(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/contracts\n\ngo 1.26.0\n",
		"cache.go": `package cache
import "fmt"
type cache struct { values map[string]string }
func New(capacity int) (*cache, error) {
	if capacity <= 0 { return nil, fmt.Errorf("capacity must be positive") }
	return &cache{values: map[string]string{}}, nil
}

func (c *cache) Put(key, value string) { c.values[key] = value }
func (c *cache) Get(key string) (string, bool) { value, ok := c.values[key]; return value, ok }
func process(c *cache, key, value string) string { c.Put(key, value); got, _ := c.Get(key); return got }
func main() {}
`,
	})
	produced, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Get", "New", "process"}
	if missing := declarationsWithoutSemanticDocumentation(worktree, produced); strings.Join(missing, ",") != strings.Join(want, ",") {
		t.Fatalf("contract population = %v, want %v", missing, want)
	}
	if documented, deriveErr := deriveAtomDocumentation(worktree, produced); deriveErr != nil || documented != len(want) {
		t.Fatalf("derive contracts = %d, %v", documented, deriveErr)
	}
	reparsed, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if missing := declarationsWithoutSemanticDocumentation(worktree, reparsed); len(missing) != 0 {
		t.Fatalf("mechanical enrichment left contract debt: %v", missing)
	}
	if outcome := describeContracts(worktree); !outcome.Held {
		t.Fatalf("contract gate did not accept enriched declarations: %s", outcome.Detail)
	}
}

func TestImportedSelectorDoesNotBecomeARecursiveLocalDependency(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/contracts\n\ngo 1.26.0\n",
		"cache.go": `package cache
import "container/list"
type Cache struct { order *list.List }
func New() *Cache { return &Cache{order: list.New()} }
`,
	})
	produced, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(produced) != 1 || len(produced[0].Calls) != 0 {
		t.Fatalf("list.New became a local call graph edge: %+v", produced)
	}
	if _, err := deriveAtomDocumentation(worktree, produced); err != nil {
		t.Fatal(err)
	}
	if missing := declarationsWithoutSemanticDocumentation(worktree, produced); len(missing) != 0 {
		t.Fatalf("non-registrable constructor created contract debt: %v", missing)
	}
}

func TestR36ClassifierIdentityDrivesContracts(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/diff\n\ngo 1.26.0\n",
		"main.go": `package main
import "io"
func editDistance(first, second string) int { return len(first) + len(second) }
func readBlocks(reader io.Reader) ([][]string, error) { return nil, nil }
func run(reader io.Reader, writer io.Writer) error {
	blocks, err := readBlocks(reader)
	if err != nil { return err }
	_, err = writer.Write([]byte(string(rune(editDistance("", string(rune(len(blocks))))))))
	return err
}
func main() {}
`,
	})
	produced, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	atoms, molecules := atomsAndMolecules(produced)
	if got := nonMainFunctionNames(atoms); strings.Join(got, ",") != "editDistance,readBlocks" {
		t.Fatalf("classified atoms = %v", got)
	}
	if got := nonMainFunctionNames(molecules); strings.Join(got, ",") != "run" {
		t.Fatalf("classified molecules = %v", got)
	}
	if missing := declarationsWithoutSemanticDocumentation(worktree, produced); strings.Join(missing, ",") != "editDistance,readBlocks,run" {
		t.Fatalf("contract identities = %v", missing)
	}
	if count, deriveErr := deriveAtomDocumentation(worktree, produced); deriveErr != nil || count != 3 {
		t.Fatalf("documented %d classified declarations: %v", count, deriveErr)
	}
	declared, err := declaredContracts(worktree, []string{"main.go"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"editDistance", "readBlocks", "run"} {
		if _, ok := declared[name]; !ok {
			t.Errorf("classified declaration %s has no source contract", name)
		}
	}
	reparsed, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range reparsed {
		if function.Name != "main" && function.SemanticIdentity == "" {
			t.Fatalf("classified declaration %s has no contract identity after enrichment", function.Name)
		}
	}
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "r36-identity"
	// PIPE-151bg: registration is fail-closed on absent verification
	// evidence, so this fixture -- like every other registration fixture --
	// seeds satisfied verification rows naming the classified declarations.
	// The test's claim is unchanged: classifier identity carries all the way
	// into both registries.
	seedUnitVerificationProvenBy(t, execution, scope, "editDistance", "readBlocks", "run")
	_, registration := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if !registration.atom.Held || !registration.molecule.Held {
		t.Fatalf("classification did not reach both registries: atom=%s molecule=%s",
			registration.atom.Detail, registration.molecule.Detail)
	}
}

func nonMainFunctionNames(functions []producedFunction) []string {
	var names []string
	for _, function := range functions {
		if function.Name != "main" {
			names = append(names, function.Name)
		}
	}
	return names
}

// TestADerivedSchemaCarriesTheFactsTheRunMeasured checks the fields are answers
// rather than headings.
//
// A schema whose every field reads "None" is a row that satisfies registration
// and helps nobody: the point of the retrieval-concepts field in particular is
// that a later task searches it, and a later task does not search for the name
// whoever wrote it happened to choose.
func TestADerivedSchemaCarriesTheFactsTheRunMeasured(t *testing.T) {
	atom := producedFunction{
		Name:         "AvailableBalance",
		Parameters:   []string{"int", "[]int"},
		Results:      []string{"int", "error"},
		ReturnsError: true,
		Pure:         true,
		LoopDepth:    1,
		Branches:     1,
	}
	comment := atomSchemaComment(atom)
	for _, wanted := range []string{
		"//codeflux:atom",
		"Codeflux atom documentation (schema v1):",
		"[]int",                           // the input types, from the signature
		"deterministic",                   // from purity
		"returned as an error",            // from ReturnsError
		"linear in the size of its input", // from LoopDepth
	} {
		if !strings.Contains(comment, wanted) {
			t.Errorf("the derived schema never says %q:\n%s", wanted, comment)
		}
	}
	// Nineteen fields, all of them present. A schema missing one is refused by
	// the parser, and being refused for a reason nobody can see is exactly the
	// failure that kept the registry empty.
	fields := 0
	for _, line := range strings.Split(comment, "\n") {
		trimmed := strings.TrimPrefix(line, "//   ")
		if trimmed != line && trimmed != "" &&
			trimmed[0] >= 'A' && trimmed[0] <= 'Z' {
			fields++
		}
	}
	if fields != 19 {
		t.Errorf("the derived schema carries %d field(s), wanted 19", fields)
	}
}

// TestTheSchemaSaysUnknownRatherThanGuessing covers the claims rung 5's
// generated documentation made and could not support.
//
// A function handed an io.Reader is "pure" by the effect analysis — it reaches
// nothing outside its arguments — and calling it twice does not give the same
// answer, because the reader is consumed. A body with no loop that calls a JSON
// decoder is not constant time. Both were written confidently and both were
// false, which is worse than an empty field: a later run reuses on that basis.
func TestTheSchemaSaysUnknownRatherThanGuessing(t *testing.T) {
	reader := producedFunction{
		Name:         "readEntries",
		Parameters:   []string{"io.Reader"},
		Results:      []string{"[]entry", "error"},
		ReturnsError: true,
		Pure:         true,
		Effects:      []string{"json.NewDecoder"},
	}
	comment := atomSchemaComment(reader)
	for _, mustNotSay := range []string{
		"the same arguments give the same results",
		"safe to retry",
		"constant in the size of its input",
	} {
		if strings.Contains(comment, mustNotSay) {
			t.Errorf("the schema claims %q of a function reading a stream:\n%s",
				mustNotSay, comment)
		}
	}
	for _, mustSay := range []string{
		"consumed as it is read",
		"the first call consumed it",
		"dominated by what it calls",
	} {
		if !strings.Contains(comment, mustSay) {
			t.Errorf("the schema does not say %q:\n%s", mustSay, comment)
		}
	}

	// A genuinely pure function keeps its confident answers: the point is
	// accuracy, not timidity.
	pure := producedFunction{
		Name: "add", Parameters: []string{"int", "int"},
		Results: []string{"int"}, Pure: true,
	}
	confident := atomSchemaComment(pure)
	if !strings.Contains(confident, "the same arguments give the same results") {
		t.Errorf("a genuinely deterministic function was hedged:\n%s", confident)
	}
}

// TestVerificationDoesNotOverclaim keeps the acceptance examples describing the
// command they actually exercise.
func TestVerificationDoesNotOverclaim(t *testing.T) {
	comment := atomSchemaComment(producedFunction{
		Name: "parse", Parameters: []string{"string"}, Results: []string{"int"},
	})
	if !strings.Contains(comment, "properties of the whole command") {
		t.Errorf("the schema presents whole-command evidence as if it verified "+
			"this function alone:\n%s", comment)
	}
}
