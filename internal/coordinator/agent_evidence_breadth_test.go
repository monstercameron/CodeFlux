package coordinator

import (
	"go/token"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

func TestMutationClassesExposeOperatorBreadth(t *testing.T) {
	want := map[token.Token]string{
		token.EQL:  "equality-semantics",
		token.LEQ:  "boundary-semantics",
		token.ADD:  "arithmetic-semantics",
		token.LAND: "boolean-control-semantics",
	}
	for operator, class := range want {
		if got := mutationClass(operator); got != class {
			t.Fatalf("mutationClass(%s) = %q, want %q", operator, got, class)
		}
	}
}

func TestAdversarialSuccessNamesProbeBreadth(t *testing.T) {
	detail := adversarialDetail(nil, 2, nil)
	if !strings.Contains(detail, "14 hostile probe execution(s)") ||
		!strings.Contains(detail, "structured-text reserved record collision") {
		t.Fatalf("adversarial detail hides its breadth: %q", detail)
	}
}

func TestLimitReachedNeedsPostTerminalCoherenceEvidence(t *testing.T) {
	coherent := postTerminationCoherenceEvidence(
		agentloop.OutcomeLimitReached, "abc123", true, true, true)
	if coherent["coherent_for_human_review"] != true {
		t.Fatalf("verified terminal tree was not coherent: %#v", coherent)
	}
	for name, evidence := range map[string]map[string]any{
		"missing digest": postTerminationCoherenceEvidence(agentloop.OutcomeLimitReached, "", true, true, true),
		"dirty gates":    postTerminationCoherenceEvidence(agentloop.OutcomeLimitReached, "abc123", true, true, false),
		"ordinary stop":  postTerminationCoherenceEvidence(agentloop.OutcomeStopped, "abc123", true, true, true),
	} {
		if evidence["coherent_for_human_review"] != false {
			t.Fatalf("%s incorrectly established coherence: %#v", name, evidence)
		}
	}
}
