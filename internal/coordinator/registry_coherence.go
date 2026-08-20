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
	"os"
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
// IT MUST HASH THE WAY REGISTRATION HASHED, or every entry reports drift and
// the check is noise. Registration stores sha256 over the exact source slice
// from the `func` keyword to the end of the declaration, taken from the
// REDACTED bytes (declarationImplementation, agent_stage_registration.go). So
// this calls that same function on the same redacted bytes rather than
// re-deriving an equivalent-looking normalisation: a go/printer round-trip
// would have produced a different digest for identical source, and the whole
// comparison would have reported the registry as incoherent on every run.
//
// redact is passed in because the redaction pipeline belongs to the execution
// and this stays a pure function of its inputs -- which is what lets the
// drifted and absent cases be driven by a table test with no repository.
func verifyRegistryCoherence(
	worktree string,
	registrations []registeredDeclaration,
	redact func([]byte) []byte,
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
		content, err := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(file)))
		if err == nil {
			sanitized := content
			if redact != nil {
				sanitized = redact(content)
			}
			for _, registration := range byFile[file] {
				text, declErr := declarationImplementation(sanitized, registration.Name)
				if declErr != nil {
					continue
				}
				digest := sha256.Sum256([]byte(text))
				present[registration.Name] = hex.EncodeToString(digest[:])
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

// registeredDeclarationsFrom collects the provenance every registered record
// committed to, skipping anything that was refused: a declaration nothing
// registered has nothing to be coherent with.
func registeredDeclarationsFrom(records ...[]registrationRecord) []registeredDeclaration {
	var registrations []registeredDeclaration
	for _, group := range records {
		for _, record := range group {
			if !record.Registered || record.File == "" || record.ImplementationHash == "" {
				continue
			}
			registrations = append(registrations, registeredDeclaration{
				Name: record.Name, File: record.File, Hash: record.ImplementationHash,
			})
		}
	}
	sort.Slice(registrations, func(i, j int) bool {
		return registrations[i].Name < registrations[j].Name
	})
	return registrations
}

// shortRegistryHash trims a digest for a message. Twelve hex characters is
// enough to tell two hashes apart in a sentence a person reads.
func shortRegistryHash(value string) string {
	if len(value) > 12 {
		return value[:12]
	}
	return value
}
