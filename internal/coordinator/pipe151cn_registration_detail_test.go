package coordinator

import (
	"strings"
	"testing"
)

// PIPE-151cn: when nothing registers, the ledger detail must carry the
// actual skip reasons — not the blanket "carried no schema-v1 documentation"
// sentence rung 6 recorded while every atom carried valid documentation.

func TestPIPE151cnRegistrationSkipDetailNamesTheActualReasons(t *testing.T) {
	detail := registrationSkipDetail("atom", 3, map[string]int{
		"the exact sanitized implementation could not be bound to the registry: parse sanitized source: 77:6: expected 1 expression": 2,
		"this leaf is not a registry candidate: it returns only an error, which is an effect with a receipt rather than a value":     1,
	})
	if !strings.Contains(detail, "0 of 3 produced atom(s) registered:") {
		t.Fatalf("detail lost the outcome framing: %q", detail)
	}
	if !strings.Contains(detail, "parse sanitized source: 77:6: expected 1 expression (x2)") {
		t.Fatalf("detail lost the sanitizer failure and its count: %q", detail)
	}
	if !strings.Contains(detail, "returns only an error") {
		t.Fatalf("detail lost the policy refusal: %q", detail)
	}
	if strings.Contains(detail, "carried schema-v1") {
		t.Fatalf("the misleading blanket documentation sentence is back: %q", detail)
	}

	empty := registrationSkipDetail("molecule", 1, nil)
	if !strings.Contains(empty, "no skip reason was recorded") {
		t.Fatalf("reasonless skip must say so instead of inventing a cause: %q", empty)
	}
}
