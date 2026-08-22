package coordinator

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/gitwork"
)

func validCriticPacketParts() (revision, contracts, dataModel, threatModel, examples, diff string) {
	return "abc123deadbeef",
		`{"Add":{"declared":false}}`,
		`[{"name":"Add","signature":"func Add(a, b int) int"}]`,
		"no externally reachable input; internal helper only",
		`[{"Arguments":["1","2"],"Expected":"3"}]`,
		"diff --git a/main.go b/main.go\n+func Add(a, b int) int { return a + b }\n"
}

// TestPIPE093_AssembledPacketContainsEveryNamedPart proves the happy path:
// every named part (contracts, data model, threat model, acceptance
// examples, diff) plus the revision survives assembly unchanged, and the
// packet carries a non-empty binding that ties them together.
func TestPIPE093_AssembledPacketContainsEveryNamedPart(t *testing.T) {
	revision, contracts, dataModel, threatModel, examples, diff := validCriticPacketParts()
	packet, err := assembleCriticPacket(
		revision, contracts, dataModel, threatModel, examples, diff)
	if err != nil {
		t.Fatalf("assembleCriticPacket: %v", err)
	}
	checks := []struct {
		name string
		got  string
		want string
	}{
		{"Revision", packet.Revision, revision},
		{"Contracts", packet.Contracts, contracts},
		{"DataModel", packet.DataModel, dataModel},
		{"ThreatModel", packet.ThreatModel, threatModel},
		{"AcceptanceExamples", packet.AcceptanceExamples, examples},
		{"Diff", packet.Diff, diff},
	}
	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("packet.%s = %q, want %q", check.name, check.got, check.want)
		}
	}
	if packet.Binding == "" {
		t.Fatal("assembled packet carries no binding")
	}
	if err := verifyCriticPacketBinding(packet); err != nil {
		t.Errorf("a freshly assembled packet failed its own binding check: %v", err)
	}
}

// TestPIPE093_MissingPartIsRefused proves a missing part is refused at
// assembly with a typed error naming which one, rather than silently
// assembled with a gap (PIPE-093's stated verification). This test fails
// against a constructor that merely concatenates its arguments without
// checking them, which is the defect this ticket exists to prevent.
func TestPIPE093_MissingPartIsRefused(t *testing.T) {
	revision, contracts, dataModel, threatModel, examples, diff := validCriticPacketParts()
	cases := []struct {
		name      string
		blank     string
		wantField string
	}{
		{"revision", "", "critic_packet.revision"},
		{"revision whitespace only", "   \t\n", "critic_packet.revision"},
		{"contracts", "", "critic_packet.contracts"},
		{"data model", "", "critic_packet.data_model"},
		{"threat model", "", "critic_packet.threat_model"},
		{"acceptance examples", "", "critic_packet.acceptance_examples"},
		{"diff", "", "critic_packet.diff"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			args := []string{revision, contracts, dataModel, threatModel, examples, diff}
			switch {
			case strings.HasPrefix(testCase.name, "revision"):
				args[0] = testCase.blank
			case testCase.name == "contracts":
				args[1] = testCase.blank
			case testCase.name == "data model":
				args[2] = testCase.blank
			case testCase.name == "threat model":
				args[3] = testCase.blank
			case testCase.name == "acceptance examples":
				args[4] = testCase.blank
			case testCase.name == "diff":
				args[5] = testCase.blank
			}
			packet, err := assembleCriticPacket(
				args[0], args[1], args[2], args[3], args[4], args[5])
			if err == nil {
				t.Fatalf("missing part %q was silently accepted: %+v",
					testCase.name, packet)
			}
			var valueError *domain.ValueError
			if !errors.As(err, &valueError) {
				t.Fatalf("error is not a *domain.ValueError: %v (%T)", err, err)
			}
			if valueError.Field != testCase.wantField {
				t.Errorf("error field = %q, want %q", valueError.Field, testCase.wantField)
			}
			if packet != (criticPacket{}) {
				t.Errorf("a refused packet was not the zero value: %+v", packet)
			}
		})
	}
}

// TestPIPE093_PacketWhoseRevisionDoesNotMatchItsContentsIsRefused is
// PIPE-093's other stated verification: a packet whose revision does not
// match its contents is refused with a typed error, whether the mismatch
// comes from the revision itself being changed after assembly or from any
// content part being changed while the revision is not.
func TestPIPE093_PacketWhoseRevisionDoesNotMatchItsContentsIsRefused(t *testing.T) {
	revision, contracts, dataModel, threatModel, examples, diff := validCriticPacketParts()
	original, err := assembleCriticPacket(
		revision, contracts, dataModel, threatModel, examples, diff)
	if err != nil {
		t.Fatalf("assembleCriticPacket: %v", err)
	}

	mutate := map[string]func(criticPacket) criticPacket{
		"revision changed, contents reused": func(packet criticPacket) criticPacket {
			packet.Revision = "a-different-revision-entirely"
			return packet
		},
		"contracts changed, revision reused": func(packet criticPacket) criticPacket {
			packet.Contracts = packet.Contracts + " tampered"
			return packet
		},
		"diff changed, revision reused": func(packet criticPacket) criticPacket {
			packet.Diff = "a completely different diff"
			return packet
		},
		"binding blanked out entirely": func(packet criticPacket) criticPacket {
			packet.Binding = ""
			return packet
		},
		"binding corrupted": func(packet criticPacket) criticPacket {
			packet.Binding = packet.Binding + "0"
			return packet
		},
	}
	for name, apply := range mutate {
		t.Run(name, func(t *testing.T) {
			tampered := apply(original)
			err := verifyCriticPacketBinding(tampered)
			if err == nil {
				t.Fatalf("a packet whose revision does not match its contents "+
					"(%s) verified cleanly", name)
			}
			var valueError *domain.ValueError
			if !errors.As(err, &valueError) {
				t.Fatalf("error is not a *domain.ValueError: %v (%T)", err, err)
			}
			if valueError.Field != "critic_packet.binding" {
				t.Errorf("error field = %q, want %q",
					valueError.Field, "critic_packet.binding")
			}
			if !errors.Is(err, domain.ErrInvalidDomainValue) {
				t.Errorf("error does not wrap domain.ErrInvalidDomainValue: %v", err)
			}
		})
	}
}

// TestPIPE093_HandBuiltPacketWithNoBindingIsRefused proves a packet built by
// any means other than assembleCriticPacket -- a literal struct, as a future
// caller or a hostile one might construct -- is refused rather than trusted
// because its fields happen to look complete.
func TestPIPE093_HandBuiltPacketWithNoBindingIsRefused(t *testing.T) {
	revision, contracts, dataModel, threatModel, examples, diff := validCriticPacketParts()
	handBuilt := criticPacket{
		Revision: revision, Contracts: contracts, DataModel: dataModel,
		ThreatModel: threatModel, AcceptanceExamples: examples, Diff: diff,
		// Binding left at its zero value.
	}
	if err := verifyCriticPacketBinding(handBuilt); err == nil {
		t.Fatal("a hand-built packet with no computed binding verified cleanly")
	}
}

// TestPIPE093_AssembleFromWorktreeGathersRealContractsDataModelAndExamples
// proves assembleCriticPacketFromWorktree does real assembly rather than
// just forwarding whatever strings it is given: contracts and the data
// model come from describeContracts/readProducedFunctions over a real
// worktree, and acceptance examples come from parsing the requirement text
// the same way the rest of the pipeline does.
func TestPIPE093_AssembleFromWorktreeGathersRealContractsDataModelAndExamples(t *testing.T) {
	worktree := t.TempDir()
	source := "package main\n\nfunc main() {}\n"
	if err := os.WriteFile(filepath.Join(worktree, "main.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("git", "init", "-q")
	command.Dir = worktree
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, output)
	}

	requirement := "Write a program that does nothing.\n\n<<<ACCEPTANCE\n" +
		"args: \nexpected: \n>>>"
	// A body with only whitespace is not a real acceptance example; use one
	// that actually satisfies parseOneExample's own requirement of a
	// non-empty expected value.
	requirement = "Write a program that does nothing.\n\n<<<ACCEPTANCE\n" +
		"expected: (nothing)\n>>>"

	diff := gitwork.TaskDiff{
		HeadRevision: "0123456789abcdef0123456789abcdef01234567",
		UnifiedDiff:  "diff --git a/main.go b/main.go\n+func main() {}\n",
	}

	packet, err := assembleCriticPacketFromWorktree(
		worktree, requirement, "no externally reachable input", diff)
	if err != nil {
		t.Fatalf("assembleCriticPacketFromWorktree: %v", err)
	}
	if packet.Revision != diff.HeadRevision {
		t.Errorf("packet.Revision = %q, want diff.HeadRevision %q",
			packet.Revision, diff.HeadRevision)
	}
	if !strings.Contains(packet.Contracts, "main") {
		t.Errorf("packet.Contracts does not mention the produced function: %q",
			packet.Contracts)
	}
	if !strings.Contains(packet.DataModel, "main") {
		t.Errorf("packet.DataModel does not mention the produced function: %q",
			packet.DataModel)
	}
	if !strings.Contains(packet.AcceptanceExamples, "nothing") {
		t.Errorf("packet.AcceptanceExamples does not carry the parsed example: %q",
			packet.AcceptanceExamples)
	}
	if packet.Diff != diff.UnifiedDiff {
		t.Errorf("packet.Diff = %q, want %q", packet.Diff, diff.UnifiedDiff)
	}
	if err := verifyCriticPacketBinding(packet); err != nil {
		t.Errorf("a packet assembled from a real worktree failed its own "+
			"binding check: %v", err)
	}
}

// TestPIPE093_AssembleFromWorktreeRefusesWhenTheRequirementNamesNoAcceptanceExample
// proves the live-assembly path inherits the missing-part refusal: a
// requirement with no acceptance examples produces an empty
// AcceptanceExamples part, and assembleCriticPacket refuses it exactly as it
// refuses any other missing part, rather than silently reviewing without
// one.
func TestPIPE093_AssembleFromWorktreeRefusesWhenTheRequirementNamesNoAcceptanceExample(t *testing.T) {
	worktree := t.TempDir()
	source := "package main\n\nfunc main() {}\n"
	if err := os.WriteFile(filepath.Join(worktree, "main.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("git", "init", "-q")
	command.Dir = worktree
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, output)
	}

	diff := gitwork.TaskDiff{
		HeadRevision: "0123456789abcdef0123456789abcdef01234567",
		UnifiedDiff:  "diff --git a/main.go b/main.go\n+func main() {}\n",
	}
	_, err := assembleCriticPacketFromWorktree(
		worktree, "Write a program that does nothing. No examples given.",
		"no externally reachable input", diff)
	if err == nil {
		t.Fatal("a requirement with no acceptance examples was accepted")
	}
	var valueError *domain.ValueError
	if !errors.As(err, &valueError) {
		t.Fatalf("error is not a *domain.ValueError: %v (%T)", err, err)
	}
	if valueError.Field != "critic_packet.acceptance_examples" {
		t.Errorf("error field = %q, want %q",
			valueError.Field, "critic_packet.acceptance_examples")
	}
}
