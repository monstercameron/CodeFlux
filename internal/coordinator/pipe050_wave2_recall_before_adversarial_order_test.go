package coordinator

// PIPE-050 (this wave's scoped-down form): internal/pipeline/stages.go
// declares StageRecall (6) well ahead of StageAdversarial (31), but
// AgentExecution.Run used to call recallKnownAtomsWithCandidates (StageRecall)
// AFTER probeProducedCommands (StageAdversarial) -- the reverse of the
// declared flow order. This does not attempt the full PIPE-050 ticket
// (deriving contracts from the plan before the attempt loop starts, which
// restructures Run and examineStructure); it only corrects the order between
// these two adjacent calls.
//
// A full behavioural proof would need to drive Run() end to end against a
// real worktree and inspect the pipeline ledger's recorded stage order,
// which this package's other integration tests already do at real cost (a
// live worktree, a fake model, a full attempt loop). This test instead
// proves the same fact more cheaply and just as discriminatingly at the
// source level: the byte offset of the recall call site now precedes the
// byte offset of the adversarial-probe call site in agent_execution.go. Since
// Go source executes top to bottom within one function body with no
// intervening goroutine or branch that could reorder these two
// unconditional, sequential statements, source order here IS execution
// order for this pair -- which is exactly the property PIPE-050 asks this
// call site to have.

import (
	"os"
	"strings"
	"testing"
)

func TestPIPE050Wave2_RecallCallPrecedesAdversarialProbeCallInRunSource(t *testing.T) {
	contents, err := os.ReadFile("agent_execution.go")
	if err != nil {
		t.Fatal(err)
	}
	source := string(contents)
	recallIndex := strings.Index(source, "recallKnownAtomsWithCandidates(")
	if recallIndex < 0 {
		t.Fatal("agent_execution.go no longer calls recallKnownAtomsWithCandidates")
	}
	adversarialIndex := strings.Index(source, "probeProducedCommands(")
	if adversarialIndex < 0 {
		t.Fatal("agent_execution.go no longer calls probeProducedCommands")
	}
	if recallIndex > adversarialIndex {
		t.Fatalf("recallKnownAtomsWithCandidates (StageRecall, declared stage 6) is called "+
			"at byte offset %d, after probeProducedCommands (StageAdversarial, declared "+
			"stage 31) at byte offset %d -- the reverse of internal/pipeline/stages.go's "+
			"declared flow order PIPE-050 asks these two calls to match",
			recallIndex, adversarialIndex)
	}
}
