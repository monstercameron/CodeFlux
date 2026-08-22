package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE134_NewlyMappedPackagesAreClassified is table-driven over every
// standard-library package PIPE-134 adds to capabilityOfImport: io/fs,
// net/rpc, database/sql, os/user, runtime/debug, plus io/ioutil to pin its
// (pre-existing) mapping to its modern equivalent's capability now that it
// is documented rather than merely coincidentally correct.
func TestPIPE134_NewlyMappedPackagesAreClassified(t *testing.T) {
	cases := []struct {
		name            string
		importPath      string
		snippet         string
		wantMeaning     string
		wantNotMeanings []string
	}{
		{
			name:        "io/fs",
			importPath:  "io/fs",
			snippet:     "import \"io/fs\"\n\nfunc main() {\n\tvar _ = fs.ErrNotExist\n}\n",
			wantMeaning: "reads its environment and the filesystem",
		},
		{
			name:        "net/rpc",
			importPath:  "net/rpc",
			snippet:     "import \"net/rpc\"\n\nfunc main() {\n\tvar _ = rpc.DefaultServer\n}\n",
			wantMeaning: "reaches the network",
		},
		{
			name:        "database/sql",
			importPath:  "database/sql",
			snippet:     "import \"database/sql\"\n\nfunc main() {\n\tvar _ = sql.ErrNoRows\n}\n",
			wantMeaning: "reads its environment and the filesystem",
		},
		{
			name:        "os/user",
			importPath:  "os/user",
			snippet:     "import \"os/user\"\n\nfunc main() {\n\tvar _ = user.Current\n}\n",
			wantMeaning: "reads its environment and the filesystem",
		},
		{
			name:        "runtime/debug",
			importPath:  "runtime/debug",
			snippet:     "import \"runtime/debug\"\n\nfunc main() {\n\tvar _ = debug.Stack\n}\n",
			wantMeaning: "calls the operating system directly",
		},
		{
			name:        "io/ioutil (deprecated, modern equivalent's capability)",
			importPath:  "io/ioutil",
			snippet:     "import \"io/ioutil\"\n\nfunc main() {\n\tvar _ = ioutil.Discard\n}\n",
			wantMeaning: "reads its environment and the filesystem",
		},
	}
	for _, tried := range cases {
		t.Run(tried.name, func(t *testing.T) {
			worktree := writeWorktree(t, map[string]string{
				"cmd/thing/main.go": "package main\n\n" + tried.snippet,
			})
			outcome := checkGlobalInvariants(worktree, nil)
			if !outcome.Held {
				t.Fatalf("%s: a plain import was reported as overreaching: %s",
					tried.importPath, outcome.Detail)
			}
			if !strings.Contains(outcome.Detail, tried.wantMeaning) {
				t.Errorf("%s: report %q does not say %q",
					tried.importPath, outcome.Detail, tried.wantMeaning)
			}
			for _, unwanted := range tried.wantNotMeanings {
				if strings.Contains(outcome.Detail, unwanted) {
					t.Errorf("%s: report %q wrongly says %q",
						tried.importPath, outcome.Detail, unwanted)
				}
			}
		})
	}
}

// TestPIPE134_OSArgumentsAreNotConflatedWithFilesystem proves the split both
// directions: a program that only reads os.Args must not be labelled as
// touching the filesystem, and a program that touches the filesystem must
// not be labelled as merely reading arguments. A program doing both must
// report both, distinctly.
func TestPIPE134_OSArgumentsAreNotConflatedWithFilesystem(t *testing.T) {
	argumentsOnly := writeWorktree(t, map[string]string{
		"main.go": "package main\n\nimport \"os\"\n\n" +
			"func main() {\n\t_ = os.Args\n}\n",
	})
	outcome := checkGlobalInvariants(argumentsOnly, nil)
	if !outcome.Held {
		t.Fatalf("reading os.Args was reported as overreaching: %s", outcome.Detail)
	}
	if strings.Contains(outcome.Detail, "filesystem") {
		t.Errorf("reading os.Args was misclassified as touching the filesystem: %q",
			outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "command-line arguments") {
		t.Errorf("reading os.Args was not reported as reading arguments: %q",
			outcome.Detail)
	}

	filesystemOnly := writeWorktree(t, map[string]string{
		"main.go": "package main\n\nimport \"os\"\n\n" +
			"func main() {\n\t_, _ = os.ReadFile(\"x\")\n}\n",
	})
	outcome = checkGlobalInvariants(filesystemOnly, nil)
	if !strings.Contains(outcome.Detail, "filesystem") {
		t.Fatalf("actual filesystem access was not reported: %q", outcome.Detail)
	}
	if strings.Contains(outcome.Detail, "command-line arguments") {
		t.Errorf("a program with no os.Args read was reported as reading "+
			"arguments: %q", outcome.Detail)
	}

	both := writeWorktree(t, map[string]string{
		"main.go": "package main\n\nimport \"os\"\n\n" +
			"func main() {\n\t_ = os.Args\n\t_, _ = os.ReadFile(\"x\")\n}\n",
	})
	outcome = checkGlobalInvariants(both, nil)
	if !strings.Contains(outcome.Detail, "filesystem") {
		t.Errorf("a program touching the filesystem lost that report when it "+
			"also read os.Args: %q", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "command-line arguments") {
		t.Errorf("a program reading os.Args lost that report when it also "+
			"touched the filesystem: %q", outcome.Detail)
	}
}

// TestPIPE134_UnmappedImportFailsClosedRatherThanHarmless pins the
// fail-closed lookup this file adds: an import capabilityOfImport has no
// opinion about is reported as the most capable thing in this vocabulary,
// not silently treated as harmless. It is exercised directly against the
// lookup primitive rather than through checkGlobalInvariants's own
// per-import sweep, which deliberately keeps the opposite (silent-harmless)
// default for the large, curated set of stdlib packages that genuinely touch
// nothing -- see capabilityForStdlibImportOrMostCapable's doc comment for
// why conflating the two would make that report worthless.
func TestPIPE134_UnmappedImportFailsClosedRatherThanHarmless(t *testing.T) {
	if capability, ok := capabilityForStdlibImport("net/rpc"); !ok || capability != pipeline.CapabilityNetwork {
		t.Fatalf("net/rpc should resolve to %q with ok=true, got %q ok=%t",
			pipeline.CapabilityNetwork, capability, ok)
	}
	const unmapped = "example.org/definitely-not-in-the-table"
	if capability, ok := capabilityForStdlibImport(unmapped); ok {
		t.Fatalf("an import never added to the table reported ok=true: %q", capability)
	}
	if got := capabilityForStdlibImportOrMostCapable(unmapped); got != mostCapableCapability {
		t.Errorf("an unmapped import was not treated as most-capable: got %q, want %q",
			got, mostCapableCapability)
	}
	if got := capabilityForStdlibImportOrMostCapable("net/rpc"); got != pipeline.CapabilityNetwork {
		t.Errorf("a mapped import went through the most-capable fallback: got %q, want %q",
			got, pipeline.CapabilityNetwork)
	}
}
