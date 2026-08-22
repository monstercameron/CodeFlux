package coordinator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The fixture module's declared dependencies (PIPE-149f).
//
// THE DEFECT. Rungs 151 and up are the work a company actually ships, and
// several of them name a real dependency in the requirement itself. Rung 151
// says the store is "a real SQLite database opened through database/sql with
// the pure-Go driver modernc.org/sqlite, which the repository already depends
// on". That last clause was false. initializeCoordinatorGitRepository seeded
//
//	module codeflux.test/workspace
//	go 1.26.0
//
// and nothing else, so the fixture the run writes into could not resolve the
// driver the requirement mandates. The claim is true of the CODEFLUX
// repository; it was never true of the workspace.
//
// Measured on 2026-08-22: rung 151 pass 2 planned correctly, wrote a program
// that imported the mandated driver, and failed with "no required module
// provides package modernc.org/sqlite". No amount of pipeline work can pass a
// rung whose fixture cannot compile the answer.
//
// WHY INDIRECT. Stage 55, dependency-audit, reports an UNUSED DIRECT
// dependency as a finding. Around a hundred and fifty rungs never touch
// SQLite, and seeding it as a direct requirement would hand every one of them
// a finding for a dependency they were given rather than chose. An
// `// indirect` marker is a comment on a requirement that is otherwise
// identical: the module still resolves, and the audit's direct-dependency
// check does not fire. Proven offline by
// TestPIPE149f_TheFixtureModuleResolvesItsSeededDependencies.
//
// WHY THE VERSIONS ARE READ AND NOT WRITTEN. Every module below is one this
// repository already requires, so the version is taken from the repository's
// own go.mod at fixture time. A hardcoded version would drift the day
// somebody upgrades the driver, and it would drift silently, surfacing as a
// paid rung failing to compile rather than as a test.

// fixtureModulePaths are the modules the fixture workspace must be able to
// resolve. It is the driver plus the transitive set `go build` needs when a
// program imports it, which is fixed by the driver's own go.mod rather than
// chosen here.
var fixtureModulePaths = []string{
	"github.com/dustin/go-humanize",
	"github.com/mattn/go-isatty",
	"github.com/ncruces/go-strftime",
	"github.com/remyoudompheng/bigfft",
	"golang.org/x/sys",
	"modernc.org/libc",
	"modernc.org/mathutil",
	"modernc.org/memory",
	"modernc.org/sqlite",
}

var goModuleRequireLine = regexp.MustCompile(`(?m)^\s*([^\s/][^\s]*)\s+(v[^\s]+)`)

// fixtureGoMod renders the workspace go.mod, taking every version from the
// repository's own.
func fixtureGoMod(t *testing.T) string {
	t.Helper()
	versions := repositoryModuleVersions(t)
	var builder strings.Builder
	builder.WriteString("module codeflux.test/workspace\n\ngo 1.26.0\n\nrequire (\n")
	for _, path := range fixtureModulePaths {
		version, present := versions[path]
		if !present {
			t.Fatalf("the fixture wants %q but this repository no longer requires it; "+
				"update fixtureModulePaths together with the repository's go.mod", path)
		}
		builder.WriteString(fmt.Sprintf("\t%s %s // indirect\n", path, version))
	}
	builder.WriteString(")\n")
	return builder.String()
}

// repositoryModuleVersions reads this repository's go.mod into path->version.
func repositoryModuleVersions(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repositoryRootForTest(t), "go.mod"))
	if err != nil {
		t.Fatalf("reading the repository go.mod the fixture derives its versions from: %v", err)
	}
	versions := map[string]string{}
	for _, match := range goModuleRequireLine.FindAllStringSubmatch(string(raw), -1) {
		if match[1] == "module" || match[1] == "go" || match[1] == "require" {
			continue
		}
		versions[match[1]] = match[2]
	}
	return versions
}

// fixtureGoSum is the repository's own go.sum.
//
// A superset is correct and a subset is not: go verifies the hashes of what it
// actually loads and ignores the rest, so copying the whole file cannot be
// wrong, while hand-selecting lines can miss a transitive one and fail only
// for the rung unlucky enough to need it.
func fixtureGoSum(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repositoryRootForTest(t), "go.sum"))
	if err != nil {
		t.Fatalf("reading the repository go.sum the fixture copies: %v", err)
	}
	return string(raw)
}

// runGoInDirectory runs one go command in a directory with the module proxy
// off.
//
// The proxy is off on purpose. The question these tests ask is whether the
// seed is resolvable from what the machine already has, because a ladder rung
// runs in a sandbox with no network; a test that quietly downloaded the
// difference would pass while the rung it is protecting still failed.
func runGoInDirectory(t *testing.T, directory string, arguments ...string) (string, error) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "go", arguments...)
	command.Dir = directory
	command.Env = append(os.Environ(), "GOPROXY=off", "GOFLAGS=")
	output, err := command.CombinedOutput()
	return string(output), err
}

// TestPIPE149f_TheFixtureModuleResolvesItsSeededDependencies builds a program
// importing the mandated driver inside a freshly seeded fixture, with the
// proxy off, so the check is that the module cache alone is enough.
//
// This is the test that has to exist. The failure it replaces was a paid
// ladder rung compiling nothing, and the whole point of seeding versions from
// the repository rather than writing them down is that a drift shows up here.
func TestPIPE149f_TheFixtureModuleResolvesItsSeededDependencies(t *testing.T) {
	workspace := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", fixtureGoMod(t))
	write("go.sum", fixtureGoSum(t))
	write("main.go", "package main\n\nimport (\n\t\"database/sql\"\n\n\t_ \"modernc.org/sqlite\"\n)\n\n"+
		"func main() {\n\tdatabase, err := sql.Open(\"sqlite\", \":memory:\")\n"+
		"\tif err != nil {\n\t\tpanic(err)\n\t}\n\tdatabase.Close()\n}\n")

	output, err := runGoInDirectory(t, workspace, "build", "./...")
	if err != nil {
		t.Fatalf("a freshly seeded fixture cannot compile the driver rung 151 mandates: %v\n%s", err, output)
	}
}

// TestPIPE149f_TheSeededRequirementsAreIndirect pins the reason the seeding is
// safe for the rungs that do not use SQLite: stage 55 reports unused DIRECT
// dependencies, and none of these are direct.
func TestPIPE149f_TheSeededRequirementsAreIndirect(t *testing.T) {
	for _, line := range strings.Split(fixtureGoMod(t), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "modernc.org/") && !strings.HasPrefix(trimmed, "github.com/") &&
			!strings.HasPrefix(trimmed, "golang.org/") {
			continue
		}
		if !strings.HasSuffix(trimmed, "// indirect") {
			t.Fatalf("seeded requirement %q is direct; every rung that does not use it "+
				"would collect an unused-dependency finding for a dependency it was given", trimmed)
		}
	}
}

// TestPIPE149f_TheSeededGoModIsReadonlyClean proves the seed is complete:
// building it must not want to edit go.mod, because the stage checks run under
// the default readonly module mode and a missing transitive requirement is an
// error there rather than something go quietly adds.
func TestPIPE149f_TheSeededGoModIsReadonlyClean(t *testing.T) {
	workspace := t.TempDir()
	seeded := fixtureGoMod(t)
	for name, content := range map[string]string{
		"go.mod":  seeded,
		"go.sum":  fixtureGoSum(t),
		"main.go": "package main\n\nimport _ \"modernc.org/sqlite\"\n\nfunc main() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if output, err := runGoInDirectory(t, workspace, "build", "./..."); err != nil {
		t.Fatalf("readonly build failed: %v\n%s", err, output)
	}
	after, err := os.ReadFile(filepath.Join(workspace, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != seeded {
		t.Fatalf("the build rewrote go.mod, so the seed is incomplete.\n--- before ---\n%s\n--- after ---\n%s",
			seeded, after)
	}
}
