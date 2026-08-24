package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE033_StageIsFiftyFive pins the assigned stage number and name, so a
// later edit to stages.go that silently renumbers or renames it is caught
// here rather than only by the pipeline package's own table tests.
func TestPIPE033_StageIsFiftyFive(t *testing.T) {
	if pipeline.StageDependencyAudit != 55 {
		t.Fatalf("StageDependencyAudit = %d, want 55", pipeline.StageDependencyAudit)
	}
	stage, found := pipeline.StageByNumber(pipeline.StageDependencyAudit)
	if !found {
		t.Fatal("stage 55 is not present in pipeline.Flow")
	}
	if stage.Name != "dependency-audit" {
		t.Fatalf("stage 55 is named %q, want %q", stage.Name, "dependency-audit")
	}
	check, found := pipeline.CheckFor(pipeline.StageDependencyAudit)
	if !found || check.Performer != "AuditDependencies" {
		t.Fatalf("stage 55's Checks entry = %#v, found=%v", check, found)
	}
}

// TestPIPE033_DeclaredInRefinementGates proves this ticket's own stage
// carries a refinement-gate declaration, which
// TestEveryStageThatCanFailIsEitherRefinableOrDeclaredReportOnly
// (agent_refinable_test.go) requires of every stage in pipeline.Flow. A
// missing entry there fails that test already; this asserts the specific
// value PIPE-033 is responsible for.
func TestPIPE033_DeclaredInRefinementGates(t *testing.T) {
	gate, declared := refinementGates["dependency-audit"]
	if !declared {
		t.Fatal(`"dependency-audit" has no entry in refinementGates`)
	}
	if gate != "adversarial" {
		t.Fatalf(`refinementGates["dependency-audit"] = %q, want "adversarial"`, gate)
	}
}

// TestPIPE033_DependencyCheckResult_Validate proves the three-valued
// vocabulary refuses the shapes that let a blank or a zero stand in for "we
// did not look": a status outside the declared three, a Passed carried by
// anything other than measured, and a status that requires a reason but
// carries none.
func TestPIPE033_DependencyCheckResult_Validate(t *testing.T) {
	tests := []struct {
		name    string
		result  DependencyCheckResult
		wantErr bool
	}{
		{"measured and passed, no reason needed", DependencyCheckResult{Status: DependencyMeasured, Passed: true}, false},
		{"measured and failed with findings", DependencyCheckResult{Status: DependencyMeasured, Findings: []string{"x"}}, false},
		{"unmeasured with reason", DependencyCheckResult{Status: DependencyUnmeasured, Reason: "no database"}, false},
		{"not-required with reason", DependencyCheckResult{Status: DependencyNotRequired, Reason: "no dependency"}, false},
		{"invalid status", DependencyCheckResult{Status: "maybe", Reason: "x"}, true},
		{"unmeasured with Passed true", DependencyCheckResult{Status: DependencyUnmeasured, Passed: true, Reason: "x"}, true},
		{"unmeasured with no reason", DependencyCheckResult{Status: DependencyUnmeasured}, true},
		{"not-required with no reason", DependencyCheckResult{Status: DependencyNotRequired}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.result.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestPIPE033_Pinning is table-driven over auditDependencyPinning, proving
// pinning always reports DependencyMeasured (or DependencyNotRequired with
// nothing to pin), and that an unpinned dependency fails and is named.
func TestPIPE033_Pinning(t *testing.T) {
	tests := []struct {
		name         string
		requirements []goModuleRequirement
		checksummed  map[string]bool
		wantStatus   DependencyCheckStatus
		wantPassed   bool
		wantFinding  string // substring expected in Findings; "" means no findings required
	}{
		{
			name:         "no dependencies is not-required",
			requirements: nil,
			checksummed:  map[string]bool{},
			wantStatus:   DependencyNotRequired,
		},
		{
			name: "pinned version with a go.sum content hash passes",
			requirements: []goModuleRequirement{
				{Path: "example.com/good", Version: "v1.2.3"},
			},
			checksummed: map[string]bool{"example.com/good@v1.2.3": true},
			wantStatus:  DependencyMeasured,
			wantPassed:  true,
		},
		{
			name: "version with no go.sum content hash fails",
			requirements: []goModuleRequirement{
				{Path: "example.com/unhashed", Version: "v1.0.0"},
			},
			checksummed: map[string]bool{},
			wantStatus:  DependencyMeasured,
			wantPassed:  false,
			wantFinding: "example.com/unhashed",
		},
		{
			name: "blank version fails",
			requirements: []goModuleRequirement{
				{Path: "example.com/noversion", Version: ""},
			},
			checksummed: map[string]bool{},
			wantStatus:  DependencyMeasured,
			wantPassed:  false,
			wantFinding: "example.com/noversion",
		},
		{
			name: "replaced by an unversioned local path fails",
			requirements: []goModuleRequirement{
				{Path: "example.com/local", Version: "v1.0.0", Replaced: true, ReplacementPinned: false},
			},
			checksummed: map[string]bool{"example.com/local@v1.0.0": true},
			wantStatus:  DependencyMeasured,
			wantPassed:  false,
			wantFinding: "example.com/local",
		},
		{
			name: "replaced by a versioned target passes",
			requirements: []goModuleRequirement{
				{Path: "example.com/forked", Version: "v1.0.0", Replaced: true, ReplacementPinned: true},
			},
			checksummed: map[string]bool{},
			wantStatus:  DependencyMeasured,
			wantPassed:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := auditDependencyPinning(tt.requirements, tt.checksummed)
			if err := result.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			if result.Status != tt.wantStatus {
				t.Fatalf("Status = %q, want %q", result.Status, tt.wantStatus)
			}
			if tt.wantStatus == DependencyMeasured && result.Passed != tt.wantPassed {
				t.Fatalf("Passed = %v, want %v (findings: %v)", result.Passed, tt.wantPassed, result.Findings)
			}
			if tt.wantFinding != "" && !findingsContain(result.Findings, tt.wantFinding) {
				t.Fatalf("Findings %v does not name %q", result.Findings, tt.wantFinding)
			}
		})
	}
}

// TestPIPE033_UnusedDependencies is table-driven over auditUnusedDependencies,
// proving an unused direct dependency is named and that an indirect
// dependency with no direct import is not a finding.
func TestPIPE033_UnusedDependencies(t *testing.T) {
	tests := []struct {
		name         string
		requirements []goModuleRequirement
		imports      []string
		wantStatus   DependencyCheckStatus
		wantPassed   bool
		wantFinding  string
	}{
		{
			name:         "no direct dependency is not-required",
			requirements: []goModuleRequirement{{Path: "example.com/indirect", Indirect: true}},
			imports:      nil,
			wantStatus:   DependencyNotRequired,
		},
		{
			name:         "imported direct dependency passes",
			requirements: []goModuleRequirement{{Path: "example.com/used"}},
			imports:      []string{"example.com/used", "example.com/used/sub"},
			wantStatus:   DependencyMeasured,
			wantPassed:   true,
		},
		{
			name:         "unimported direct dependency fails and is named",
			requirements: []goModuleRequirement{{Path: "example.com/unused"}},
			imports:      []string{"example.com/other"},
			wantStatus:   DependencyMeasured,
			wantPassed:   false,
			wantFinding:  "example.com/unused",
		},
		{
			name:         "unimported indirect dependency is not a finding",
			requirements: []goModuleRequirement{{Path: "example.com/direct"}, {Path: "example.com/transitive", Indirect: true}},
			imports:      []string{"example.com/direct"},
			wantStatus:   DependencyMeasured,
			wantPassed:   true,
		},
		{
			name:         "a subpackage import counts as used, an unrelated similarly-named module does not",
			requirements: []goModuleRequirement{{Path: "golang.org/x/net"}},
			imports:      []string{"golang.org/x/network/unrelated"},
			wantStatus:   DependencyMeasured,
			wantPassed:   false,
			wantFinding:  "golang.org/x/net",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := auditUnusedDependencies(tt.requirements, tt.imports)
			if err := result.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			if result.Status != tt.wantStatus {
				t.Fatalf("Status = %q, want %q", result.Status, tt.wantStatus)
			}
			if tt.wantStatus == DependencyMeasured && result.Passed != tt.wantPassed {
				t.Fatalf("Passed = %v, want %v (findings: %v)", result.Passed, tt.wantPassed, result.Findings)
			}
			if tt.wantFinding != "" && !findingsContain(result.Findings, tt.wantFinding) {
				t.Fatalf("Findings %v does not name %q", result.Findings, tt.wantFinding)
			}
		})
	}
}

// TestPIPE033_LicenceCompatibility is table-driven over
// auditLicenceCompatibility, proving DependencyMeasured only when the local
// module cache holds every examined licence, DependencyUnmeasured naming
// exactly which are missing otherwise, and a copyleft licence failing by
// name.
func TestPIPE033_LicenceCompatibility(t *testing.T) {
	const mitText = "MIT License\n\nPermission is hereby granted, free of charge, ..."
	const bsdText = "Copyright (c) Example.\n\nRedistribution and use in source and binary forms, with or without\nmodification, are permitted ..."
	const apacheText = "                                 Apache License\n                           Version 2.0, January 2004"
	const gplText = "                    GNU GENERAL PUBLIC LICENSE\n                       Version 3, 29 June 2007"

	tests := []struct {
		name        string
		licences    []dependencyLicence
		wantStatus  DependencyCheckStatus
		wantPassed  bool
		wantFinding string
	}{
		{
			name:       "no dependencies is not-required",
			licences:   nil,
			wantStatus: DependencyNotRequired,
		},
		{
			name: "all permissive licences pass",
			licences: []dependencyLicence{
				{Path: "example.com/a", Version: "v1", Available: true, Text: mitText},
				{Path: "example.com/b", Version: "v1", Available: true, Text: bsdText},
				{Path: "example.com/c", Version: "v1", Available: true, Text: apacheText},
			},
			wantStatus: DependencyMeasured,
			wantPassed: true,
		},
		{
			name: "a copyleft licence fails and is named",
			licences: []dependencyLicence{
				{Path: "example.com/a", Version: "v1", Available: true, Text: mitText},
				{Path: "example.com/gpl", Version: "v1", Available: true, Text: gplText},
			},
			wantStatus:  DependencyMeasured,
			wantPassed:  false,
			wantFinding: "example.com/gpl",
		},
		{
			name: "a dependency with no cached licence is unmeasured, not a silent pass",
			licences: []dependencyLicence{
				{Path: "example.com/a", Version: "v1", Available: true, Text: mitText},
				{Path: "example.com/uncached", Version: "v2", Available: false},
			},
			wantStatus:  DependencyUnmeasured,
			wantFinding: "example.com/uncached@v2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := auditLicenceCompatibility(tt.licences)
			if err := result.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			if result.Status != tt.wantStatus {
				t.Fatalf("Status = %q, want %q (reason: %q)", result.Status, tt.wantStatus, result.Reason)
			}
			if tt.wantStatus == DependencyMeasured && result.Passed != tt.wantPassed {
				t.Fatalf("Passed = %v, want %v (findings: %v)", result.Passed, tt.wantPassed, result.Findings)
			}
			if tt.wantFinding != "" {
				combined := append(append([]string{}, result.Findings...), result.Reason)
				if !findingsContain(combined, tt.wantFinding) {
					t.Fatalf("neither Findings %v nor Reason %q names %q", result.Findings, result.Reason, tt.wantFinding)
				}
			}
		})
	}
}

// TestPIPE033_LGPLAndAGPLAreNotMisreportedAsPlainGPL proves
// classifyLicenceText tries the more specific copyleft patterns first, so an
// LGPL or AGPL file — both of which contain the substring "GNU * GENERAL
// PUBLIC LICENSE" a plain GPL match would also catch — is not misclassified
// under the wrong family.
func TestPIPE033_LGPLAndAGPLAreNotMisreportedAsPlainGPL(t *testing.T) {
	tests := []struct {
		name       string
		text       string
		wantFamily string
	}{
		{"AGPL", "GNU AFFERO GENERAL PUBLIC LICENSE\nVersion 3", "AGPL"},
		{"LGPL", "GNU LESSER GENERAL PUBLIC LICENSE\nVersion 3", "LGPL"},
		{"plain GPL", "GNU GENERAL PUBLIC LICENSE\nVersion 3", "GPL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			family, permissive := classifyLicenceText(tt.text)
			if family != tt.wantFamily {
				t.Fatalf("classifyLicenceText(%q) family = %q, want %q", tt.name, family, tt.wantFamily)
			}
			if permissive {
				t.Fatalf("classifyLicenceText(%q) reported permissive, want incompatible", tt.name)
			}
		})
	}
}

// TestPIPE033_KnownVulnerabilities is table-driven over
// auditKnownVulnerabilities, proving an unavailable vulnerability database
// (or scanning tool) always yields DependencyUnmeasured and never
// DependencyMeasured/Passed, regardless of which piece is missing — this
// function does not invoke a scan even when both report available, because
// PIPE-033 does not wire the invocation itself.
func TestPIPE033_KnownVulnerabilities(t *testing.T) {
	requirement := []goModuleRequirement{{Path: "example.com/a", Version: "v1.0.0"}}
	tests := []struct {
		name       string
		reqs       []goModuleRequirement
		tool       bool
		database   bool
		wantStatus DependencyCheckStatus
	}{
		{"no dependencies is not-required", nil, false, false, DependencyNotRequired},
		{"neither tool nor database available", requirement, false, false, DependencyUnmeasured},
		{"tool available, database missing", requirement, true, false, DependencyUnmeasured},
		{"database available, tool missing", requirement, false, true, DependencyUnmeasured},
		{"both available", requirement, true, true, DependencyUnmeasured},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := auditKnownVulnerabilities(tt.reqs, tt.tool, tt.database, "unavailable")
			if err := result.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			if result.Status != tt.wantStatus {
				t.Fatalf("Status = %q, want %q", result.Status, tt.wantStatus)
			}
			if result.Status == DependencyMeasured || result.Passed {
				t.Fatalf("known-vulnerabilities reported measured/passed with no scan having run: %#v", result)
			}
		})
	}
}

// TestPIPE033_DiscoverVulnerabilityToolingReportsUnavailableInThisRepository
// proves the glue that looks for a pinned scanner and offline database
// finds neither in an empty worktree — the honest state of this repository
// as of PIPE-033 (no pinned govulncheck-equivalent, no vendored vulnerability
// database).
func TestPIPE033_DiscoverVulnerabilityToolingReportsUnavailableInThisRepository(t *testing.T) {
	worktree := writeWorktree(t, nil)
	tool, database, reason := discoverVulnerabilityTooling(worktree)
	if tool {
		t.Fatal("tool reported available with none vendored")
	}
	if database {
		t.Fatal("database reported available with none vendored")
	}
	if reason == "" {
		t.Fatal("no reason given for an unmeasured vulnerability check")
	}
}

// TestPIPE033_BudgetMembership is table-driven over
// auditDependencyBudgetMembership, proving a dependency outside the
// admitted budget fails, and that an audit run before stage 48 has
// recorded a budget reports unmeasured rather than a false failure.
func TestPIPE033_BudgetMembership(t *testing.T) {
	requirements := []goModuleRequirement{
		{Path: "example.com/admitted", Version: "v1.0.0"},
		{Path: "example.com/rogue", Version: "v1.0.0"},
	}
	admittedBudget, err := pipeline.NewDependencyBudget([]pipeline.DependencyBudgetEntry{
		{
			Name:          "example.com/admitted",
			Admitted:      true,
			Pin:           pipeline.DependencyPin{Version: "v1.0.0", Mechanism: "go.sum"},
			Justification: "reduces risk versus writing it ourselves",
		},
	})
	if err != nil {
		t.Fatalf("NewDependencyBudget: %v", err)
	}

	tests := []struct {
		name           string
		requirements   []goModuleRequirement
		imports        []string
		budget         pipeline.DependencyBudget
		budgetComputed bool
		wantStatus     DependencyCheckStatus
		wantPassed     bool
		wantFinding    string
	}{
		{
			// The rung-1 pass-6 shape: every requirement is a scaffold-
			// inherited indirect module no produced line imports. The budget
			// governs the work's own choices, of which there are none.
			name: "scaffold-inherited indirect modules are not the work's choice",
			requirements: []goModuleRequirement{
				{Path: "modernc.org/sqlite", Version: "v1.55.0", Indirect: true},
				{Path: "golang.org/x/sys", Version: "v0.46.0", Indirect: true},
			},
			budget:         pipeline.DependencyBudget{},
			budgetComputed: true,
			wantStatus:     DependencyNotRequired,
		},
		{
			// An indirect module the produced source DOES import is the
			// work's choice and is judged against the budget.
			name: "an imported indirect module is judged",
			requirements: []goModuleRequirement{
				{Path: "modernc.org/sqlite", Version: "v1.55.0", Indirect: true},
			},
			imports:        []string{"modernc.org/sqlite"},
			budget:         pipeline.DependencyBudget{},
			budgetComputed: true,
			wantStatus:     DependencyMeasured,
			wantPassed:     false,
			wantFinding:    "modernc.org/sqlite",
		},
		{
			name:         "no dependencies is not-required",
			requirements: nil,
			wantStatus:   DependencyNotRequired,
		},
		{
			name:           "budget not yet computed is unmeasured, not a false failure",
			requirements:   requirements,
			budgetComputed: false,
			wantStatus:     DependencyUnmeasured,
		},
		{
			name:           "a dependency outside the admitted budget fails and is named",
			requirements:   requirements,
			budget:         admittedBudget,
			budgetComputed: true,
			wantStatus:     DependencyMeasured,
			wantPassed:     false,
			wantFinding:    "example.com/rogue",
		},
		{
			name:           "every examined dependency admitted passes",
			requirements:   requirements[:1],
			budget:         admittedBudget,
			budgetComputed: true,
			wantStatus:     DependencyMeasured,
			wantPassed:     true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := auditDependencyBudgetMembership(tt.requirements, tt.imports, tt.budget, tt.budgetComputed)
			if err := result.Validate(); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			if result.Status != tt.wantStatus {
				t.Fatalf("Status = %q, want %q", result.Status, tt.wantStatus)
			}
			if tt.wantStatus == DependencyMeasured && result.Passed != tt.wantPassed {
				t.Fatalf("Passed = %v, want %v (findings: %v)", result.Passed, tt.wantPassed, result.Findings)
			}
			if tt.wantFinding != "" && !findingsContain(result.Findings, tt.wantFinding) {
				t.Fatalf("Findings %v does not name %q", result.Findings, tt.wantFinding)
			}
		})
	}
}

// TestPIPE033_ParseGoModRequirements proves the hand-written go.mod scanner
// reads direct and indirect requirements and resolves a replace directive
// against the requirement it substitutes, including the local-path case
// that pins nothing.
func TestPIPE033_ParseGoModRequirements(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"go.mod": `module codeflux.test/workspace

go 1.26.0

require (
	example.com/direct v1.2.3
	example.com/indirect v0.1.0 // indirect
)

require example.com/single v2.0.0

replace example.com/direct => ../local/fork
`,
	})
	requirements, err := parseGoModRequirements(filepath.Join(worktree, "go.mod"))
	if err != nil {
		t.Fatalf("parseGoModRequirements: %v", err)
	}
	byPath := make(map[string]goModuleRequirement, len(requirements))
	for _, requirement := range requirements {
		byPath[requirement.Path] = requirement
	}

	direct, ok := byPath["example.com/direct"]
	if !ok {
		t.Fatal("example.com/direct not parsed")
	}
	if direct.Indirect {
		t.Fatal("example.com/direct reported indirect")
	}
	if !direct.Replaced || direct.ReplacementPinned {
		t.Fatalf("example.com/direct replace = %+v, want Replaced=true, ReplacementPinned=false", direct)
	}

	indirect, ok := byPath["example.com/indirect"]
	if !ok {
		t.Fatal("example.com/indirect not parsed")
	}
	if !indirect.Indirect {
		t.Fatal("example.com/indirect not reported indirect")
	}

	single, ok := byPath["example.com/single"]
	if !ok || single.Version != "v2.0.0" {
		t.Fatalf("example.com/single = %+v, ok=%v", single, ok)
	}
}

// TestPIPE033_AuditDependencies_EndToEnd exercises AuditDependencies (stage
// 55's performer) against a real worktree: a go.mod/go.sum with one pinned,
// used dependency and one unpinned, unused one, proving the glue that reads
// the worktree ties the pure checks together correctly rather than only the
// pure functions in isolation.
func TestPIPE033_AuditDependencies_EndToEnd(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"go.mod": `module codeflux.test/workspace

go 1.26.0

require (
	example.com/used v1.0.0
	example.com/unused v2.0.0
)
`,
		"go.sum": "example.com/used v1.0.0 h1:abcdef=\nexample.com/used v1.0.0/go.mod h1:ghijkl=\n",
		"main.go": `package main

import "example.com/used"

func main() { used.Do() }
`,
	})

	report, err := AuditDependencies(worktree, pipeline.DependencyBudget{}, false)
	if err != nil {
		t.Fatalf("AuditDependencies: %v", err)
	}

	if len(report.Examined) != 2 {
		t.Fatalf("Examined = %v, want 2 entries", report.Examined)
	}

	if report.Pinning.Status != DependencyMeasured || report.Pinning.Passed {
		t.Fatalf("Pinning = %+v, want measured and failed (example.com/unused has no go.sum hash)", report.Pinning)
	}
	if !findingsContain(report.Pinning.Findings, "example.com/unused") {
		t.Fatalf("Pinning.Findings %v does not name example.com/unused", report.Pinning.Findings)
	}

	if report.UnusedDependencies.Status != DependencyMeasured || report.UnusedDependencies.Passed {
		t.Fatalf("UnusedDependencies = %+v, want measured and failed", report.UnusedDependencies)
	}
	if !findingsContain(report.UnusedDependencies.Findings, "example.com/unused") {
		t.Fatalf("UnusedDependencies.Findings %v does not name example.com/unused", report.UnusedDependencies.Findings)
	}

	// Neither dependency's licence is cached anywhere on this machine, so
	// licence compatibility must be honestly unmeasured, never a fabricated
	// pass.
	if report.LicenceCompatibility.Status != DependencyUnmeasured {
		t.Fatalf("LicenceCompatibility = %+v, want unmeasured", report.LicenceCompatibility)
	}

	if report.KnownVulnerabilities.Status != DependencyUnmeasured || report.KnownVulnerabilities.Passed {
		t.Fatalf("KnownVulnerabilities = %+v, want unmeasured and not passed", report.KnownVulnerabilities)
	}

	// budgetComputed was false, so budget membership must be unmeasured
	// rather than a false failure against a budget nobody produced yet.
	if report.BudgetMembership.Status != DependencyUnmeasured {
		t.Fatalf("BudgetMembership = %+v, want unmeasured", report.BudgetMembership)
	}
}

// TestPIPE033_EscapeModulePathSegment proves the module-cache escaping
// matches Go's own convention — an exclamation mark before the lowercased
// form of every uppercase letter — which is what lets a capitalised import
// path (github.com/monstercameron/GoWebComponents) resolve to its real
// cache directory.
func TestPIPE033_EscapeModulePathSegment(t *testing.T) {
	got := escapeModulePathSegment("github.com/monstercameron/GoWebComponents")
	want := "github.com/monstercameron/!go!web!components"
	if got != want {
		t.Fatalf("escapeModulePathSegment = %q, want %q", got, want)
	}
}

// TestPIPE033_ResolveLicences proves a dependency present in the supplied
// cache directory is read, and one absent is reported unavailable rather
// than erroring the whole audit.
func TestPIPE033_ResolveLicences(t *testing.T) {
	cacheDir := t.TempDir()
	moduleDir := filepath.Join(cacheDir, "example.com/present@v1.0.0")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "LICENSE"), []byte("MIT License"), 0o600); err != nil {
		t.Fatal(err)
	}

	requirements := []goModuleRequirement{
		{Path: "example.com/present", Version: "v1.0.0"},
		{Path: "example.com/absent", Version: "v2.0.0"},
	}
	licences := resolveLicences(requirements, cacheDir)
	if len(licences) != 2 {
		t.Fatalf("resolveLicences returned %d entries, want 2", len(licences))
	}
	byPath := make(map[string]dependencyLicence, len(licences))
	for _, licence := range licences {
		byPath[licence.Path] = licence
	}
	if !byPath["example.com/present"].Available {
		t.Fatal("example.com/present reported unavailable despite a cached LICENSE file")
	}
	if byPath["example.com/absent"].Available {
		t.Fatal("example.com/absent reported available with nothing cached")
	}
}

// findingsContain reports whether any entry in values contains substr.
func findingsContain(values []string, substr string) bool {
	for _, value := range values {
		if strings.Contains(value, substr) {
			return true
		}
	}
	return false
}
