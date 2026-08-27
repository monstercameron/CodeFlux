package coordinator

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// --- PIPE-095: checks are selected from task risk, and (to the extent this
// package can answer them without an upstream call-site change) effect
// types and dependency changes too. ---

// pipe095SignalFixture is testedNamesFixture with a controllable dependency
// manifest: initializeCoordinatorGitRepository commits a baseline go.mod, and
// this only rewrites it when touchDependencyManifest is true, so a test can
// build a worktree where git status genuinely reports no change to go.mod --
// something testedNamesFixture itself cannot produce, because it
// unconditionally overwrites go.mod with the fixture's own module line.
func pipe095SignalFixture(
	t *testing.T, files map[string]string, touchDependencyManifest bool,
) string {
	t.Helper()
	worktree := t.TempDir()
	initializeCoordinatorGitRepository(t, worktree)
	for name, content := range files {
		path := filepath.Join(worktree, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if touchDependencyManifest {
		if err := os.WriteFile(
			filepath.Join(worktree, "go.mod"),
			[]byte("module codeflux.test/workspace\n\ngo 1.26.0\n\nrequire example.com/dep v1.0.0\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
	}
	return worktree
}

const securitySensitiveSourceFile = `package lib

import "os/exec"

func RunIt() error {
	return exec.Command("echo", "hi").Run()
}
`

const ordinarySourceFile = `package lib

func Add(a, b int) int {
	return a + b
}
`

// TestPIPE095_SelectAdversarialChecksFromSignals_TableDriven is the table
// PIPE-095 asks for, across every risk level this package recognises,
// crossed with the two additional selectors this package can answer:
// dependency changes and effect types (security classification, to the
// extent effectPackages tracks it). "Changed obligation categories" is not
// in this table because nothing upstream computes it -- see this file's own
// selectAdversarialChecksFromSignals doc comment.
func TestPIPE095_SelectAdversarialChecksFromSignals_TableDriven(t *testing.T) {
	cases := []struct {
		name            string
		risk            domain.RiskLevel
		files           map[string]string
		touchDependency bool
		wantMutation    bool
	}{
		{
			"routine, nothing risky: cheapest selection applies",
			domain.RiskLevelRoutine, map[string]string{"lib.go": ordinarySourceFile}, false, false,
		},
		{
			"routine, dependency changed: gates the costly check on",
			domain.RiskLevelRoutine, map[string]string{"lib.go": ordinarySourceFile}, true, true,
		},
		{
			"routine, security-sensitive effect: gates the costly check on",
			domain.RiskLevelRoutine, map[string]string{"lib.go": securitySensitiveSourceFile}, false, true,
		},
		{
			"routine, both signals present: still on",
			domain.RiskLevelRoutine, map[string]string{"lib.go": securitySensitiveSourceFile}, true, true,
		},
		{
			"elevated, nothing risky: risk alone already requires it",
			domain.RiskLevelElevated, map[string]string{"lib.go": ordinarySourceFile}, false, true,
		},
		{
			"protected, nothing risky: risk alone already requires it",
			domain.RiskLevelProtected, map[string]string{"lib.go": ordinarySourceFile}, false, true,
		},
		{
			"unset risk, nothing risky: fails closed to the widest policy",
			domain.RiskLevel(""), map[string]string{"lib.go": ordinarySourceFile}, false, true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			worktree := pipe095SignalFixture(t, testCase.files, testCase.touchDependency)
			plan := selectAdversarialChecksFromSignals(worktree, testCase.risk)
			if plan.MutationAnalysis != testCase.wantMutation {
				t.Errorf("MutationAnalysis = %v, want %v",
					plan.MutationAnalysis, testCase.wantMutation)
			}
		})
	}
}

// TestPIPE095_DependencyManifestChanged is the discrimination proof for
// dependencyManifestChanged directly: it must distinguish an untouched go.mod
// from one git actually reports different, and must not be satisfied by an
// unrelated new file.
func TestPIPE095_DependencyManifestChanged(t *testing.T) {
	t.Run("untouched go.mod is not reported changed", func(t *testing.T) {
		worktree := pipe095SignalFixture(t, map[string]string{"lib.go": ordinarySourceFile}, false)
		changed, err := dependencyManifestChanged(worktree)
		if err != nil {
			t.Fatalf("dependencyManifestChanged: %v", err)
		}
		if changed {
			t.Error("changed = true, want false: go.mod was never touched")
		}
	})
	t.Run("a rewritten go.mod is reported changed", func(t *testing.T) {
		worktree := pipe095SignalFixture(t, map[string]string{"lib.go": ordinarySourceFile}, true)
		changed, err := dependencyManifestChanged(worktree)
		if err != nil {
			t.Fatalf("dependencyManifestChanged: %v", err)
		}
		if !changed {
			t.Error("changed = false, want true: go.mod was rewritten")
		}
	})
	t.Run("a new go.sum is reported changed", func(t *testing.T) {
		worktree := pipe095SignalFixture(t, map[string]string{
			"lib.go": ordinarySourceFile,
			"go.sum": "example.com/dep v1.0.0 h1:aaaa=\n",
		}, false)
		changed, err := dependencyManifestChanged(worktree)
		if err != nil {
			t.Fatalf("dependencyManifestChanged: %v", err)
		}
		if !changed {
			t.Error("changed = false, want true: go.sum is a new file")
		}
	})
	t.Run("an unrelated new file is not reported changed", func(t *testing.T) {
		worktree := pipe095SignalFixture(t, map[string]string{
			"lib.go":    ordinarySourceFile,
			"README.md": "notes\n",
		}, false)
		changed, err := dependencyManifestChanged(worktree)
		if err != nil {
			t.Fatalf("dependencyManifestChanged: %v", err)
		}
		if changed {
			t.Error("changed = true, want false: nothing named a dependency manifest changed")
		}
	})
	t.Run("a worktree git cannot read fails rather than reporting false", func(t *testing.T) {
		notAGitRepository := t.TempDir()
		_, err := dependencyManifestChanged(notAGitRepository)
		if err == nil {
			t.Error("dependencyManifestChanged returned no error for a non-repository " +
				"path; a caller cannot distinguish that from a genuine 'nothing changed'")
		}
	})
}

// TestPIPE095_EffectsAreSecuritySensitive is the discrimination proof for the
// effect-type signal directly: only the curated security-relevant prefixes
// trigger it, and an unrelated effect does not.
func TestPIPE095_EffectsAreSecuritySensitive(t *testing.T) {
	cases := []struct {
		name      string
		functions []producedFunction
		want      bool
	}{
		{"no functions", nil, false},
		{"an ordinary effect", []producedFunction{{Effects: []string{"fmt.Println"}}}, false},
		{"process execution", []producedFunction{{Effects: []string{"os/exec.Command"}}}, true},
		{"outbound network", []producedFunction{{Effects: []string{"net/http.Get"}}}, true},
		{
			"security-relevant effect on the second function",
			[]producedFunction{
				{Effects: []string{"fmt.Println"}},
				{Effects: []string{"os/exec.LookPath"}},
			}, true,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := effectsAreSecuritySensitive(testCase.functions); got != testCase.want {
				t.Errorf("effectsAreSecuritySensitive(%+v) = %v, want %v",
					testCase.functions, got, testCase.want)
			}
		})
	}
}

// TestPIPE095_SelectAdversarialChecksFromSignals_FailsClosedOnSignalReadFailure
// extends the "unknown risk fails closed" property PIPE-095 already proves
// for selectAdversarialChecks (the {"", true} case in this file's original
// table) to a signal read that itself fails: a worktree git cannot read
// still selects the costly check for routine risk, rather than silently
// falling back to the cheap selection because the extra signal could not be
// established.
func TestPIPE095_SelectAdversarialChecksFromSignals_FailsClosedOnSignalReadFailure(t *testing.T) {
	notAGitRepository := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(notAGitRepository, "go.mod"),
		[]byte("module codeflux.test/nogit\n\ngo 1.26.0\n"), 0o600,
	); err != nil {
		t.Fatal(err)
	}
	plan := selectAdversarialChecksFromSignals(notAGitRepository, domain.RiskLevelRoutine)
	if !plan.MutationAnalysis {
		t.Error("MutationAnalysis = false, want true: a signal that could not be " +
			"read must fail toward the more thorough selection, not the cheaper one")
	}
}

// TestPIPE095_ScopeRiskLevelReachesTheReviewCallSite is a source-level scan
// (the ticket's own words: "a source-level scan that it is no longer
// dropped") proving that the risk the run resolved actually arrives at the
// checks the review selects, in the real source rather than in a test double.
//
// Four facts, and it takes four because the call site is no longer one hop.
// agentScope must store task.RiskLevel; agent_execution.go must pass
// scope.riskLevel to the review; the wrapper that call now names must forward
// the risk to the selector; and the risk-blind call this ticket names as the
// defect must not have come back.
//
// PINNED TO THE NAME THE CALL SITE USES TODAY, and it has moved once already.
// PIPE-094 renamed the call from reviewAdversariallyForRisk to
// reviewAdversariallyForRiskJudged, which passes the finders' evidence through
// the critic's judgement instead of returning it as the verdict. This scan did
// not follow the rename and failed on every run afterwards, reporting a
// dropped risk level that was never dropped -- the risk still travelled, one
// wrapper further down. That is why the third assertion exists: a scan of
// agent_execution.go alone now proves one hop less than it used to, so the
// hop the rename introduced is checked at its own source.
//
// A future rename of this call is expected to update the pin here. Confirm the
// whole chain before doing so: agent_execution.go -> the wrapper named at the
// call site -> reviewAdversariallyForRisk -> selectAdversarialChecks(risk).
func TestPIPE095_ScopeRiskLevelReachesTheReviewCallSite(t *testing.T) {
	source, err := os.ReadFile("agent_execution.go")
	if err != nil {
		t.Fatalf("could not read agent_execution.go for the source scan: %v", err)
	}
	text := string(source)

	if !strings.Contains(text, "riskLevel: task.RiskLevel,") {
		t.Error("agent_execution.go no longer resolves agentScope.riskLevel from " +
			"task.RiskLevel; the risk this scan looks for reaching the review call " +
			"would not actually be the task's risk")
	}

	callSite := regexp.MustCompile(
		`reviewAdversariallyForRiskJudged\(\s*ctx,\s*scope\.worktree,\s*scope\.riskLevel\s*\)`)
	if !callSite.MatchString(text) {
		t.Error("agent_execution.go does not call reviewAdversariallyForRiskJudged " +
			"with scope.riskLevel: the risk level the run already resolved is being " +
			"dropped before it reaches the review, which is exactly what PIPE-095 " +
			"names as the defect. If the call was renamed rather than deprived of " +
			"its risk, update the pin in this test and re-check the chain down to " +
			"selectAdversarialChecks")
	}

	// The hop the PIPE-094 rename introduced. Without this, the call site could
	// name a wrapper that accepts a risk level and quietly discards it, and the
	// scan above would still be satisfied.
	wrapper, err := os.ReadFile("pipe094_critic_evidence.go")
	if err != nil {
		t.Fatalf("could not read pipe094_critic_evidence.go for the source scan: %v", err)
	}
	forwarded := regexp.MustCompile(
		`reviewAdversariallyForRisk\(\s*ctx,\s*worktree,\s*risk\s*\)`)
	if !forwarded.MatchString(string(wrapper)) {
		t.Error("reviewAdversariallyForRiskJudged does not forward its risk argument " +
			"to reviewAdversariallyForRisk; the call site passes scope.riskLevel into " +
			"a wrapper that then selects checks without it, so the risk reaches the " +
			"review in name only")
	}

	riskBlindCallSite := regexp.MustCompile(
		`reviewAdversarially\(\s*ctx,\s*scope\.worktree\s*\)`)
	if riskBlindCallSite.MatchString(text) {
		t.Error("agent_execution.go still calls a risk-blind reviewAdversarially(ctx, " +
			"scope.worktree); the risk-selected call site should have replaced it, not " +
			"joined it")
	}
}
