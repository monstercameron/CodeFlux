package coordinator

import (
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/storage"
)

// ErrRecallNotBinding classifies bindRecallDecisions' own completeness
// refusal (PIPE-050): every contract this run needed must leave with a
// recorded decision, and a contract left without one is refused rather than
// silently under-recorded. Callers can test for this specific refusal with
// errors.Is instead of matching on the message text.
var ErrRecallNotBinding = errors.New("recall is not binding")

// ErrRegistryEvidenceIncomplete classifies a PIPE-050 refusal distinct from
// ErrRecallNotBinding: a `reuse` decision's contract hash matched a row in
// the project's atom registry (PIPE-048's atom_documentation_revisions), but
// that row cannot itself name the registered atom, its documentation
// revision, or the exact repository revision it was verified at.
var ErrRegistryEvidenceIncomplete = errors.New(
	"a reuse decision's registry match names no atom, no revision, or no verified repository revision")

// registryEvidence is what PIPE-050 requires a `reuse` decision to name
// beyond the matching function and stored artifact bindRecallDecisions
// already records: the registered atom's own identity, its admitted
// documentation revision, and the exact repository revision that revision
// was verified at.
//
// It is populated only when a reuse decision's contract hash also matches a
// row in the project's atom registry; a contract-hash match found only
// against the project's earlier stored source (indexKnownArtifactContracts,
// searched before PIPE-048 ever wrote a registry row, or before a molecule's
// own registration ran) has no registry evidence to name yet, and is left
// out of the returned map rather than reported with fields it cannot
// honestly fill in. That absence is not itself a refusal: PIPE-051's
// contract-hash guarantee does not depend on whether a registry row happens
// to exist, and a run's own artifact-based reuse must not be downgraded
// merely because registry population has not caught up with it.
type registryEvidence struct {
	// AtomID is the registered atom's own durable identity (domain.AtomID).
	AtomID string
	// DocumentationRevisionID is the exact admitted documentation revision
	// (atomdoc.DocumentationRevisionID) whose contract hash matched.
	DocumentationRevisionID string
	// VerifiedRepositoryRevision is the exact source-repository revision the
	// registry recorded this atom as verified at
	// (storage.AtomDocumentationRevision.SourceRepositoryRevision).
	VerifiedRepositoryRevision string
}

// bindRegistryEvidenceForReuse is PIPE-050's registry-evidence binding.
//
// For every decision bindRecallDecisions already reached as `reuse` (an
// exact contract-hash match — PIPE-051's own guarantee, never touched here),
// it asks one further question: does the project's atom registry — read
// once by loadRegisteredContractIndex, "as it now stands" before this run
// registers anything of its own — carry a row with that same contract hash?
// When it does, this names the atom, its documentation revision, and the
// verified repository revision PIPE-050's own wording requires a reuse
// decision to carry. When it does not, nothing is added for that contract:
// see registryEvidence's own doc comment for why that is not a refusal.
//
// It never turns a `reuse` decision into a `write` decision and never
// touches decisions map bindRecallDecisions returned: PIPE-051's exact
// contract-hash guarantee is the sole authority for whether a contract may
// be reused at all, and this function only ever adds evidence alongside an
// authority already established elsewhere, never substitutes for it.
//
// What it does refuse — with the typed error ErrRegistryEvidenceIncomplete,
// naming the contract — is a registry row that DOES match this contract
// hash but cannot itself name its own atom, its own revision, or its own
// verified repository revision: a malformed row would otherwise silently
// launder an unsubstantiated registry claim into what looks like
// registry-grade evidence, which is exactly the shape of defect PIPE-050
// exists to make impossible to miss.
func bindRegistryEvidenceForReuse(
	decisions map[string]recallDecision,
	registry map[atomdoc.ContractHash]storage.AtomDocumentationRevision,
) (map[string]registryEvidence, error) {
	evidence := map[string]registryEvidence{}
	for name, decision := range decisions {
		if decision.Decision != "reuse" || strings.TrimSpace(decision.ContractHash) == "" {
			continue
		}
		hash, err := atomdoc.ParseContractHash(decision.ContractHash)
		if err != nil {
			continue
		}
		revision, found := registry[hash]
		if !found {
			continue
		}
		if revision.AtomID.IsZero() || revision.RevisionID.IsZero() ||
			strings.TrimSpace(revision.SourceRepositoryRevision) == "" {
			return nil, fmt.Errorf("%w: %s (contract hash %s)",
				ErrRegistryEvidenceIncomplete, name, decision.ContractHash)
		}
		evidence[name] = registryEvidence{
			AtomID:                     revision.AtomID.String(),
			DocumentationRevisionID:    revision.RevisionID.String(),
			VerifiedRepositoryRevision: revision.SourceRepositoryRevision,
		}
	}
	return evidence, nil
}
