package coordinator

import (
	"strings"
	"testing"
)

func TestLAD047_RequirementDeclaresPurePackageMinimum(t *testing.T) {
	for _, test := range []struct {
		requirement string
		want        int
	}{
		{"At least two pure packages separate policy from I/O.", 2},
		{"A minimum of 3 pure packages is required.", 3},
		{"Two packages must be pure.", 2},
		{"One package must be pure. A second package must be pure.", 2},
		{"One package exports a parser; the command prints it.", 0},
	} {
		if got := requiredPurePackageMinimum(test.requirement); got != test.want {
			t.Errorf("minimum in %q = %d, want %d", test.requirement, got, test.want)
		}
	}
}

func TestLAD047_PureInternalCompositionSatisfiesTheMinimum(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"fp/result.go": "package fp\n\nimport \"errors\"\n\n" +
			"func Err() error { return errors.New(\"failed\") }\n",
		"numbers/mean.go": "package numbers\n\nimport \"codeflux.test/workspace/fp\"\n\n" +
			"func Mean() error { return fp.Err() }\n",
		"cmd/mean/main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"codeflux.test/workspace/numbers\"\n)\n\n" +
			"func main() { fmt.Println(numbers.Mean()) }\n",
	})
	requirement := "One package must be pure. A second package must be pure."
	inspection, err := inspectRequiredPurePackages(worktree, requirement)
	if err != nil {
		t.Fatal(err)
	}
	if !inspection.held() {
		t.Fatalf("pure internal composition failed: %s", inspection.failureDetail())
	}
	if got := strings.Join(inspection.pure, ","); got != "fp,numbers" {
		t.Fatalf("pure packages = %q, want fp,numbers", got)
	}
	if outcome := checkGlobalInvariants(worktree, nil, requirement); !outcome.Held {
		t.Fatalf("global invariants rejected pure composition: %s", outcome.Detail)
	}
}

func TestLAD047_OutwardStandardLibraryImportNamesTheImpurePackage(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"fp/result.go": "package fp\n\nfunc Ok() int { return 1 }\n",
		"numbers/mean.go": "package numbers\n\nimport \"fmt\"\n\n" +
			"func Mean() string { return fmt.Sprint(1) }\n",
		"cmd/mean/main.go": "package main\n\nfunc main() {}\n",
	})
	requirement := "At least two pure packages are required."
	outcome := checkGlobalInvariants(worktree, nil, requirement)
	if outcome.Held {
		t.Fatal("a package importing fmt satisfied the required purity boundary")
	}
	for _, wanted := range []string{"numbers", "imports fmt", "only 1"} {
		if !strings.Contains(outcome.Detail, wanted) {
			t.Errorf("purity failure does not name %q: %s", wanted, outcome.Detail)
		}
	}
	inspection, err := inspectRequiredPurePackages(worktree, requirement)
	if err != nil {
		t.Fatal(err)
	}
	instruction := purePackageInstruction(inspection)
	if !strings.Contains(instruction, "command or an adapter") {
		t.Fatalf("repair instruction gives no generic boundary: %s", instruction)
	}
}

func TestLAD047_ThirdPartyImportAndItsInternalConsumerAreImpure(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"adapter/client.go": "package adapter\n\nimport _ \"example.com/client\"\n\n" +
			"func Read() int { return 1 }\n",
		"policy/policy.go": "package policy\n\nimport \"codeflux.test/workspace/adapter\"\n\n" +
			"func Decide() int { return adapter.Read() }\n",
		"core/core.go": "package core\n\nfunc Value() int { return 1 }\n",
	})
	inspection, err := inspectRequiredPurePackages(
		worktree, "Three packages must be pure.")
	if err != nil {
		t.Fatal(err)
	}
	if inspection.held() {
		t.Fatal("third-party reachability did not reduce the pure-package count")
	}
	if reasons := strings.Join(inspection.impure["adapter"], ","); !strings.Contains(reasons, "third-party example.com/client") {
		t.Fatalf("adapter reasons = %q", reasons)
	}
	if reasons := strings.Join(inspection.impure["policy"], ","); !strings.Contains(reasons, "outward-reaching adapter") {
		t.Fatalf("transitive policy reasons = %q", reasons)
	}
}
