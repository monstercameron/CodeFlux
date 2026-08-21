package repair

import (
	"fmt"
	"slices"
	"strings"
)

type LedgerKind string

const (
	LedgerMUST   LedgerKind = "MUST"
	LedgerGOOD   LedgerKind = "GOOD"
	LedgerPREF   LedgerKind = "PREF"
	LedgerMEMORY LedgerKind = "MEMORY"
)

type MemoryContext struct {
	ID, RevisionID, Hash, ExposureID string
	ProjectID, CandidateHash         string
	Surfaces                         SurfaceSet
	Eligible, AdvisoryOnly           bool
}

type ContextAuthority struct {
	ID        string
	Kind      LedgerKind
	Hash      string
	Surfaces  SurfaceSet
	Oracle    string
	Committed bool
}
type CodeSlice struct {
	ID, Hash string
	Surfaces SurfaceSet
}
type DependencyFact struct {
	From, To  string
	Uncertain bool
}
type ContextInput struct {
	Findings           []Finding
	Authority          []ContextAuthority
	Code               []CodeSlice
	Dependencies       []DependencyFact
	RequiredTests      []string
	Memory             []MemoryContext
	ProjectID          string
	Allowed, Forbidden SurfaceSet
	BaseHash           string
}
type PatchContext struct {
	BADIDs, MUSTRelevant, GOODRelevant, PREFRelevant, MEMORYRelevant, MemoryExposureIDs, CodeSliceIDs, DependencyFacts, RequiredTests []string
	Allowed, Forbidden                                                                                                                SurfaceSet
	BaseHash, Hash                                                                                                                    string
}
type VerificationProjection struct {
	GOODIDs []string
	Hash    string
}
type ContextProjections struct {
	Prompt     PatchContext
	PromptGOOD VerificationProjection
	HostGOOD   VerificationProjection
}

func SlicePatchContext(input ContextInput) (ContextProjections, error) {
	if validateHash("context base", input.BaseHash) != nil || len(input.Findings) == 0 {
		return ContextProjections{}, fmt.Errorf("%w: context requires findings and base", ErrInvalid)
	}
	bad := []string{}
	relevant, _ := NewSurfaceSet()
	for _, finding := range input.Findings {
		if validateID("finding", finding.ID) != nil {
			return ContextProjections{}, fmt.Errorf("%w: malformed context finding", ErrInvalid)
		}
		bad = append(bad, finding.ID)
		findingSet, setErr := NewSurfaceSet(finding.AffectedSurfaces...)
		if setErr != nil {
			return ContextProjections{}, setErr
		}
		relevant, setErr = mergeSurfaceSets(relevant, findingSet)
		if setErr != nil {
			return ContextProjections{}, setErr
		}
	}
	var err error
	// Traverse deterministic dependency facts. An uncertain edge widens in both directions.
	changed := true
	for changed {
		changed = false
		for _, edge := range input.Dependencies {
			from, to := surfaceByKey(relevant, edge.From), surfaceByKey(relevant, edge.To)
			if from != nil && to == nil {
				if candidate := surfaceFromInputs(input, edge.To); candidate != nil {
					relevant, err = mergeSurfaceSets(relevant, mustSet(*candidate))
					if err != nil {
						return ContextProjections{}, err
					}
					changed = true
				}
			}
			if edge.Uncertain && to != nil && from == nil {
				if candidate := surfaceFromInputs(input, edge.From); candidate != nil {
					relevant, err = mergeSurfaceSets(relevant, mustSet(*candidate))
					if err != nil {
						return ContextProjections{}, err
					}
					changed = true
				}
			}
		}
	}
	prompt := PatchContext{Allowed: input.Allowed, Forbidden: input.Forbidden, BaseHash: input.BaseHash}
	prompt.BADIDs, _ = canonicalStrings(bad)
	hostGoodIDs := []string{}
	for _, authority := range input.Authority {
		if validateID("authority", authority.ID) != nil || validateHash("authority hash", authority.Hash) != nil {
			return ContextProjections{}, fmt.Errorf("%w: malformed authority", ErrInvalid)
		}
		if authority.Kind == LedgerGOOD && authority.Committed {
			hostGoodIDs = append(hostGoodIDs, authority.ID)
		}
		overlap, overlapErr := authority.Surfaces.Intersects(relevant)
		if overlapErr != nil {
			return ContextProjections{}, overlapErr
		}
		if !overlap {
			continue
		}
		switch authority.Kind {
		case LedgerMUST:
			prompt.MUSTRelevant = append(prompt.MUSTRelevant, authority.ID)
		case LedgerGOOD:
			if authority.Committed {
				prompt.GOODRelevant = append(prompt.GOODRelevant, authority.ID)
			}
		case LedgerPREF:
			prompt.PREFRelevant = append(prompt.PREFRelevant, authority.ID)
		default:
			return ContextProjections{}, fmt.Errorf("%w: unknown ledger kind", ErrInvalid)
		}
	}
	for _, memory := range input.Memory {
		if validateID("memory", memory.ID) != nil || validateID("memory revision", memory.RevisionID) != nil ||
			validateID("memory exposure", memory.ExposureID) != nil || validateHash("memory hash", memory.Hash) != nil ||
			memory.ProjectID == "" || memory.ProjectID != input.ProjectID || !memory.Eligible || !memory.AdvisoryOnly {
			return ContextProjections{}, fmt.Errorf("%w: ineligible or authority-bearing memory", ErrInvalid)
		}
		overlap, overlapErr := memory.Surfaces.Intersects(relevant)
		if overlapErr != nil {
			return ContextProjections{}, overlapErr
		}
		if overlap {
			prompt.MEMORYRelevant = append(prompt.MEMORYRelevant, memory.ID+"@"+memory.RevisionID)
			prompt.MemoryExposureIDs = append(prompt.MemoryExposureIDs, memory.ExposureID)
		}
	}
	for _, slice := range input.Code {
		if validateID("code slice", slice.ID) != nil || validateHash("code slice hash", slice.Hash) != nil {
			return ContextProjections{}, fmt.Errorf("%w: malformed code slice", ErrInvalid)
		}
		overlap, overlapErr := slice.Surfaces.Intersects(relevant)
		if overlapErr != nil {
			return ContextProjections{}, overlapErr
		}
		if overlap {
			prompt.CodeSliceIDs = append(prompt.CodeSliceIDs, slice.ID)
		}
	}
	for _, edge := range input.Dependencies {
		if surfaceByKey(relevant, edge.From) != nil || surfaceByKey(relevant, edge.To) != nil {
			prompt.DependencyFacts = append(prompt.DependencyFacts, edge.From+"->"+edge.To+fmt.Sprintf("?%t", edge.Uncertain))
		}
	}
	var lists = []*[]string{&prompt.MUSTRelevant, &prompt.GOODRelevant, &prompt.PREFRelevant, &prompt.MEMORYRelevant, &prompt.MemoryExposureIDs, &prompt.CodeSliceIDs, &prompt.DependencyFacts}
	for _, list := range lists {
		*list, err = canonicalStrings(*list)
		if err != nil {
			return ContextProjections{}, err
		}
	}
	prompt.RequiredTests, err = canonicalStrings(input.RequiredTests)
	if err != nil {
		return ContextProjections{}, err
	}
	without := prompt
	without.Hash = ""
	prompt.Hash, err = canonicalHash(without)
	if err != nil {
		return ContextProjections{}, err
	}
	promptGood := VerificationProjection{GOODIDs: append([]string(nil), prompt.GOODRelevant...)}
	promptGood.Hash, err = canonicalHash(promptGood.GOODIDs)
	if err != nil {
		return ContextProjections{}, err
	}
	hostGood := VerificationProjection{}
	hostGood.GOODIDs, err = canonicalStrings(hostGoodIDs)
	if err != nil {
		return ContextProjections{}, err
	}
	hostGood.Hash, err = canonicalHash(hostGood.GOODIDs)
	if err != nil {
		return ContextProjections{}, err
	}
	return ContextProjections{prompt, promptGood, hostGood}, nil
}
func mustSet(surface Surface) SurfaceSet { set, _ := NewSurfaceSet(surface); return set }
func surfaceByKey(set SurfaceSet, key string) *Surface {
	for _, item := range set.items {
		if item.Key() == key {
			copy := item
			return &copy
		}
	}
	return nil
}
func surfaceFromInputs(input ContextInput, key string) *Surface {
	for _, set := range []SurfaceSet{input.Allowed, input.Forbidden} {
		if found := surfaceByKey(set, key); found != nil {
			return found
		}
	}
	for _, a := range input.Authority {
		if found := surfaceByKey(a.Surfaces, key); found != nil {
			return found
		}
	}
	for _, c := range input.Code {
		if found := surfaceByKey(c.Surfaces, key); found != nil {
			return found
		}
	}
	for _, memory := range input.Memory {
		if found := surfaceByKey(memory.Surfaces, key); found != nil {
			return found
		}
	}
	return nil
}

func (projection VerificationProjection) Contains(id string) bool {
	return slices.Contains(projection.GOODIDs, id)
}
func (context PatchContext) MaterializedIDs() string {
	ids := append([]string{}, context.MUSTRelevant...)
	ids = append(ids, context.GOODRelevant...)
	ids = append(ids, context.PREFRelevant...)
	ids = append(ids, context.MEMORYRelevant...)
	return strings.Join(ids, ",")
}
