package repair

import (
	"fmt"
	"slices"
)

type DerivedPatchDelta struct {
	BeforeHash, AfterHash                                       string
	FindingsResolved, SymbolsChanged, APIsChanged, GOODAffected []string
}
type PredecessorPatch struct {
	ID, BeforeHash, AfterHash                                   string
	FindingsResolved, SymbolsChanged, APIsChanged, GOODAffected []string
	Hash                                                        string
}

func ProjectPredecessor(id, currentBase string, delta DerivedPatchDelta) (PredecessorPatch, error) {
	if validateID("predecessor id", id) != nil || validateHash("current base", currentBase) != nil || validateHash("before hash", delta.BeforeHash) != nil || validateHash("after hash", delta.AfterHash) != nil {
		return PredecessorPatch{}, fmt.Errorf("%w: malformed predecessor", ErrInvalid)
	}
	if currentBase != delta.BeforeHash {
		return PredecessorPatch{}, fmt.Errorf("%w: stale predecessor hash", ErrInvalid)
	}
	if delta.AfterHash == delta.BeforeHash {
		return PredecessorPatch{}, fmt.Errorf("%w: predecessor has no delta", ErrInvalid)
	}
	var err error
	p := PredecessorPatch{ID: id, BeforeHash: delta.BeforeHash, AfterHash: delta.AfterHash}
	if p.FindingsResolved, err = canonicalStrings(delta.FindingsResolved); err != nil {
		return PredecessorPatch{}, err
	}
	if len(p.FindingsResolved) == 0 {
		return PredecessorPatch{}, fmt.Errorf("%w: predecessor resolves no finding", ErrInvalid)
	}
	if p.SymbolsChanged, err = canonicalStrings(delta.SymbolsChanged); err != nil {
		return PredecessorPatch{}, err
	}
	if p.APIsChanged, err = canonicalStrings(delta.APIsChanged); err != nil {
		return PredecessorPatch{}, err
	}
	if p.GOODAffected, err = canonicalStrings(delta.GOODAffected); err != nil {
		return PredecessorPatch{}, err
	}
	without := p
	without.Hash = ""
	p.Hash, err = canonicalHash(without)
	return p, err
}

func (p PredecessorPatch) EqualFacts(other PredecessorPatch) bool {
	return p.ID == other.ID && p.BeforeHash == other.BeforeHash && p.AfterHash == other.AfterHash && slices.Equal(p.FindingsResolved, other.FindingsResolved) && slices.Equal(p.SymbolsChanged, other.SymbolsChanged) && slices.Equal(p.APIsChanged, other.APIsChanged) && slices.Equal(p.GOODAffected, other.GOODAffected) && p.Hash == other.Hash
}
