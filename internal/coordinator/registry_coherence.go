// Package coordinator: proving what was registered is what was delivered
// (P1 final registry coherence).
//
// WHAT IS NOT PROVEN TODAY. An `atom_implementations` row carries
// `implementation_hash` -- sha256 over the declaration text as it stood when
// the atom was registered -- and nothing tying it to the run's FINAL candidate.
// Registration happens per attempt; the candidate is the tree that survives.
// Between the two sit checkpoint rollbacks, later patches, and abandoned
// attempts, any of which can leave a registered atom whose source no longer
// exists in the delivered work.
//
// That matters more here than in most systems, because the whole reuse bet
// rests on a later run finding a registered atom and trusting it. A registry
// that can hold an atom nobody delivered is a registry whose entries mean
// "somebody once wrote this", not "this is in the code" -- and the second is
// what a caller needs.
//
// So this re-reads each registered declaration from the final candidate,
// re-hashes it the same way registration did, and reports every entry that
// drifted or vanished. It proves coherence rather than assuming it.
package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
)

// registryCoherenceVerdict classifies one registered atom against the final
// candidate.
type registryCoherenceVerdict string

const (
	// registryEntryMatches: the declaration is present in the final candidate
	// and hashes to what was registered.
	registryEntryMatches registryCoherenceVerdict = "matches"
	// registryEntryDrifted: the declaration is present and its text changed
	// after registration, so the registry describes code that is not there.
	registryEntryDrifted registryCoherenceVerdict = "drifted"
	// registryEntryAbsent: the declaration is not in the final candidate at
	// all -- rolled back, renamed, or removed.
	registryEntryAbsent registryCoherenceVerdict = "absent"
)

// registryCoherenceEntry is one registered atom and what became of it.
type registryCoherenceEntry struct {
	Declaration string
	File        string
	Verdict     registryCoherenceVerdict
	// RegisteredHash and FinalHash are both recorded on a drift, because the
	// pair is what makes the finding checkable rather than an assertion.
	RegisteredHash string
	FinalHash      string
}

// registryCoherence is the whole comparison.
type registryCoherence struct {
	Entries []registryCoherenceEntry
}

// Coherent reports whether every registered atom is present and unchanged in
// the final candidate.
func (coherence registryCoherence) Coherent() bool {
	for _, entry := range coherence.Entries {
		if entry.Verdict != registryEntryMatches {
			return false
		}
	}
	return true
}

// Detail renders the comparison for a ledger row.
func (coherence registryCoherence) Detail() string {
	if len(coherence.Entries) == 0 {
		return "this run registered nothing, so there is nothing to reconcile " +
			"against the final candidate"
	}
	if coherence.Coherent() {
		return "every atom this run registered is present in the final " +
			"candidate and hashes to what was registered"
	}
	var problems []string
	for _, entry := range coherence.Entries {
		switch entry.Verdict {
		case registryEntryDrifted:
			problems = append(problems, entry.Declaration+" was registered as "+
				shortRegistryHash(entry.RegisteredHash)+" and the final candidate has "+
				shortRegistryHash(entry.FinalHash))
		case registryEntryAbsent:
			problems = append(problems, entry.Declaration+
				" is registered and is not in the final candidate at all")
		}
	}
	return "the registry describes code the delivered candidate does not " +
		"contain: " + strings.Join(problems, "; ")
}

// registeredDeclaration is the minimum a caller must supply about one
// registration: which declaration, in which file, hashed to what.
type registeredDeclaration struct {
	Name string
	File string
	Hash string
}

// verifyRegistryCoherence re-reads every registered declaration from the final
// candidate worktree and compares it with what was registered.
//
// The re-hash uses go/printer over the parsed declaration rather than the raw
// bytes, because registration stores the declaration's own text and a byte
// comparison of a file slice would report formatting as drift. Same source,
// same printed form, same hash.
func verifyRegistryCoherence(
	worktree string,
	registrations []registeredDeclaration,
) registryCoherence {
	coherence := registryCoherence{}
	byFile := map[string][]registeredDeclaration{}
	for _, registration := range registrations {
		byFile[registration.File] = append(byFile[registration.File], registration)
	}
	files := make([]string, 0, len(byFile))
	for file := range byFile {
		files = append(files, file)
	}
	sort.Strings(files)

	for _, file := range files {
		present := map[string]string{}
		fileSet := token.NewFileSet()
		tree, err := parser.ParseFile(fileSet,
			filepath.Join(worktree, filepath.FromSlash(file)), nil, parser.ParseComments)
		if err == nil {
			for _, declaration := range tree.Decls {
				function, ok := declaration.(*ast.FuncDecl)
				if !ok {
					continue
				}
				present[function.Name.Name] = hashDeclaration(fileSet, function)
			}
		}
		for _, registration := range byFile[file] {
			entry := registryCoherenceEntry{
				Declaration: registration.Name, File: file,
				RegisteredHash: registration.Hash,
			}
			finalHash, found := present[registration.Name]
			switch {
			case !found:
				entry.Verdict = registryEntryAbsent
			case finalHash != registration.Hash:
				entry.Verdict = registryEntryDrifted
				entry.FinalHash = finalHash
			default:
				entry.Verdict = registryEntryMatches
				entry.FinalHash = finalHash
			}
			coherence.Entries = append(coherence.Entries, entry)
		}
	}
	sort.Slice(coherence.Entries, func(i, j int) bool {
		return coherence.Entries[i].Declaration < coherence.Entries[j].Declaration
	})
	return coherence
}

// hashDeclaration renders a declaration and hashes it the way registration
// hashes the implementation text.
func hashDeclaration(fileSet *token.FileSet, function *ast.FuncDecl) string {
	var rendered strings.Builder
	if err := printer.Fprint(&rendered, fileSet, function); err != nil {
		return ""
	}
	digest := sha256.Sum256([]byte(rendered.String()))
	return hex.EncodeToString(digest[:])
}

// shortRegistryHash trims a digest for a message. Twelve hex characters is
// enough to tell two hashes apart in a sentence a person reads.
func shortRegistryHash(value string) string {
	if len(value) > 12 {
		return value[:12]
	}
	return value
}
