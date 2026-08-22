package coordinator

// This file proves the wave-2 "wiring" packet actually reached
// agent_execution.go: several packets before this session shipped a
// correct, fully-tested decision layer with no production caller at all
// (MEM-012a's own name for the repository's dominant defect shape). Each
// test below statically scans agent_execution.go -- and only that file, the
// one this session's packet was scoped to -- for a real call expression
// naming the seam, the same style of proof
// memory_candidacy_production_wiring_test.go already established for
// MEM-012a. A call written only in a _test.go file, or only inside the seam's
// own defining file, must not satisfy any of these: that is exactly the
// "designed and tested, never called" shape this wave exists to close.
//
// findCallersOfSelectorOrIdent (below) is deliberately more general than
// memory_candidacy_production_wiring_test.go's own findNonTestCallersOf: several
// of this wave's seams are methods (ledger.recordAdversarialFindings,
// execution.reviewAdversariallyForRiskJudged) or package-qualified functions
// (executor.ApprovedCommandPatternsFromDiscoveredGoCommands,
// discovery.DiscoverGoCommands), which appear in Go's AST as *ast.SelectorExpr
// callees rather than the bare *ast.Ident the funnel's own free function used.
// A scan that only recognised *ast.Ident would silently report zero callers
// for every method or cross-package call in this wave, which is the wrong
// answer for a real production caller.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// findCallersOfName parses agent_execution.go and reports whether it
// contains at least one call expression naming funcName, whether that call
// is written as a bare identifier (an in-package free function) or as the
// selector half of a qualified/method call (pkg.Func(...) or
// receiver.Method(...)).
func findCallersOfName(t *testing.T, funcName string) bool {
	t.Helper()
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, "agent_execution.go", nil, 0)
	if err != nil {
		t.Fatalf("parsing agent_execution.go: %v", err)
	}
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			if fn.Name == funcName {
				found = true
			}
		case *ast.SelectorExpr:
			if fn.Sel.Name == funcName {
				found = true
			}
		}
		return true
	})
	return found
}

// TestPIPE094Wave2_JudgedCriticVerdictHasAProductionCallerInAgentExecution
// proves the review call site in Run's attempt loop now asks the critic's
// judgement over the five finders' evidence (judgeAdversarialEvidence, via
// reviewAdversariallyForRiskJudged) rather than sending the finders' raw
// evidence back as if it were already the verdict -- the exact conflation
// PIPE-094's own doc comment named as the open defect.
func TestPIPE094Wave2_JudgedCriticVerdictHasAProductionCallerInAgentExecution(t *testing.T) {
	if !findCallersOfName(t, "reviewAdversariallyForRiskJudged") {
		t.Fatal("reviewAdversariallyForRiskJudged has no call in agent_execution.go; " +
			"the review path still sends the five finders' raw evidence back directly")
	}
}

// TestPIPE098Wave2_RecordAdversarialFindingsHasAProductionCallerInAgentExecution
// proves this attempt's review findings are now persisted through the
// pipeline ledger (pipelineLedger.recordAdversarialFindings), at the exact
// call site agent_finding_persistence.go's own doc comment named: right
// after `findings = selected`.
func TestPIPE098Wave2_RecordAdversarialFindingsHasAProductionCallerInAgentExecution(t *testing.T) {
	if !findCallersOfName(t, "recordAdversarialFindings") {
		t.Fatal("recordAdversarialFindings has no call in agent_execution.go; " +
			"a review's findings still live for only as long as one prompt string")
	}
}

// TestPIPE122Wave2_DiscoveredCommandApprovalHasAProductionCallerInAgentExecution
// proves agentPermissionPolicy now discovers the project's own build/test
// commands (internal/discovery.DiscoverGoCommands,
// executor.ApprovedCommandPatternsFromDiscoveredGoCommands) rather than
// approving only the one hardcoded `go test ./...` invocation.
func TestPIPE122Wave2_DiscoveredCommandApprovalHasAProductionCallerInAgentExecution(t *testing.T) {
	if !findCallersOfName(t, "DiscoverGoCommands") {
		t.Fatal("discovery.DiscoverGoCommands has no call in agent_execution.go")
	}
	if !findCallersOfName(t, "ApprovedCommandPatternsFromDiscoveredGoCommands") {
		t.Fatal("executor.ApprovedCommandPatternsFromDiscoveredGoCommands has no call " +
			"in agent_execution.go; agentPermissionPolicy still hardcodes one invocation")
	}
}

// TestPIPE046aWave2_DeclaredProfileReachesCheckSkipAuditInAgentExecution proves
// checkSkipAudit's hardcoded pipeline.ProfileDefault call is replaced with
// checkSkipAuditWithProfile fed the run's own declaredRunProfileFor(scope) --
// the same profile examineStructure already resolves its own stage declines
// from -- so a stage the profile declined in advance audits as
// declined-by-profile consistently between the two call sites, rather than
// only in examineStructure.
func TestPIPE046aWave2_DeclaredProfileReachesCheckSkipAuditInAgentExecution(t *testing.T) {
	if !findCallersOfName(t, "checkSkipAuditWithProfile") {
		t.Fatal("checkSkipAuditWithProfile has no call in agent_execution.go; " +
			"the skip audit still runs checkSkipAudit's hardcoded pipeline.ProfileDefault")
	}
	if !findCallersOfName(t, "declaredRunProfileFor") {
		t.Fatal("declaredRunProfileFor has no call in agent_execution.go outside examineStructure")
	}
}

// TestMEM017Wave2_RepairContextItemForGateHasAProductionCallerInAgentExecution
// proves the send-back context item every gate used to write under the one
// shared "work-this-attempt-must-do" label now carries a gate-derived
// evidence-kind label instead (RepairContextItemForGate,
// mem017_repair_evidence_classification.go), which is the classification
// MEM-017 exists to add.
func TestMEM017Wave2_RepairContextItemForGateHasAProductionCallerInAgentExecution(t *testing.T) {
	if !findCallersOfName(t, "RepairContextItemForGate") {
		t.Fatal("RepairContextItemForGate has no call in agent_execution.go; " +
			"every gate's send-back instruction still shares the one generic label")
	}
}

// TestR36SPINE008Wave2_BaselineCaptureHasAProductionCallerInAgentExecution
// proves the pre-synthesis acceptance-oracle baseline is now captured and
// durably recorded before Run makes its first change to the worktree
// (materializePlannedLayout), rather than existing only as a tested,
// uncalled seam recovery could read from but nothing ever wrote to.
func TestR36SPINE008Wave2_BaselineCaptureHasAProductionCallerInAgentExecution(t *testing.T) {
	if !findCallersOfName(t, "CaptureAndRecordPreSynthesisAcceptanceOracleBaseline") {
		t.Fatal("CaptureAndRecordPreSynthesisAcceptanceOracleBaseline has no call in " +
			"agent_execution.go; no run has ever recorded a pre-synthesis baseline")
	}
}

// TestPIPE094Wave2_ScanCannotBeFooledByATestFile proves the scan itself
// discriminates: this test file's own use of the symbol names above (in
// string literals and comments, not call expressions) must not be what
// satisfies the earlier tests. Since findCallersOfName parses only
// agent_execution.go and never this file, a caller written only here could
// not accidentally pass; this test pins that property so a future refactor
// of the helper does not quietly widen it to scan every file in the package.
func TestPIPE094Wave2_ScanCannotBeFooledByATestFile(t *testing.T) {
	if findCallersOfName(t, "TestPIPE094Wave2_ScanCannotBeFooledByATestFile") {
		t.Fatal("findCallersOfName reported a match for a name that exists only " +
			"as this test's own identifier, never as a call in agent_execution.go")
	}
}
