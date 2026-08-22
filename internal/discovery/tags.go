package discovery

import (
	"bufio"
	"go/build/constraint"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maximumTagScanFiles bounds how many _test.go files build-tag discovery
// reads, for the same reason FindModuleDir bounds its walk: repository
// content is untrusted and its size is not something discovery controls.
const maximumTagScanFiles = 20_000

// maximumConstraintScanLines is how far into a file discovery looks for a
// build-constraint comment. Go requires those comments to appear before
// the package clause, near the top of the file, so a bound here costs
// nothing on a well-formed file and stops a hostile one from making
// discovery read an enormous file line by line.
const maximumConstraintScanLines = 64

// reservedBuildTags are identifiers that name a platform, architecture, or
// implicit compiler/runtime condition rather than a tag a project defines
// for itself. A test file gated only by one of these is not "a suite that
// needs build tags" in the PIPE-123 sense — it is ordinary
// platform-specific code — so these never appear in a discovered Tags set.
var reservedBuildTags = buildReservedBuildTags()

func buildReservedBuildTags() map[string]bool {
	reserved := map[string]bool{
		"unix": true, "cgo": true, "race": true, "msan": true, "asan": true,
		"boringcrypto": true, "gc": true, "gccgo": true, "purego": true,
		"linux": true, "darwin": true, "windows": true, "freebsd": true,
		"netbsd": true, "openbsd": true, "dragonfly": true, "solaris": true,
		"illumos": true, "aix": true, "android": true, "ios": true,
		"plan9": true, "js": true, "wasip1": true,
		"amd64": true, "386": true, "arm": true, "arm64": true,
		"mips": true, "mipsle": true, "mips64": true, "mips64le": true,
		"ppc64": true, "ppc64le": true, "riscv64": true, "s390x": true,
		"wasm": true, "loong64": true,
	}
	return reserved
}

func isReservedOrVersionTag(tag string) bool {
	if reservedBuildTags[tag] {
		return true
	}
	if strings.HasPrefix(tag, "go1.") {
		suffix := tag[len("go1."):]
		if suffix != "" {
			for _, r := range suffix {
				if r < '0' || r > '9' {
					return false
				}
			}
			return true
		}
	}
	return false
}

// DiscoverRequiredTestTags decides whether the module at moduleDir (a
// worktree-relative directory, "." for the root) can run any test at all
// without a `-tags` argument. If every _test.go file in the module carries
// a build constraint, bare `go test ./...` compiles zero tests — not a
// failure of the suite, but a starved gate reporting one, which is exactly
// what PIPE-123 asks not to happen. In that case it returns the sorted,
// deduplicated set of project-defined tags referenced by those
// constraints; otherwise it returns nil, meaning the suite already runs
// untagged.
//
// A constraint this cannot safely interpret — a tag that would fail
// [Command.Validate] — is returned as a [*RefusedCommandError] rather than
// silently dropped, so the caller can fall back and record why instead of
// discovering a command that would later be refused opaquely.
func DiscoverRequiredTestTags(worktreeRoot, moduleDir string) ([]string, error) {
	root := filepath.Clean(worktreeRoot)
	if moduleDir != "." {
		root = filepath.Join(root, moduleDir)
	}
	files, err := findTestFiles(root)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, nil
	}
	anyUnconstrained := false
	referenced := map[string]bool{}
	for _, file := range files {
		expr, hasConstraint, parseErr := leadingBuildConstraint(file)
		if parseErr != nil {
			return nil, parseErr
		}
		if !hasConstraint {
			anyUnconstrained = true
			continue
		}
		collectConstraintTags(expr, referenced)
	}
	if anyUnconstrained {
		// At least one test file already builds with no tag at all, so the
		// suite is not starved and no tag is required to run something.
		return nil, nil
	}
	tags := make([]string, 0, len(referenced))
	for tag := range referenced {
		if isReservedOrVersionTag(tag) {
			continue
		}
		if err := validateBuildTag(tag); err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	if len(tags) == 0 {
		return nil, nil
	}
	return tags, nil
}

func findTestFiles(root string) ([]string, error) {
	var files []string
	visited := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		visited++
		if visited > maximumTagScanFiles {
			return errWalkBudgetExhausted
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (skippedModuleWalkDirs[name] || strings.HasPrefix(name, ".")) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(entry.Name(), "_test.go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil && err != errWalkBudgetExhausted {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return files, nil
}

// leadingBuildConstraint reads the build-constraint comment, if any, that
// precedes the package clause of a Go source file. It prefers a `//go:build`
// line, falling back to a legacy `// +build` line only when no `//go:build`
// line is present, matching how the Go toolchain itself resolves the two
// forms when they disagree.
func leadingBuildConstraint(path string) (constraint.Expr, bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 4096), 1<<20)
	var plusBuildLine string
	for lineNumber := 0; scanner.Scan() && lineNumber < maximumConstraintScanLines; lineNumber++ {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "package ") || line == "package" {
			break
		}
		if line == "" {
			continue
		}
		if constraint.IsGoBuild(line) {
			expr, parseErr := constraint.Parse(line)
			if parseErr != nil {
				return nil, false, refuse(ReasonInvalidBuildTag, "go:build", line)
			}
			return expr, true, nil
		}
		if plusBuildLine == "" && constraint.IsPlusBuild(line) {
			plusBuildLine = line
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, false, err
	}
	if plusBuildLine != "" {
		expr, parseErr := constraint.Parse(plusBuildLine)
		if parseErr != nil {
			return nil, false, refuse(ReasonInvalidBuildTag, "+build", plusBuildLine)
		}
		return expr, true, nil
	}
	return nil, false, nil
}

// collectConstraintTags walks a parsed build-constraint expression and
// records every tag identifier it references, positive or negated: a file
// gated by `!integration` still means "integration" is the tag the suite
// cares about, even though this particular file drops out when it is set.
func collectConstraintTags(expr constraint.Expr, into map[string]bool) {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		into[e.Tag] = true
	case *constraint.NotExpr:
		collectConstraintTags(e.X, into)
	case *constraint.AndExpr:
		collectConstraintTags(e.X, into)
		collectConstraintTags(e.Y, into)
	case *constraint.OrExpr:
		collectConstraintTags(e.X, into)
		collectConstraintTags(e.Y, into)
	}
}
