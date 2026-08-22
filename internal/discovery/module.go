package discovery

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

// maximumModuleWalkEntries bounds how much of a worktree module discovery
// will read before giving up, so a pathological or hostile repository
// (millions of tiny files, a deeply nested tree) cannot turn discovery
// into an unbounded scan. AGENTS.md requires bounding unbounded goroutines,
// queues, and reads; this is that bound applied to a filesystem walk.
const maximumModuleWalkEntries = 50_000

// skippedModuleWalkDirs are directories discovery never descends into: VCS
// metadata, dependency trees, and this repository's own disposable
// artifact root. None of them can hold the target repository's own
// go.mod.
var skippedModuleWalkDirs = map[string]bool{
	".git":         true,
	".hg":          true,
	".svn":         true,
	"vendor":       true,
	"node_modules": true,
	".artifacts":   true,
}

// moduleCandidate is one go.mod discovery found, kept with the depth it
// was found at so the shallowest (closest to the worktree root) wins.
type moduleCandidate struct {
	relDir string
	depth  int
}

// FindModuleDir walks worktreeRoot looking for the go.mod closest to the
// root, so a repository whose module lives in a subdirectory (PIPE-123) is
// found rather than assumed absent. It returns found=false, not an error,
// when no go.mod exists anywhere in the bounded walk: that is a fact about
// the repository, not a failure of discovery.
func FindModuleDir(worktreeRoot string) (moduleDir string, found bool, err error) {
	cleanRoot := filepath.Clean(worktreeRoot)
	var candidates []moduleCandidate
	visited := 0
	walkErr := filepath.WalkDir(cleanRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// A single unreadable entry (permissions, a broken symlink) does
			// not abort discovery for the rest of the tree; it is simply not
			// a candidate.
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		visited++
		if visited > maximumModuleWalkEntries {
			return errWalkBudgetExhausted
		}
		relative, relErr := filepath.Rel(cleanRoot, path)
		if relErr != nil {
			return nil
		}
		if entry.IsDir() {
			name := entry.Name()
			if relative != "." && (skippedModuleWalkDirs[name] || strings.HasPrefix(name, ".")) {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Name() != "go.mod" {
			return nil
		}
		dir := filepath.Dir(relative)
		depth := 0
		if dir != "." {
			depth = strings.Count(filepath.ToSlash(dir), "/") + 1
		}
		candidates = append(candidates, moduleCandidate{relDir: dir, depth: depth})
		return nil
	})
	if walkErr != nil && walkErr != errWalkBudgetExhausted {
		return "", false, walkErr
	}
	if len(candidates) == 0 {
		return "", false, nil
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].depth != candidates[j].depth {
			return candidates[i].depth < candidates[j].depth
		}
		return candidates[i].relDir < candidates[j].relDir
	})
	return candidates[0].relDir, true, nil
}

// errWalkBudgetExhausted stops the walk once the bound is hit without
// treating the partial result as an error: whatever was found closest to
// the root before the budget ran out is still the best available answer.
var errWalkBudgetExhausted = walkBudgetExhausted{}

type walkBudgetExhausted struct{}

func (walkBudgetExhausted) Error() string { return "module discovery walk budget exhausted" }
