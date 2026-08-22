package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE120_AnEmptyWorktreeClassifiesAsEmptyProgram is the greenfield case:
// a worktree with no pre-existing Go source is the one shape docs/plan.md's
// original "fails against an empty program" claim is actually true of.
func TestPIPE120_AnEmptyWorktreeClassifiesAsEmptyProgram(t *testing.T) {
	worktree := writeWorktree(t, nil)
	scope := classifyAcceptanceOracleScope(worktree)
	if scope != OracleScopeEmptyProgram {
		t.Fatalf("scope = %q, want %q", scope, OracleScopeEmptyProgram)
	}
	description := scope.baselineDescription()
	if !strings.Contains(description, "empty program") {
		t.Errorf("description does not say empty program: %q", description)
	}
	if strings.Contains(description, "base revision") {
		t.Errorf("the empty-program description names a base revision it "+
			"is not entitled to claim: %q", description)
	}
}

// TestPIPE120_ASubstantialPreExistingRepositoryClassifiesAsRepositoryBaseRevision
// reuses the PIPE-116 fixture -- twelve-plus pre-existing declarations across
// three files -- so this is not a one-file toy case: it is a genuinely
// populated repository, and the restated claim has to hold against real
// pre-existing content, not a stand-in for it.
func TestPIPE120_ASubstantialPreExistingRepositoryClassifiesAsRepositoryBaseRevision(t *testing.T) {
	worktree := t.TempDir()
	copyFixtureTree(t,
		filepath.Join("testdata", "pipe116_substantial_repository"), worktree)

	scope := classifyAcceptanceOracleScope(worktree)
	if scope != OracleScopeRepository {
		t.Fatalf("scope = %q, want %q", scope, OracleScopeRepository)
	}
	description := scope.baselineDescription()
	if !strings.Contains(description, "base revision") {
		t.Errorf("description does not say base revision: %q", description)
	}
	if strings.Contains(description, "empty program") {
		t.Errorf("a populated repository's description claims to be an "+
			"empty program: %q", description)
	}
}

// TestPIPE120_TheOracleRefusesAnExampleAlreadyTrueOfASubstantialRepository is
// the behavioural half of PIPE-120's restated claim, run against the real
// checkAcceptanceOracle gate rather than only against the classifier: a
// named-test example naming TestSum, which already passes at this
// repository's base revision because Sum's pre-existing implementation is
// already correct, must be refused -- and the refusal has to be checked
// against the repository's real content, since there is no "empty program"
// for a request naming an existing test in an existing package to fail
// against.
func TestPIPE120_TheOracleRefusesAnExampleAlreadyTrueOfASubstantialRepository(t *testing.T) {
	worktree := t.TempDir()
	copyFixtureTree(t,
		filepath.Join("testdata", "pipe116_substantial_repository"), worktree)

	requirement := "Rewrite Sum to use a different accumulation strategy.\n\n" +
		"<<<ACCEPTANCE\ntest: TestSum\n>>>"
	examples := parseAcceptanceExamples(requirement)
	if len(examples) != 0 {
		t.Fatalf("the named-test form must not also parse as a command example, got %d", len(examples))
	}
	if named := parseNamedTestExamples(requirement); len(named) != 1 {
		t.Fatalf("%d named-test example(s) parsed, want 1", len(named))
	}

	execution := &AgentExecution{settings: pipeline.DefaultSettings()}
	outcome := execution.checkAcceptanceOracle(
		t.Context(), worktree, requirement, examples)

	if outcome.Held {
		t.Fatalf("the oracle accepted an example (TestSum) that already "+
			"passes against this repository's own pre-existing base "+
			"revision: %s", outcome.Detail)
	}
	if outcome.Skipped {
		t.Fatalf("the oracle skipped an example that was actually runnable "+
			"against real pre-existing content: %s", outcome.Detail)
	}
	if scope, _ := outcome.Evidence["oracle_scope"].(string); scope != string(OracleScopeRepository) {
		t.Errorf("evidence oracle_scope = %q, want %q", scope, OracleScopeRepository)
	}
	description, _ := outcome.Evidence["oracle_baseline_description"].(string)
	if !strings.Contains(description, "base revision") {
		t.Errorf("the recorded baseline description does not name the base "+
			"revision for a repository task: %q", description)
	}
}

// TestPIPE120_TheOracleAcceptsAnExampleThatGenuinelyFailsAgainstTheSameRepository
// is the contrasting good path against the identical, substantial base
// revision: a named test that does not exist yet fails, which is what proves
// the example discriminates.
func TestPIPE120_TheOracleAcceptsAnExampleThatGenuinelyFailsAgainstTheSameRepository(t *testing.T) {
	worktree := t.TempDir()
	copyFixtureTree(t,
		filepath.Join("testdata", "pipe116_substantial_repository"), worktree)

	requirement := "Add a Subtract function to numeric.go.\n\n" +
		"<<<ACCEPTANCE\ntest: TestSubtractDoesNotYetExist\n>>>"
	examples := parseAcceptanceExamples(requirement)

	execution := &AgentExecution{settings: pipeline.DefaultSettings()}
	outcome := execution.checkAcceptanceOracle(
		t.Context(), worktree, requirement, examples)

	if !outcome.Held {
		t.Fatalf("the oracle did not hold for an example that genuinely "+
			"fails against this repository's real base revision: %s", outcome.Detail)
	}
	if scope, _ := outcome.Evidence["oracle_scope"].(string); scope != string(OracleScopeRepository) {
		t.Errorf("evidence oracle_scope = %q, want %q", scope, OracleScopeRepository)
	}
}

// TestPIPE120_GreenfieldWorktreeStillUsesTheEmptyProgramRule proves the two
// paths are distinguished on purpose rather than by accident: the same
// gate, run against a worktree that genuinely has nothing in it, still
// records the empty-program scope and still behaves the way it always did --
// PIPE-120 restates the repository case, it does not change the greenfield
// one.
func TestPIPE120_GreenfieldWorktreeStillUsesTheEmptyProgramRule(t *testing.T) {
	worktree := writeWorktree(t, nil)
	requirement := "Create cmd/echo/main.go that prints hello.\n\n" +
		"<<<ACCEPTANCE\nexpected:\nhello\n>>>"
	examples := parseAcceptanceExamples(requirement)

	execution := &AgentExecution{settings: pipeline.DefaultSettings()}
	outcome := execution.checkAcceptanceOracle(
		t.Context(), worktree, requirement, examples)

	if !outcome.Held {
		t.Fatalf("a genuinely empty worktree stopped discriminating: %s", outcome.Detail)
	}
	if scope, _ := outcome.Evidence["oracle_scope"].(string); scope != string(OracleScopeEmptyProgram) {
		t.Errorf("evidence oracle_scope = %q, want %q", scope, OracleScopeEmptyProgram)
	}
}

// TestPIPE120_TheEmptyProgramComparisonIsNeverUsedForRepositoryWork is the
// source-level scan test PIPE-120 explicitly allows as evidence alongside a
// behavioural one: checkAcceptanceOracle must hand checkAcceptance the exact
// worktree parameter it was given, for every path through the function, and
// must never fabricate a second, synthetic empty directory to compare a
// repository-scoped example against instead. A scan over the function's own
// source text is what actually proves "provably no longer used" -- a
// behavioural test can only prove the observed outcome was correct, not that
// no code path exists that could have taken the other one.
func TestPIPE120_TheEmptyProgramComparisonIsNeverUsedForRepositoryWork(t *testing.T) {
	source, err := os.ReadFile("agent_acceptance.go")
	if err != nil {
		t.Fatalf("reading agent_acceptance.go: %v", err)
	}
	body := functionBodySource(t, string(source), "func (execution *AgentExecution) checkAcceptanceOracle(")

	forbidden := []string{
		"MkdirTemp", "TempDir()", "os.Mkdir", // a fabricated stand-in directory
	}
	for _, needle := range forbidden {
		if strings.Contains(body, needle) {
			t.Errorf("checkAcceptanceOracle's source contains %q, which "+
				"suggests it may compare against something other than the "+
				"real worktree it was handed", needle)
		}
	}
	if strings.Count(body, "checkAcceptance(ctx, worktree, requirement, examples)") != 1 {
		t.Fatal("checkAcceptanceOracle no longer forwards the exact " +
			"worktree parameter it received to checkAcceptance exactly once; " +
			"this is the discriminator that proves no empty-program stand-in " +
			"is substituted for repository work")
	}
}

// functionBodySource extracts the brace-balanced body of the first function
// in source whose signature starts with the given prefix, for a
// source-level scan bounded to one function rather than the whole file.
func functionBodySource(t *testing.T, source, signaturePrefix string) string {
	t.Helper()
	start := strings.Index(source, signaturePrefix)
	if start < 0 {
		t.Fatalf("function signature %q not found", signaturePrefix)
	}
	openBrace := strings.Index(source[start:], "{")
	if openBrace < 0 {
		t.Fatalf("no opening brace found after %q", signaturePrefix)
	}
	openBrace += start
	depth := 0
	for index := openBrace; index < len(source); index++ {
		switch source[index] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return source[openBrace : index+1]
			}
		}
	}
	t.Fatal("unbalanced braces scanning function body")
	return ""
}
