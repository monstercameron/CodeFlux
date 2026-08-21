package coordinator

import "testing"

func TestRepairCacheRequiresExactProjectToolchainCandidateAndClosure(t *testing.T) {
	cache := newRepairResultCache()
	hash := func(character byte) string {
		value := make([]byte, 64)
		for index := range value {
			value[index] = character
		}
		return string(value)
	}
	key := repairCacheKey{ProjectID: "project-a", ToolchainHash: hash('a'), Kind: repairCheckCompile, CandidateHash: hash('b'), DependencyClosureHash: hash('c')}
	want := repairCacheResult{Passed: true, ResultHash: hash('d')}
	if err := cache.Put(key, want); err != nil {
		t.Fatal(err)
	}
	if got, found := cache.Get(key, true); !found || got != want {
		t.Fatalf("exact lookup = %+v, %v", got, found)
	}
	for name, mutate := range map[string]func(*repairCacheKey){
		"project":   func(key *repairCacheKey) { key.ProjectID = "project-b" },
		"toolchain": func(key *repairCacheKey) { key.ToolchainHash = hash('e') },
		"candidate": func(key *repairCacheKey) { key.CandidateHash = hash('e') },
		"closure":   func(key *repairCacheKey) { key.DependencyClosureHash = hash('e') },
	} {
		t.Run(name, func(t *testing.T) {
			changed := key
			mutate(&changed)
			if _, found := cache.Get(changed, true); found {
				t.Fatal("incompatible cache row satisfied lookup")
			}
		})
	}
	if _, found := cache.Get(key, false); found {
		t.Fatal("uncertain dependency closure reused cached result")
	}
}

func TestRepairCacheIsImmutableForOneContentKey(t *testing.T) {
	cache := newRepairResultCache()
	hash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	key := repairCacheKey{ProjectID: "project", ToolchainHash: hash, Kind: repairCheckTest, CandidateHash: hash, DependencyClosureHash: hash}
	if err := cache.Put(key, repairCacheResult{Passed: true, ResultHash: hash}); err != nil {
		t.Fatal(err)
	}
	if err := cache.Put(key, repairCacheResult{Passed: false, ResultHash: hash}); err == nil {
		t.Fatal("conflicting result replaced immutable cache row")
	}
}
