package shell

import (
	"regexp"
	"strings"
	"testing"

	"codeflux.dev/codeflux/web/frontend/state"
	"github.com/monstercameron/GoWebComponents/v5/css"
)

// TestALongRepositoryNameCannotEatTheStrip is a header defect found by
// photographing the console rather than reading its markup.
//
// The instrument strip is free-width and deliberately clips nothing, so its
// items had a floor -- min-width: 0, which lets a flex item shrink -- and no
// ceiling. Shrinking only happens when the row runs out of room, and this row
// never did: a long value grew its group instead, and the workspace readout was
// drawn straight across the model and spend groups beside it, each of those
// clipped to "mai", "98/", "of $50.00". Every assertion on the rendered text
// passed the whole time, which is why this needed a picture to find.
//
// The ladder's repository is a 46-character timestamped directory name, which
// is what made it visible; nothing about the defect required a pathological
// name, only one longer than the space the strip felt like giving it.
//
// What can be asserted here is class identity, not the declarations behind it:
// css.New mints a hashed class and RenderToString emits no stylesheet. That is
// enough for the regression, because the ceiling is the ONLY thing that differs
// between the workspace readout and its neighbours -- before it they folded to
// the same class, and a revert makes these two identical again.
func TestALongRepositoryNameCannotEatTheStrip(t *testing.T) {
	rendered := renderApplicationBar(t, state.TopBarView{
		Repository: "20260808T173859.143446200Z-shared-1970804498",
		Branch:     "main", WorktreeStatus: "clean",
		TaskState: "running",
		Provider:  "openai", Model: "gpt-5.6-sol", Effort: "maximum",
	})
	repository := valueClassOf(t, rendered, "repository")
	branch := valueClassOf(t, rendered, "branch")
	if repository == branch {
		t.Fatalf("the workspace readout is styled identically to the branch "+
			"beside it, so it carries no ceiling of its own and a long name "+
			"grows its group until it paints over the groups after it:\n%s",
			rendered)
	}
	// The bound is a display bound, not a truncation of the fact: the whole name
	// stays on the control's accessible name, which is how somebody reads the
	// part the ellipsis took.
	if !strings.Contains(rendered,
		"repository 20260808T173859.143446200Z-shared-1970804498") {
		t.Fatalf("the full repository name is no longer reachable:\n%s", rendered)
	}
	// The neighbours still render their own values rather than being crowded out.
	for _, expected := range []string{"main", "clean", "gpt-5.6-sol", "maximum"} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("the strip dropped %q:\n%s", expected, rendered)
		}
	}
}

// TestEveryContextReadoutIsBounded guards the cheap way to pass the test above:
// giving the repository a ceiling and leaving the others unbounded. A branch
// name is usually a word and sometimes a sentence, and the same growth would
// follow from the same absence.
func TestEveryContextReadoutIsBounded(t *testing.T) {
	unbounded := css.New().String()
	for _, kind := range []string{"repository", "branch", "worktree", "model"} {
		if css.New(contextValueCeiling(kind)).String() == unbounded {
			t.Fatalf("the %s readout declares no width ceiling", kind)
		}
	}
}

// valueClassOf returns the class of one readout's value span.
func valueClassOf(t *testing.T, rendered, kind string) string {
	t.Helper()
	pattern := regexp.MustCompile(
		`data-kind="` + kind + `">.*?<span class="(c-[a-z0-9]+)"`)
	match := pattern.FindStringSubmatch(rendered)
	if match == nil {
		t.Fatalf("no %s readout in the strip:\n%s", kind, rendered)
	}
	return match[1]
}
