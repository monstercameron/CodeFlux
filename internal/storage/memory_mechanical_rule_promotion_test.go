package storage

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-015. §31 Mechanical-Rule Governance: "New rules default to warn,"
// plus a replay-against-accepted-revisions requirement and a frozen
// false-positive measurement before a rule may ever reach `enforce`. This
// file proves route ① (PromoteHypothesisByMechanising) honours all three,
// and that PIPE-105/PIPE-130's measured evidence has exactly ONE place to
// land rather than a second, bespoke promotion mechanism.

func mechanicalRuleCandidate(replay []MechanicalRuleReplayResult) MechanicalRuleCandidate {
	return MechanicalRuleCandidate{
		Repository:        domain.RepositoryID{},
		PredicateKind:     "repository-match",
		PredicateJSON:     `{"path_glob":"migrations/**"}`,
		StatementRedacted: "A rebuilt table recreates every trigger it dropped.",
		Binding:           domain.RevisionBinding{Known: true, ExactRevision: "0123456789abcdef"},
		Replay:            replay,
	}
}

func cleanReplay(n int) []MechanicalRuleReplayResult {
	replay := make([]MechanicalRuleReplayResult, n)
	for i := range replay {
		replay[i] = MechanicalRuleReplayResult{Revision: "rev-" + string(rune('a'+i%26)), Fired: false}
	}
	return replay
}

// TestMEM015_AMechanicalRuleEntersAtWarnAndCannotBeBornAtEnforce is the
// ticket's own requirement, tested against a candidate whose replay
// evidence is generous enough (25 clean replays, well past
// MinimumMechanicalRuleReplays) that it WOULD clear MayEnforce if birth
// mode were ever computed from the evidence. It is not: mode is always
// warn on mint.
func TestMEM015_AMechanicalRuleEntersAtWarnAndCannotBeBornAtEnforce(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9800)
	candidate := mechanicalRuleCandidate(cleanReplay(25))
	candidate.Repository = fixture.repositoryID

	outcome, err := fixture.repositories.PromoteHypothesisByMechanising(
		ctx, fixture.episode, fixture.hypothesisID, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Refused || !outcome.Minted {
		t.Fatalf("outcome = %#v, want a minted mechanical rule", outcome)
	}
	if outcome.Content.Kind != domain.MemoryArtifactKindMechanicalRule {
		t.Fatalf("kind = %q, want mechanical-rule", outcome.Content.Kind)
	}
	rule := outcome.Content.MechanicalRule
	if rule == nil {
		t.Fatal("minted content carries no mechanical-rule payload")
	}
	if rule.Mode != domain.MechanicalRuleModeWarn {
		t.Fatalf("mode = %q, want warn even though replay evidence was clean enough to enforce", rule.Mode)
	}
	if !rule.MayEnforce() {
		t.Fatal("test setup is not exercising a rule that COULD enforce -- strengthen the fixture")
	}

	attempts, err := fixture.repositories.ListMemoryPromotionAttempts(ctx, fixture.hypothesisID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].Route != PromotionByMechanising || attempts[0].Outcome != PromotionPromoted {
		t.Fatalf("attempts = %#v, want one recorded mechanise promotion", attempts)
	}
}

// TestMEM015_ReplayAgainstAcceptedRevisionsIsTalliedAndRecorded proves the
// replay batch actually ran: the minted, round-tripped artifact carries the
// exact replay count and false-positive count the candidate's Replay
// measured, not a placeholder or a recomputation.
func TestMEM015_ReplayAgainstAcceptedRevisionsIsTalliedAndRecorded(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9810)
	replay := cleanReplay(18)
	replay = append(replay,
		MechanicalRuleReplayResult{Revision: "rev-fired-1", Fired: true},
		MechanicalRuleReplayResult{Revision: "rev-fired-2", Fired: true},
	) // 20 replays, 2 false positives = 10%.
	candidate := mechanicalRuleCandidate(replay)
	candidate.Repository = fixture.repositoryID

	outcome, err := fixture.repositories.PromoteHypothesisByMechanising(
		ctx, fixture.episode, fixture.hypothesisID, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Refused {
		t.Fatalf("outcome = %#v, a rule at warn must still be minted regardless of replay quality", outcome)
	}

	revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, outcome.Upsert.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	rule := revision.Content.MechanicalRule
	if rule == nil {
		t.Fatal("round-tripped content carries no mechanical-rule payload")
	}
	if rule.ReplayAcceptedRevisions != 20 {
		t.Errorf("replay accepted revisions = %d, want 20", rule.ReplayAcceptedRevisions)
	}
	if rule.FalsePositiveCount != 2 {
		t.Errorf("false positive count = %d, want 2", rule.FalsePositiveCount)
	}
}

// TestMEM015_AReplayFireOnAnAcceptedRevisionHoldsEnforcementBack is the
// ticket's "a rule that fires on an accepted revision is held back":
// replay evidence with a false-positive rate above the §31 threshold mints
// fine at warn, but AdvanceMechanicalRuleToEnforce refuses it.
func TestMEM015_AReplayFireOnAnAcceptedRevisionHoldsEnforcementBack(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9820)
	replay := cleanReplay(17)
	replay = append(replay,
		MechanicalRuleReplayResult{Revision: "rev-fired-1", Fired: true},
		MechanicalRuleReplayResult{Revision: "rev-fired-2", Fired: true},
		MechanicalRuleReplayResult{Revision: "rev-fired-3", Fired: true},
	) // 20 replays, 3 false positives = 15%, above the 5% bar.
	candidate := mechanicalRuleCandidate(replay)
	candidate.Repository = fixture.repositoryID

	outcome, err := fixture.repositories.PromoteHypothesisByMechanising(
		ctx, fixture.episode, fixture.hypothesisID, candidate)
	if err != nil {
		t.Fatal(err)
	}
	rule := outcome.Content.MechanicalRule
	if rule == nil {
		t.Fatal("minted content carries no mechanical-rule payload")
	}
	if rule.Mode != domain.MechanicalRuleModeWarn {
		t.Fatalf("mode = %q, want warn (minting is unconditional)", rule.Mode)
	}

	if _, err := AdvanceMechanicalRuleToEnforce(*rule); err == nil {
		t.Fatal("a rule with a 15%% replay false-positive rate was allowed to enforce")
	} else if err != ErrMechanicalRuleEnforceHeldBack {
		t.Fatalf("error = %v, want ErrMechanicalRuleEnforceHeldBack", err)
	}
}

// TestMEM015_AFalsePositiveMeasurementAboveTheThresholdRefusesEnforcement
// is the same governance from the false-positive-measurement side: a rule
// with plenty of replays but too high a measured rate is refused, and one
// with the same replay volume and zero false positives is not.
func TestMEM015_AFalsePositiveMeasurementAboveTheThresholdRefusesEnforcement(t *testing.T) {
	ctx := t.Context()

	dirty := newPromotionFixture(t, 9830)
	dirtyReplay := cleanReplay(15)
	dirtyReplay = append(dirtyReplay,
		MechanicalRuleReplayResult{Revision: "rev-fired-1", Fired: true},
		MechanicalRuleReplayResult{Revision: "rev-fired-2", Fired: true},
		MechanicalRuleReplayResult{Revision: "rev-fired-3", Fired: true},
		MechanicalRuleReplayResult{Revision: "rev-fired-4", Fired: true},
		MechanicalRuleReplayResult{Revision: "rev-fired-5", Fired: true},
	) // 20 replays, 5 false positives = 25%.
	dirtyCandidate := mechanicalRuleCandidate(dirtyReplay)
	dirtyCandidate.Repository = dirty.repositoryID
	dirtyOutcome, err := dirty.repositories.PromoteHypothesisByMechanising(
		ctx, dirty.episode, dirty.hypothesisID, dirtyCandidate)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AdvanceMechanicalRuleToEnforce(*dirtyOutcome.Content.MechanicalRule); err == nil {
		t.Fatal("a rule measured at 25%% false positives was allowed to enforce")
	}

	clean := newPromotionFixture(t, 9840)
	cleanCandidate := mechanicalRuleCandidate(cleanReplay(20))
	cleanCandidate.Repository = clean.repositoryID
	cleanOutcome, err := clean.repositories.PromoteHypothesisByMechanising(
		ctx, clean.episode, clean.hypothesisID, cleanCandidate)
	if err != nil {
		t.Fatal(err)
	}
	advanced, err := AdvanceMechanicalRuleToEnforce(*cleanOutcome.Content.MechanicalRule)
	if err != nil {
		t.Fatalf("a rule measured at 0%% false positives over 20 replays was refused: %v", err)
	}
	if advanced.Mode != domain.MechanicalRuleModeEnforce {
		t.Fatalf("mode = %q, want enforce", advanced.Mode)
	}
}

// TestMEM015_OnePromotionPathNotTwo is a source-level assertion: exactly
// one production call site in this package constructs a mechanical-rule
// memory content. A second call site would mean a rival promotion
// mechanism exists beside PromoteHypothesisByMechanising, which is the
// exact duplication the ticket forbids.
func TestMEM015_OnePromotionPathNotTwo(t *testing.T) {
	fileSet := token.NewFileSet()
	var callSites []string

	err := filepath.WalkDir(".", func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fileSet, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			packageIdent, ok := selector.X.(*ast.Ident)
			if !ok {
				return true
			}
			if packageIdent.Name == "domain" && selector.Sel.Name == "NewMechanicalRuleMemoryContent" {
				callSites = append(callSites, path)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(callSites) != 1 {
		t.Fatalf("domain.NewMechanicalRuleMemoryContent has %d production call sites in internal/storage, want exactly 1: %v",
			len(callSites), callSites)
	}
	if !strings.HasSuffix(callSites[0], "memory_mechanical_rule_promotion.go") {
		t.Fatalf("the one call site is %q, want it inside memory_mechanical_rule_promotion.go", callSites[0])
	}
}
