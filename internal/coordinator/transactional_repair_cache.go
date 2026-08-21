package coordinator

import (
	"fmt"
	"sync"
)

type repairCheckKind string

const (
	repairCheckShape          repairCheckKind = "shape"
	repairCheckCompile        repairCheckKind = "compile"
	repairCheckTest           repairCheckKind = "test"
	repairCheckGOODOracle     repairCheckKind = "good-oracle"
	repairCheckStaticAnalysis repairCheckKind = "static-analysis"
	repairCheckContextSlice   repairCheckKind = "context-slice"
)

func (kind repairCheckKind) valid() bool {
	switch kind {
	case repairCheckShape, repairCheckCompile, repairCheckTest, repairCheckGOODOracle, repairCheckStaticAnalysis, repairCheckContextSlice:
		return true
	default:
		return false
	}
}

type repairCacheKey struct {
	ProjectID             string
	ToolchainHash         string
	Kind                  repairCheckKind
	CandidateHash         string
	DependencyClosureHash string
}

func (key repairCacheKey) validate() error {
	if key.ProjectID == "" || !key.Kind.valid() || !isCanonicalSHA256(key.ToolchainHash) ||
		!isCanonicalSHA256(key.CandidateHash) || !isCanonicalSHA256(key.DependencyClosureHash) {
		return fmt.Errorf("invalid repair cache key")
	}
	return nil
}

type repairCacheResult struct {
	Passed     bool
	ResultHash string
}

// repairResultCache is deliberately exact-match only. Dependency uncertainty
// is represented by refusing lookup, never by selecting a broader cached row.
type repairResultCache struct {
	mu      sync.RWMutex
	results map[repairCacheKey]repairCacheResult
}

func newRepairResultCache() *repairResultCache {
	return &repairResultCache{results: make(map[repairCacheKey]repairCacheResult)}
}

func (cache *repairResultCache) Put(key repairCacheKey, result repairCacheResult) error {
	if err := key.validate(); err != nil || !isCanonicalSHA256(result.ResultHash) {
		return fmt.Errorf("record repair cache result: invalid key or result")
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if existing, found := cache.results[key]; found && existing != result {
		return fmt.Errorf("record repair cache result: immutable key already has a different result")
	}
	cache.results[key] = result
	return nil
}

func (cache *repairResultCache) Get(key repairCacheKey, dependencyCertain bool) (repairCacheResult, bool) {
	if !dependencyCertain || key.validate() != nil {
		return repairCacheResult{}, false
	}
	cache.mu.RLock()
	defer cache.mu.RUnlock()
	result, found := cache.results[key]
	return result, found
}

func isCanonicalSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if character < '0' || (character > '9' && character < 'a') || character > 'f' {
			return false
		}
	}
	return true
}
