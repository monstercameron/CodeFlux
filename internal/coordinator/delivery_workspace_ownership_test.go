package coordinator

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-147j. The security property is one sentence: automatic delivery is
// structurally impossible for a workspace the coordinator does not own. These
// tests attack it from both sides -- the paths that should be owned and are
// not, and the paths that look owned and must not be.

func TestPIPE147j_ARepositoryInsideTheManagedRootIsCoordinatorOwned(t *testing.T) {
	root := t.TempDir()
	repository := filepath.Join(root, "ladder", "isolated-rung-15", "repo")
	if err := os.MkdirAll(repository, 0o755); err != nil {
		t.Fatal(err)
	}
	if ownership := deliveryWorkspaceOwnership(repository, root); ownership != workspaceCoordinatorOwned {
		t.Fatalf("a repository nested inside the managed root is %q", ownership)
	}
	if !deliveryWorkspaceOwnership(repository, root).permitsAutomaticDelivery() {
		t.Fatal("a coordinator-owned workspace does not permit automatic delivery")
	}
}

// TestPIPE147j_EveryWayOfNotBeingOwnedFailsClosed is the important one. Each
// case below is a way the answer could be wrong in the unrecoverable direction.
func TestPIPE147j_EveryWayOfNotBeingOwnedFailsClosed(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()

	for _, testCase := range []struct {
		name             string
		repository, root string
		why              string
	}{
		{
			name:       "a repository outside the root",
			repository: outside, root: root,
			why: "somebody's own repository must never be owned",
		},
		{
			name:       "traversal out of the root",
			repository: filepath.Join(root, "inside", "..", "..", "elsewhere"), root: root,
			why: "a path is resolved before it is compared, so .. cannot be smuggled through",
		},
		{
			name:       "a sibling whose name shares the root's prefix",
			repository: root + "-sibling", root: root,
			why: "prefix matching on strings would call this owned; path comparison must not",
		},
		{
			name:       "the managed root itself",
			repository: root, root: root,
			why: "the shared root is not one run's private workspace",
		},
		{
			name:       "no managed root configured",
			repository: filepath.Join(root, "inside"), root: "",
			why: "a coordinator that cannot say what it owns owns nothing",
		},
		{
			name:       "no repository path",
			repository: "", root: root,
			why: "an unknown repository cannot be claimed",
		},
		{
			name:       "both empty",
			repository: "", root: "",
			why: "the zero value must not be owned",
		},
		{
			name:       "whitespace masquerading as a path",
			repository: "   ", root: root,
			why: "a blank path is not a path inside the root",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			ownership := deliveryWorkspaceOwnership(testCase.repository, testCase.root)
			if ownership != workspaceUserOwned {
				t.Fatalf("ownership = %q, want user-owned: %s", ownership, testCase.why)
			}
			if ownership.permitsAutomaticDelivery() {
				t.Fatalf("automatic delivery permitted: %s", testCase.why)
			}
		})
	}
}

// TestPIPE147j_ASymlinkOutOfTheRootIsNotOwned. A directory inside the root that
// points outside it is the attack that string comparison cannot see, and the
// reason both paths are resolved before they are compared.
func TestPIPE147j_ASymlinkOutOfTheRootIsNotOwned(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Creating a symlink needs a privilege ordinary Windows accounts do
		// not carry, and skipping is honest where faking it would not be.
		t.Skip("symbolic links require elevated privilege on Windows")
	}
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	if ownership := deliveryWorkspaceOwnership(link, root); ownership != workspaceUserOwned {
		t.Fatalf("a symlink out of the managed root reported %q", ownership)
	}
}

// TestPIPE147j_ACheapRunInAUserRepositoryStillWaits is the cross-case the
// ticket asks the security-abuse suite to gain.
//
// It is the exact combination the old spend-only rule got wrong: everything
// passed, the run was cheap, and under the previous policy that was sufficient
// to accept and release somebody else's code.
func TestPIPE147j_ACheapRunInAUserRepositoryStillWaits(t *testing.T) {
	acceptance, delivery := reviewableWorkDeliveryDecision(
		true, cheapSpend(), workspaceUserOwned,
	)
	if acceptance.State != pipeline.StateBlocked {
		t.Fatalf("human acceptance = %s in a user repository, want blocked", acceptance.State)
	}
	if delivery.State != pipeline.StateBlocked {
		t.Fatalf("delivery = %s in a user repository, want blocked", delivery.State)
	}
	if !strings.Contains(acceptance.Detail, "the coordinator does not own") {
		t.Fatalf("the refusal does not name ownership as the reason: %q", acceptance.Detail)
	}
	// And it says out loud that price cannot buy past it, because the next
	// person to read this policy will wonder.
	if !strings.Contains(acceptance.Detail, "no cost is low enough") {
		t.Fatalf("the refusal does not state that no spend overrides ownership: %q", acceptance.Detail)
	}
}

// TestPIPE147j_OwnershipIsCheckedBeforeSpend. If the two were folded together,
// a later edit that adjusted the threshold could trade ownership away without
// looking like it was touching ownership at all.
func TestPIPE147j_OwnershipIsCheckedBeforeSpend(t *testing.T) {
	free := deliverySpendAuthority{ChargedMinorUnits: 0, Currency: "USD"}
	acceptance, _ := reviewableWorkDeliveryDecision(true, free, workspaceUserOwned)
	if acceptance.State != pipeline.StateBlocked {
		t.Fatal("a zero-cost run in a user repository was accepted automatically")
	}
	if strings.Contains(acceptance.Detail, "above the") {
		t.Fatalf("the refusal was attributed to spend rather than ownership: %q", acceptance.Detail)
	}

	// The same zero-cost run in the coordinator's own workspace does deliver,
	// so the block above is ownership and not a blanket refusal.
	owned, ownedDelivery := reviewableWorkDeliveryDecision(true, free, workspaceCoordinatorOwned)
	if owned.State != pipeline.StateSkipped || ownedDelivery.State != pipeline.StateSkipped {
		t.Fatalf("a coordinator-owned zero-cost run did not deliver itself: %s / %s",
			owned.State, ownedDelivery.State)
	}
}

// TestPIPE147j_NeitherStageIsEverReportedSatisfied. PIPE-004 is explicit that
// human-acceptance and deliver may be blocked, skipped, or not-implemented and
// never satisfied. Adding an ownership branch is exactly the kind of edit that
// reintroduces a `satisfied` by copying the wrong neighbour.
func TestPIPE147j_NeitherStageIsEverReportedSatisfied(t *testing.T) {
	for _, ownership := range []workspaceOwnership{workspaceCoordinatorOwned, workspaceUserOwned} {
		for _, spend := range []deliverySpendAuthority{
			{ChargedMinorUnits: 0, Currency: "USD"},
			{ChargedMinorUnits: HighValueDeliveryMinorUnits, Currency: "USD"},
			{ChargedMinorUnits: HighValueDeliveryMinorUnits + 1, Currency: "USD"},
			{AccountingUnknown: true, Currency: "USD"},
		} {
			for _, reviewed := range []bool{false, true} {
				acceptance, delivery := reviewableWorkDeliveryDecision(reviewed, spend, ownership)
				for name, decision := range map[string]deliveryGateDecision{
					"human-acceptance": acceptance, "deliver": delivery,
				} {
					if decision.State == pipeline.StateSatisfied {
						t.Fatalf("%s reported satisfied for ownership=%s spend=%#v reviewed=%v",
							name, ownership, spend, reviewed)
					}
					if strings.TrimSpace(decision.Detail) == "" {
						t.Fatalf("%s recorded no detail for ownership=%s spend=%#v",
							name, ownership, spend)
					}
				}
			}
		}
	}
}

// TestPIPE147j_NothingOnThePathReadsARequestFlag walks the source.
//
// The ticket's requirement is that ownership is "restricted by workspace
// ownership, not by a flag a request can set". A later edit that adds a
// convenience override would satisfy every behavioural test above while
// destroying the property, so the shape is asserted directly: the decision
// function takes paths, and the resolver reads the durable repository record.
func TestPIPE147j_NothingOnThePathReadsARequestFlag(t *testing.T) {
	source, err := os.ReadFile("delivery_workspace_ownership.go")
	if err != nil {
		t.Fatalf("read the ownership policy: %v", err)
	}
	// Comments are stripped before scanning. The policy's own documentation
	// explains what it deliberately does NOT read, and a scan that counted
	// those explanations as usage would fail on the file being correct --
	// which is a false alarm that teaches people to delete the test.
	body := stripLineComments(string(source))
	for _, forbidden := range []string{
		"os.Getenv", "AutoAccept", "autoAccept", "ForceDeliver", "request.",
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("the ownership policy reads %q; ownership must be derived from where "+
				"the repository is, not from anything a caller can set", forbidden)
		}
	}
	if !strings.Contains(body, "repository.CanonicalPath") {
		t.Fatal("the resolver no longer reads the durable repository path")
	}
	// And it must not fall back to the worktree, which is coordinator-managed
	// for every run and would therefore answer "owned" for a user repository.
	if strings.Contains(body, "scope.worktree") {
		t.Fatal("the resolver reads scope.worktree; every run's worktree lives under a " +
			"coordinator-chosen root, so that would report every user repository as owned")
	}
}

// stripLineComments removes // comments so a source scan reads code rather
// than prose. It is line-oriented and does not attempt to understand strings,
// which is sufficient here: the policy file contains no string literal holding
// a "//" sequence, and a scan that over-strips would only ever miss a
// violation, never invent one.
func stripLineComments(source string) string {
	var kept []string
	inBlock := false
	for _, line := range strings.Split(source, "\n") {
		trimmed := strings.TrimSpace(line)
		if inBlock {
			if strings.Contains(trimmed, "*/") {
				inBlock = false
			}
			continue
		}
		if strings.HasPrefix(trimmed, "/*") {
			if !strings.Contains(trimmed, "*/") {
				inBlock = true
			}
			continue
		}
		if index := strings.Index(line, "//"); index >= 0 {
			line = line[:index]
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}
