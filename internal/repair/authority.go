package repair

import "fmt"

// AuthorityManifest binds every gate, review, and promotion decision to the
// exact authority and candidate context that produced it.
type AuthorityManifest struct {
	MustHash       string `json:"must_hash"`
	GoodHash       string `json:"good_hash"`
	PreferenceHash string `json:"preference_hash"`
	MemoryHash     string `json:"memory_hash"`
	ShapeHash      string `json:"shape_hash"`
	CandidateHash  string `json:"candidate_hash"`
	Hash           string `json:"authority_manifest_hash"`
}

func NewAuthorityManifest(must, good, preference, memory, shape, candidate string) (AuthorityManifest, error) {
	for label, hash := range map[string]string{
		"MUST manifest": must, "GOOD manifest": good, "PREF manifest": preference,
		"MEMORY manifest": memory, "SHAPE manifest": shape, "candidate": candidate,
	} {
		if err := validateHash(label, hash); err != nil {
			return AuthorityManifest{}, err
		}
	}
	manifest := AuthorityManifest{MustHash: must, GoodHash: good, PreferenceHash: preference, MemoryHash: memory, ShapeHash: shape, CandidateHash: candidate}
	hash, err := canonicalHash(manifest)
	if err != nil {
		return AuthorityManifest{}, fmt.Errorf("hash authority manifest: %w", err)
	}
	manifest.Hash = hash
	return manifest, nil
}

func (manifest AuthorityManifest) ValidateCurrent(candidateHash, authorityManifestHash string) error {
	withoutHash := manifest
	withoutHash.Hash = ""
	expected, err := canonicalHash(withoutHash)
	if err != nil || expected != manifest.Hash {
		return fmt.Errorf("%w: authority manifest integrity failure", ErrInvalid)
	}
	if manifest.CandidateHash != candidateHash {
		return fmt.Errorf("%w: STALE_FRONTIER", ErrInvalid)
	}
	if manifest.Hash != authorityManifestHash {
		return fmt.Errorf("%w: STALE_AUTHORITY", ErrInvalid)
	}
	return nil
}
