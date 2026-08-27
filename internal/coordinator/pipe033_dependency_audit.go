package coordinator

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-033 (stage 55, dependency-audit). Four checks — pinning, known
// vulnerabilities, licence compatibility, and unused dependencies — against
// the PIPE-026 budget (pipeline.DependencyBudget, whose Entries accessor
// this file consumes rather than re-deriving the budget itself).
//
// The four checks have very different evidence quality, and the point of
// keeping them apart — DependencyCheckResult per check, never one combined
// boolean — is that a weak one must never borrow credibility from a strong
// one:
//
//   - Pinning is decided entirely from go.mod and go.sum, both inside the
//     worktree: always measured.
//   - Unused dependencies is decided by parsing every .go file's own import
//     declarations with go/parser: always measured.
//   - Licence compatibility is decidable offline only when the local module
//     cache holds a licence file for every examined dependency. When it
//     does not, the check reports unmeasured with the missing modules
//     named, never a silent pass.
//   - Known vulnerabilities normally needs govulncheck and a vulnerability
//     database, both of which need network access this session does not
//     have standing approval for (run-live is denied). Neither is vendored
//     or pinned anywhere in this repository as of this ticket (see
//     cmd/codeflux-dev/bootstrap.go's pinned tool set and .artifacts), so
//     this check always reports unmeasured with the reason. Reporting
//     "none found" because nothing ran would be dishonest evidence — worse
//     than reporting nothing.
//
// What is Unestablished, the same honestly-stated gap PIPE-023, PIPE-024,
// PIPE-025, PIPE-026, and PIPE-085 left themselves: nothing in
// AgentExecution.Run (agent_execution.go, not owned by this lane, and
// reserved for the single wiring packet) yet calls AuditDependencies and
// records this stage's ledger row through pipelineLedger.

// DependencyCheckStatus is the three-valued outcome of one of the four
// dependency-audit checks (or of budget membership). There is no fourth,
// implicit state: a check that did not run must say so explicitly as
// DependencyUnmeasured rather than being left as a blank string or a false
// Passed that reads identically to "measured and found compliant".
type DependencyCheckStatus string

const (
	// DependencyMeasured means the check actually ran and Passed reports a
	// real verdict.
	DependencyMeasured DependencyCheckStatus = "measured"
	// DependencyUnmeasured means the check applies but could not be
	// evaluated this run — Reason says why, and Passed carries no meaning.
	DependencyUnmeasured DependencyCheckStatus = "unmeasured"
	// DependencyNotRequired means the check does not apply — a
	// standard-library-only program has nothing to pin, use, licence, or
	// scan.
	DependencyNotRequired DependencyCheckStatus = "not-required"
)

// IsValid reports whether status is one of the three declared values.
func (status DependencyCheckStatus) IsValid() bool {
	switch status {
	case DependencyMeasured, DependencyUnmeasured, DependencyNotRequired:
		return true
	default:
		return false
	}
}

// DependencyCheckResult is one evidence identity's outcome: one of the four
// checks, or budget membership, each reported on its own terms rather than
// folded into a shared pass/fail.
type DependencyCheckResult struct {
	Status DependencyCheckStatus
	// Passed is meaningful only when Status is DependencyMeasured. A false
	// zero value is a real "measured and failed", never a stand-in for
	// "did not look" — Status is what carries that distinction.
	Passed bool
	// Findings names every dependency this check flagged, one entry per
	// violation, so a reader learns which dependency and why rather than
	// only that something failed.
	Findings []string
	// Reason is required whenever Status is not DependencyMeasured: why the
	// check could not run (DependencyUnmeasured) or why it does not apply
	// (DependencyNotRequired).
	Reason string
}

// Validate refuses a status outside the declared three, a Passed carried by
// anything other than DependencyMeasured, and a blank Reason on a status
// that requires one — the shapes of "we did not look" silently standing in
// for a real answer.
func (result DependencyCheckResult) Validate() error {
	if !result.Status.IsValid() {
		return fmt.Errorf(
			"dependency check status %q is none of measured/unmeasured/not-required",
			result.Status)
	}
	if result.Status != DependencyMeasured && result.Passed {
		return fmt.Errorf(
			"dependency check carries Passed true while Status is %q, not measured",
			result.Status)
	}
	if result.Status != DependencyMeasured && strings.TrimSpace(result.Reason) == "" {
		return fmt.Errorf("dependency check with status %q carries no reason", result.Status)
	}
	return nil
}

// DependencyAuditReport is PIPE-033's whole output: the four independent
// checks, budget membership, and the dependency set they were run against.
type DependencyAuditReport struct {
	// Examined is every module path go.mod requires, direct and indirect,
	// in the order go.mod declares them.
	Examined             []string
	Pinning              DependencyCheckResult
	UnusedDependencies   DependencyCheckResult
	LicenceCompatibility DependencyCheckResult
	KnownVulnerabilities DependencyCheckResult
	// BudgetMembership reports which examined dependencies fall outside
	// the PIPE-026 budget's admitted set — a separate assertion from the
	// four checks above, not a fifth evidence identity folded into any of
	// them, because "is this dependency allowed at all" and "is the
	// dependency we already decided to allow behaving" are different
	// questions with different remedies.
	BudgetMembership DependencyCheckResult
}

// dependencyCheckNames are the five evidence identities, in the order a
// verdict should read them, so two callers cannot report the same report in
// two orders.
var dependencyCheckNames = []string{
	"pinning", "unused-dependencies", "licence-compatibility",
	"known-vulnerabilities", "budget-membership",
}

// results pairs each evidence identity with its own result, so a caller
// iterating them cannot silently drop one by forgetting a field.
func (report DependencyAuditReport) results() map[string]DependencyCheckResult {
	return map[string]DependencyCheckResult{
		"pinning":               report.Pinning,
		"unused-dependencies":   report.UnusedDependencies,
		"licence-compatibility": report.LicenceCompatibility,
		"known-vulnerabilities": report.KnownVulnerabilities,
		"budget-membership":     report.BudgetMembership,
	}
}

// Claims splits the five checks into what this audit measured and what it did
// not (PIPE-164e).
//
// THIS IS THE AGGREGATE-GREEN KILLER FOR STAGE 55, and the reason it lives
// here rather than in the caller: known-vulnerabilities reports unmeasured on
// every run by construction -- no pinned scanner and no offline database exist
// in this repository -- so every green stage-55 row is green over a dimension
// nothing looked at. The caller (auditDependencyStage, agent_stage_appended.go)
// carries that fact in its detail prose and its per-check evidence keys and
// then records SATISFIED anyway, which PIPE-163i pinned as today's honest
// claim. Handing it a StageClaims makes the disclosure structural and the
// eventual verdict fix a one-line read of Unmeasured rather than a re-derivation.
//
// A not-required check appears in NEITHER list: it does not apply to this
// program, which is a third thing and must not be counted as either.
func (report DependencyAuditReport) Claims() pipeline.StageClaims {
	var claims pipeline.StageClaims
	results := report.results()
	for _, name := range dependencyCheckNames {
		result := results[name]
		switch result.Status {
		case DependencyMeasured:
			claims.Measured = append(claims.Measured, name)
		case DependencyUnmeasured:
			claims.Unmeasured = append(claims.Unmeasured, name+": "+result.Reason)
		}
	}
	// The scope split PIPE-163i found and this ticket asked to carry as data:
	// two of the five checks apply the introduced/touched scoping and three do
	// not, so a reader of a green row cannot otherwise tell that the licence
	// and pinning verdicts covered modules the work never chose.
	claims.Unmeasured = append(claims.Unmeasured,
		"the introduced/touched scope for pinning, licence-compatibility and "+
			"known-vulnerabilities: those three are asked of the whole go.mod, "+
			"while unused-dependencies and budget-membership exclude "+
			"scaffold-inherited indirect modules the produced source never imports")
	return claims
}

// Population is the dependency set this audit quantified over (PIPE-164e).
//
// Derived, and unscoped on purpose: it is go.mod's own require list, which is
// exactly what three of the five checks examine. The scope caveat rides in
// Claims rather than here, because the list really was derived -- what is
// partial is which checks narrow it, and that is a claim about the checks.
func (report DependencyAuditReport) Population() pipeline.StagePopulation {
	return pipeline.StagePopulation{
		Subject: "dependencies", Examined: len(report.Examined),
		Derivation:    pipeline.DerivationDerived,
		EstablishedBy: "go.mod's require list, direct and indirect",
	}
}

// goModuleRequirement is one dependency requirement as parsed from go.mod,
// resolved against any replace directive naming it.
type goModuleRequirement struct {
	Path     string
	Version  string
	Indirect bool
	// Replaced is true when a replace directive substitutes this
	// requirement. ReplacementPinned says whether the substitute itself
	// names a version — false for a bare local filesystem replace, which
	// is unpinnable by construction: nothing holds a filesystem path to a
	// particular content.
	Replaced          bool
	ReplacementPinned bool
}

// dependencyLicence is one dependency's licence file, as found (or not
// found) in the local module cache.
type dependencyLicence struct {
	Path      string
	Version   string
	Available bool
	Text      string
}

// AuditDependencies is stage 55's performer. It reads worktree's go.mod and
// go.sum, parses every .go file's own imports, reads licence files from the
// local module cache, and checks the examined set against budget — the
// caller's own DependencyBudget from stage 48, since nothing durable ties a
// worktree to the run that produced it and PIPE-033 is not the stage that
// records that binding.
//
// budgetComputed distinguishes "stage 48 ran and produced this budget" from
// "stage 48 has not run yet for this attempt" — an empty DependencyBudget is
// ambiguous between the two (a genuinely dependency-free program has an
// honest empty budget too), so the caller states which it means rather than
// this function guessing from an empty Entries() slice.
// Interface (PIPE-163l).
//
// Population: every module go.mod requires, direct and indirect (Examined).
// Upstream facts: go.mod, go.sum, every produced .go file's own imports, the
// local module cache's licence files, and stage 48's DependencyBudget with
// its explicit budgetComputed flag -- never an empty Entries() slice guessed
// at. Outputs: five independently statused DependencyCheckResults, never one
// combined boolean, so a weak check cannot borrow a strong one's credibility.
//
// SCOPE IS APPLIED TO TWO CHECKS AND NOT THE OTHER THREE.
// Unused-dependencies judges direct requirements only, and budget-membership
// excludes indirect requirements the produced source never imports as
// scaffold-inherited -- the introduced/touched separation the audit demanded.
// Pinning, licence compatibility, and known vulnerabilities are still asked
// of the whole go.mod, so a scaffold-inherited module with no cached licence
// renders licence-compatibility unmeasured for a dependency the work never
// chose, and the Examined count the stage detail quotes is the unscoped one.
// Recorded in pipe163i_interface_test.go rather than papered over.
//
// PIPE-164e: Claims() and Population() below render this report into the
// typed envelope's shapes, so the caller's migration is a read rather than a
// re-derivation, and the unmeasured dimension becomes data.
//
// THE AGGREGATE VERDICT IS THIS FUNCTION'S CALLER, NOT THIS FUNCTION.
// auditDependencyStage (agent_stage_appended.go) records each check's status
// under its own evidence key and then reports the stage SATISFIED whenever no
// measured check failed, carrying the unmeasured dimensions in the detail
// prose. known-vulnerabilities is unmeasured on every run by construction, so
// every green stage-55 row is green over a dimension nothing looked at. The
// dimensional honesty reaches the evidence and the prose and stops before the
// state; the fix belongs in that caller.
func AuditDependencies(
	worktree string, budget pipeline.DependencyBudget, budgetComputed bool,
) (DependencyAuditReport, error) {
	requirements, err := parseGoModRequirements(filepath.Join(worktree, "go.mod"))
	if err != nil {
		return DependencyAuditReport{}, fmt.Errorf("dependency audit: read go.mod: %w", err)
	}
	checksummed, err := parseGoSumChecksums(filepath.Join(worktree, "go.sum"))
	if err != nil && !os.IsNotExist(err) {
		return DependencyAuditReport{}, fmt.Errorf("dependency audit: read go.sum: %w", err)
	}
	imports, err := collectImportedPackages(worktree)
	if err != nil {
		return DependencyAuditReport{}, fmt.Errorf("dependency audit: scan imports: %w", err)
	}
	licences := resolveLicences(requirements, defaultModuleCacheDir())
	toolAvailable, databaseAvailable, unavailableReason := discoverVulnerabilityTooling(worktree)

	examined := make([]string, 0, len(requirements))
	for _, requirement := range requirements {
		examined = append(examined, requirement.Path)
	}

	return DependencyAuditReport{
		Examined:             examined,
		Pinning:              auditDependencyPinning(requirements, checksummed),
		UnusedDependencies:   auditUnusedDependencies(requirements, imports),
		LicenceCompatibility: auditLicenceCompatibility(licences),
		KnownVulnerabilities: auditKnownVulnerabilities(requirements, toolAvailable, databaseAvailable, unavailableReason),
		BudgetMembership:     auditDependencyBudgetMembership(requirements, imports, budget, budgetComputed),
	}, nil
}

// auditDependencyPinning is the measured check: pinning is decidable purely
// from go.mod and go.sum, both inside the worktree, so it always reports
// DependencyMeasured (or DependencyNotRequired for a dependency-free
// program).
func auditDependencyPinning(
	requirements []goModuleRequirement, checksummed map[string]bool,
) DependencyCheckResult {
	if len(requirements) == 0 {
		return DependencyCheckResult{
			Status: DependencyNotRequired,
			Reason: "go.mod declares no third-party dependency",
		}
	}
	var findings []string
	for _, requirement := range requirements {
		if requirement.Replaced {
			// A replace directive substitutes the module go.sum's own
			// "path@version" keys would otherwise describe, so the go.sum
			// check below (keyed by the pre-replace path) cannot speak to
			// what actually gets built. A version-naming replace is what
			// this repository treats as the enforcement mechanism instead:
			// the substitute is committed in go.mod itself. An unversioned
			// local-path replace pins nothing at all -- nothing holds a
			// filesystem path to a particular content.
			if !requirement.ReplacementPinned {
				findings = append(findings, fmt.Sprintf(
					"%s: replaced by an unversioned local path, which pins nothing",
					requirement.Path))
			}
			continue
		}
		if strings.TrimSpace(requirement.Version) == "" {
			findings = append(findings, fmt.Sprintf(
				"%s: go.mod names no version", requirement.Path))
			continue
		}
		if !checksummed[requirement.Path+"@"+requirement.Version] {
			findings = append(findings, fmt.Sprintf(
				"%s@%s: go.sum records no content hash for this exact version",
				requirement.Path, requirement.Version))
		}
	}
	return DependencyCheckResult{
		Status: DependencyMeasured, Passed: len(findings) == 0, Findings: findings,
	}
}

// auditUnusedDependencies is the measured check: whether an import
// declaration in the module's own source ever resolves under a direct
// go.mod requirement is decidable purely by parsing, so it always reports
// DependencyMeasured (or DependencyNotRequired with no direct requirement).
//
// Indirect requirements are excluded from the examined set here on purpose:
// they exist because something else in the module graph needs them, not
// because this repository's own source is expected to import them
// directly, so an indirect requirement with no direct import is the normal
// case rather than a finding.
func auditUnusedDependencies(
	requirements []goModuleRequirement, imports []string,
) DependencyCheckResult {
	var direct []goModuleRequirement
	for _, requirement := range requirements {
		if !requirement.Indirect {
			direct = append(direct, requirement)
		}
	}
	if len(direct) == 0 {
		return DependencyCheckResult{
			Status: DependencyNotRequired,
			Reason: "go.mod declares no direct third-party dependency",
		}
	}
	var findings []string
	for _, requirement := range direct {
		if !moduleIsImported(requirement.Path, imports) {
			findings = append(findings, fmt.Sprintf(
				"%s: required directly in go.mod but imported by no source file",
				requirement.Path))
		}
	}
	return DependencyCheckResult{
		Status: DependencyMeasured, Passed: len(findings) == 0, Findings: findings,
	}
}

// moduleIsImported reports whether some import path is the module path
// itself or one of its subpackages, matched at a path-segment boundary so
// "golang.org/x/net" does not falsely match an unrelated
// "golang.org/x/network".
func moduleIsImported(modulePath string, imports []string) bool {
	for _, importPath := range imports {
		if importPath == modulePath || strings.HasPrefix(importPath, modulePath+"/") {
			return true
		}
	}
	return false
}

// auditLicenceCompatibility reports DependencyMeasured only once the local
// module cache holds a licence file for every examined dependency;
// otherwise it reports DependencyUnmeasured naming exactly which
// dependencies it could not find one for, per PIPE-033's own instruction
// that licence compatibility is decidable offline only when the cache holds
// the licences.
func auditLicenceCompatibility(licences []dependencyLicence) DependencyCheckResult {
	if len(licences) == 0 {
		return DependencyCheckResult{
			Status: DependencyNotRequired,
			Reason: "go.mod declares no third-party dependency",
		}
	}
	var missing []string
	for _, licence := range licences {
		if !licence.Available {
			missing = append(missing, licence.Path+"@"+licence.Version)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return DependencyCheckResult{
			Status: DependencyUnmeasured,
			Reason: fmt.Sprintf(
				"the local module cache holds no licence file for: %s",
				strings.Join(missing, ", ")),
		}
	}
	var findings []string
	for _, licence := range licences {
		family, permissive := classifyLicenceText(licence.Text)
		if !permissive {
			findings = append(findings, fmt.Sprintf(
				"%s@%s: %s is not recognised as compatible with this project's MIT licence",
				licence.Path, licence.Version, family))
		}
	}
	return DependencyCheckResult{
		Status: DependencyMeasured, Passed: len(findings) == 0, Findings: findings,
	}
}

// classifyLicenceText names the licence family a licence file's text
// matches and whether that family is treated as compatible with this
// project's own MIT licence (LICENSE at the repository root). The
// strongest copyleft families are matched first — AGPL and LGPL both
// contain the substring "GNU * GENERAL PUBLIC LICENSE" that a plain GPL
// match would also catch, so the more specific patterns must be tried
// first or every AGPL and LGPL file would misclassify as plain GPL, which
// is a different (still incompatible, but differently reasoned) family.
func classifyLicenceText(text string) (family string, permissive bool) {
	upper := strings.ToUpper(text)
	switch {
	case strings.Contains(upper, "GNU AFFERO GENERAL PUBLIC LICENSE"):
		return "AGPL", false
	case strings.Contains(upper, "GNU LESSER GENERAL PUBLIC LICENSE"):
		return "LGPL", false
	case strings.Contains(upper, "GNU GENERAL PUBLIC LICENSE"):
		return "GPL", false
	case strings.Contains(upper, "MOZILLA PUBLIC LICENSE"):
		return "MPL", false
	case strings.Contains(upper, "APACHE LICENSE"):
		return "Apache-2.0", true
	case strings.Contains(upper, "MIT LICENSE"),
		strings.Contains(upper, "PERMISSION IS HEREBY GRANTED, FREE OF CHARGE"):
		return "MIT", true
	case strings.Contains(upper, "REDISTRIBUTION AND USE IN SOURCE AND BINARY FORMS"):
		return "BSD", true
	case strings.Contains(upper, "ISC LICENSE"),
		strings.Contains(upper, "PERMISSION TO USE, COPY, MODIFY, AND/OR DISTRIBUTE"):
		return "ISC", true
	default:
		return "unrecognised licence text", false
	}
}

// auditKnownVulnerabilities always reports DependencyUnmeasured for a
// dependency-carrying program, by design: no pinned vulnerability-scanning
// tool and no offline vulnerability database exist anywhere in this
// repository as of PIPE-033 (see cmd/codeflux-dev/bootstrap.go's pinned
// tool set and .artifacts), this session has no standing network approval,
// and run-live is denied. A vulnerability check that reports "none found"
// because it never ran is dishonest evidence and worse than reporting
// nothing — so this function never reports DependencyMeasured, regardless
// of what discoverVulnerabilityTooling finds, until PIPE-033's own tool
// invocation is actually wired.
func auditKnownVulnerabilities(
	requirements []goModuleRequirement, toolAvailable, databaseAvailable bool, unavailableReason string,
) DependencyCheckResult {
	if len(requirements) == 0 {
		return DependencyCheckResult{
			Status: DependencyNotRequired,
			Reason: "go.mod declares no third-party dependency",
		}
	}
	if !toolAvailable || !databaseAvailable {
		return DependencyCheckResult{Status: DependencyUnmeasured, Reason: unavailableReason}
	}
	return DependencyCheckResult{
		Status: DependencyUnmeasured,
		Reason: "a pinned vulnerability-scanning tool and an offline database " +
			"were located, but PIPE-033 does not yet wire the scan invocation " +
			"itself; nothing ran, so no verdict is reported",
	}
}

// auditDependencyBudgetMembership reports which examined dependencies fall
// outside PIPE-026's admitted budget. It is DependencyUnmeasured, not a
// trivial DependencyMeasured-and-failed, when budgetComputed is false: an
// audit run before stage 48 has produced this attempt's budget has nothing
// to compare against, and treating "no budget yet" the same as "budget
// says no" would fail every dependency in every attempt before the
// specification phase has even finished.
func auditDependencyBudgetMembership(
	requirements []goModuleRequirement, imports []string,
	budget pipeline.DependencyBudget, budgetComputed bool,
) DependencyCheckResult {
	if len(requirements) == 0 {
		return DependencyCheckResult{
			Status: DependencyNotRequired,
			Reason: "go.mod declares no third-party dependency",
		}
	}
	if !budgetComputed {
		return DependencyCheckResult{
			Status: DependencyUnmeasured,
			Reason: "stage 48 (dependency-budget) has not recorded a budget for this run",
		}
	}
	admitted := make(map[string]bool)
	for _, entry := range budget.Entries() {
		if entry.Admitted {
			admitted[entry.Name] = true
		}
	}
	var findings []string
	scaffoldInherited := 0
	for _, requirement := range requirements {
		// An INDIRECT requirement the produced source never imports is not
		// the work's own dependency choice: it rides in on the workspace
		// scaffold's or a direct dependency's module graph, and judging it
		// against the budget failed every ladder workspace over modules no
		// produced line touches (rung 1 pass 6, 2026-08-24). The same
		// scoping auditUnusedDependencies already applies. An indirect
		// module the produced source DOES import is the work's choice and
		// is judged.
		if requirement.Indirect && !moduleIsImported(requirement.Path, imports) {
			scaffoldInherited++
			continue
		}
		if !admitted[requirement.Path] {
			findings = append(findings, fmt.Sprintf(
				"%s: present in go.mod but not admitted by the dependency budget",
				requirement.Path))
		}
	}
	if len(findings) == 0 && scaffoldInherited == len(requirements) {
		return DependencyCheckResult{
			Status: DependencyNotRequired,
			Reason: fmt.Sprintf(
				"all %d go.mod requirements are scaffold-inherited indirect "+
					"modules the produced source never imports; the budget "+
					"governs the work's own dependency choices, of which "+
					"there are none", scaffoldInherited),
		}
	}
	return DependencyCheckResult{
		Status: DependencyMeasured, Passed: len(findings) == 0, Findings: findings,
	}
}

// parseGoModRequirements reads go.mod's require and replace directives with
// a hand-written line scanner rather than golang.org/x/mod/modfile, which
// this module does not otherwise depend on — go.mod already carries every
// fact this check needs (path, version, indirect, replace target) in a
// small, stable line grammar, and adding a dependency to audit dependencies
// would be its own kind of irony.
func parseGoModRequirements(path string) ([]goModuleRequirement, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	requirements := make(map[string]*goModuleRequirement)
	var order []string
	replacements := make(map[string]bool) // module path -> replacement is pinned

	inRequireBlock := false
	inReplaceBlock := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		indirect := strings.Contains(line, "// indirect")
		if commentIndex := strings.Index(line, "//"); commentIndex >= 0 {
			line = strings.TrimSpace(line[:commentIndex])
		}
		if line == "" {
			continue
		}

		switch {
		case line == ")":
			inRequireBlock = false
			inReplaceBlock = false
			continue
		case line == "require (":
			inRequireBlock = true
			continue
		case line == "replace (":
			inReplaceBlock = true
			continue
		case strings.HasPrefix(line, "require "):
			addGoModRequirement(requirements, &order, strings.TrimSpace(strings.TrimPrefix(line, "require")), indirect)
			continue
		case strings.HasPrefix(line, "replace "):
			addGoModReplace(replacements, strings.TrimSpace(strings.TrimPrefix(line, "replace")))
			continue
		case inRequireBlock:
			addGoModRequirement(requirements, &order, line, indirect)
			continue
		case inReplaceBlock:
			addGoModReplace(replacements, line)
			continue
		}
	}

	result := make([]goModuleRequirement, 0, len(order))
	for _, path := range order {
		requirement := requirements[path]
		if pinned, replaced := replacements[requirement.Path]; replaced {
			requirement.Replaced = true
			requirement.ReplacementPinned = pinned
		}
		result = append(result, *requirement)
	}
	return result, nil
}

func addGoModRequirement(requirements map[string]*goModuleRequirement, order *[]string, line string, indirect bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return
	}
	path := fields[0]
	if _, exists := requirements[path]; exists {
		return
	}
	requirements[path] = &goModuleRequirement{Path: path, Version: fields[1], Indirect: indirect}
	*order = append(*order, path)
}

// addGoModReplace records whether a replace directive's substitute names a
// version. A local filesystem replace ("replace old => ../local/dir") has
// exactly one field on the right of "=>"; a version-pinned replace
// ("replace old => new v1.2.3") has two.
func addGoModReplace(replacements map[string]bool, line string) {
	arrow := strings.Index(line, "=>")
	if arrow < 0 {
		return
	}
	left := strings.Fields(strings.TrimSpace(line[:arrow]))
	right := strings.Fields(strings.TrimSpace(line[arrow+2:]))
	if len(left) < 1 {
		return
	}
	replacements[left[0]] = len(right) >= 2
}

// parseGoSumChecksums returns the set of "path@version" pairs go.sum records
// a real content hash for — the "h1:" line, not merely the "/go.mod h1:"
// line a module can carry without its actual source ever having been
// downloaded or verified.
func parseGoSumChecksums(path string) (map[string]bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	checksummed := make(map[string]bool)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		module, version := fields[0], fields[1]
		if strings.HasSuffix(version, "/go.mod") {
			continue
		}
		checksummed[module+"@"+version] = true
	}
	return checksummed, nil
}

// collectImportedPackages walks every .go file under root and returns the
// set of import paths its own source declares, ignoring directories that
// hold no repository source of this run's own: version control metadata,
// generated tool caches, and vendored third-party trees.
func collectImportedPackages(root string) ([]string, error) {
	seen := make(map[string]bool)
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".artifacts", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		fileSet := token.NewFileSet()
		file, parseErr := parser.ParseFile(fileSet, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			// A file that does not parse is a build failure another check
			// (assembly) already owns reporting; import scanning skips it
			// rather than failing the whole audit on a syntax error that
			// is not this stage's own finding to make.
			return nil
		}
		for _, imported := range file.Imports {
			importPath, unquoteErr := strconv.Unquote(imported.Path.Value)
			if unquoteErr == nil {
				seen[importPath] = true
			}
		}
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	result := make([]string, 0, len(seen))
	for importPath := range seen {
		result = append(result, importPath)
	}
	sort.Strings(result)
	return result, nil
}

// defaultModuleCacheDir resolves Go's module cache directory without
// shelling out to `go env`: GOMODCACHE when set, otherwise GOPATH/pkg/mod,
// otherwise the user home directory's go/pkg/mod, matching the resolution
// order the go command itself documents.
func defaultModuleCacheDir() string {
	if cache := os.Getenv("GOMODCACHE"); cache != "" {
		return cache
	}
	gopath := os.Getenv("GOPATH")
	if gopath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			gopath = filepath.Join(home, "go")
		}
	}
	if gopath == "" {
		return ""
	}
	return filepath.Join(gopath, "pkg", "mod")
}

// escapeModulePathSegment applies Go's module-cache escaping — an
// exclamation mark before the lowercased form of every uppercase letter —
// so an import path with capitals (github.com/monstercameron/
// GoWebComponents) resolves to its actual cache directory
// (github.com/monstercameron/!go!web!components).
func escapeModulePathSegment(path string) string {
	var builder strings.Builder
	for _, character := range path {
		if character >= 'A' && character <= 'Z' {
			builder.WriteByte('!')
			builder.WriteRune(character - 'A' + 'a')
		} else {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

// resolveLicences looks up each requirement's licence file in the local
// module cache, reporting Available false rather than erroring when the
// cache holds no entry for a dependency — the caller (auditLicenceCompatibility)
// is what turns a missing licence into DependencyUnmeasured.
func resolveLicences(requirements []goModuleRequirement, cacheDir string) []dependencyLicence {
	licences := make([]dependencyLicence, 0, len(requirements))
	for _, requirement := range requirements {
		licence := dependencyLicence{Path: requirement.Path, Version: requirement.Version}
		if cacheDir != "" && requirement.Version != "" {
			moduleDir := filepath.Join(
				cacheDir, escapeModulePathSegment(requirement.Path)+"@"+requirement.Version)
			if entries, err := os.ReadDir(moduleDir); err == nil {
				for _, entry := range entries {
					if entry.IsDir() {
						continue
					}
					upperName := strings.ToUpper(entry.Name())
					if strings.HasPrefix(upperName, "LICENSE") ||
						strings.HasPrefix(upperName, "LICENCE") ||
						strings.HasPrefix(upperName, "COPYING") {
						if data, readErr := os.ReadFile(filepath.Join(moduleDir, entry.Name())); readErr == nil {
							licence.Available = true
							licence.Text = string(data)
							break
						}
					}
				}
			}
		}
		licences = append(licences, licence)
	}
	return licences
}

// discoverVulnerabilityTooling looks for a pinned vulnerability-scanning
// tool and an offline vulnerability database at the conventional locations
// this repository's own pinned tooling uses (cmd/codeflux-dev/bootstrap.go's
// pinned module constants; .artifacts for vendored data). As of PIPE-033
// neither exists anywhere in this repository, so this always returns two
// false values with a reason naming which is missing — that is the honest
// state to report, not a defect in this function.
func discoverVulnerabilityTooling(worktree string) (toolAvailable, databaseAvailable bool, reason string) {
	toolAvailable = fileExistsAny(
		filepath.Join(worktree, ".artifacts", "tools", "govulncheck"),
		filepath.Join(worktree, ".artifacts", "tools", "govulncheck.exe"),
	)
	databaseAvailable = dirExistsAny(
		filepath.Join(worktree, ".artifacts", "vulndb"),
	)
	switch {
	case !toolAvailable && !databaseAvailable:
		reason = "no pinned vulnerability-scanning tool is vendored in this " +
			"repository's pinned tool set (cmd/codeflux-dev/bootstrap.go) and " +
			"no offline vulnerability database is vendored under .artifacts; " +
			"this session has no standing network approval and run-live is denied"
	case !toolAvailable:
		reason = "an offline vulnerability database is present under " +
			".artifacts but no pinned scanning tool is vendored to run against it"
	case !databaseAvailable:
		reason = "a pinned vulnerability-scanning tool is vendored but no " +
			"offline vulnerability database is available under .artifacts; " +
			"this session has no standing network approval and run-live is denied"
	}
	return toolAvailable, databaseAvailable, reason
}

func fileExistsAny(paths ...string) bool {
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func dirExistsAny(paths ...string) bool {
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}
