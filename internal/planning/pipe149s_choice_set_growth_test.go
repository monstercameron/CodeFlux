package planning

import (
	"os"
	"strings"
	"testing"
)

// PIPE-149s completes PIPE-149n. The resolved interface choice set may GROW
// across execution revisions and may not SHRINK.
//
// The identical-set rule was free to satisfy while the set was always "every
// implementation choice". PIPE-149n made partial coverage admissible, so the
// set became whatever an attempt resolved, and a repair resolving a different
// subset was refused for changing it -- which cost rung 151's 2026-08-22 pass
// 12 its execution attempts 3 and 4 and then its whole cascade budget.

func transitionSource(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("transition.go")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestPIPE149s_TheIdenticalSetDemandIsGone(t *testing.T) {
	if strings.Contains(transitionSource(t), "changes the resolved interface choice set") {
		t.Fatal("the execution transition still demands an identical choice set, so a " +
			"partially covered repair is refused for resolving a different subset")
	}
}

func TestPIPE149s_DroppingAResolvedChoiceStillRefuses(t *testing.T) {
	source := transitionSource(t)
	if !strings.Contains(source, "drops resolved interface choice") {
		t.Fatal("losing a previously resolved choice must still refuse: a decision the " +
			"graph had recorded would silently stop being recorded")
	}
	if !strings.Contains(source, "for id := range oldChoices") {
		t.Fatal("the containment check must iterate the OLD set; iterating the new one " +
			"would permit a shrink whenever the repair also added something")
	}
}

// The sibling rule that stops a repair rewriting a live resolution must
// survive untouched.
func TestPIPE149s_RewritingALiveResolutionStillRefuses(t *testing.T) {
	if !strings.Contains(transitionSource(t), "execution transition rewrites a live interface resolution") {
		t.Fatal("the live-resolution guard is gone; a repair could rewrite a resolution " +
			"whose execution node was never invalidated")
	}
}
