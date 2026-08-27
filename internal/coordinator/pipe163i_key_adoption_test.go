package coordinator

import (
	"sort"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestPIPE163i_TheCollapsedKeysAreUnadopted is the oracle check that licensed
// the key-pair collapses this lane made after wave 164e, kept as a guard.
//
// pipeline.AdoptedKeyReader is the authority on whether a spelling may be
// renamed, and it is deliberately consulted here rather than by reading
// adoptedKeys' source: the map is edited by every lane that finds a durable
// reader, so a decision taken from a copy read an hour ago is a decision taken
// against a stale map. Every key below was renamed or dropped on the strength
// of this returning empty for it.
//
// If a later lane adopts one of these -- proves a cross-run reader matches it
// against rows nobody can rewrite -- this test fails, and the collapse that
// removed its old spelling has to be reconsidered rather than discovered by a
// reader getting nothing back.
func TestPIPE163i_TheCollapsedKeysAreUnadopted(t *testing.T) {
	collapsed := map[string]string{
		"resources_declared":  "dropped: duplicated resources_examined",
		"kill_points_sampled": "renamed: kill_points_examined",
		"iterations_run":      "dropped: derivable from depth_per_command",
		"budget_exhausted_by": "dropped: lossy across commands; depth_per_command carries it per command",
		"platform_scope":      "dropped: superseded by claims_unmeasured",
		"toolchain_sha":       "renamed: toolchain_sha256, the spelling the verdict path already used",
		"claims":              "renamed: concurrency_claims",
		"violations":          "renamed: resource_violations",
	}

	names := make([]string, 0, len(collapsed))
	for key := range collapsed {
		names = append(names, key)
	}
	sort.Strings(names)

	for _, key := range names {
		if reader := pipeline.AdoptedKeyReader(key); reader != "" {
			t.Errorf("%q is adopted by %s, so it keeps its spelling and the "+
				"collapse recorded for it (%s) must be reverted and the pair "+
				"documented instead", key, reader, collapsed[key])
		}
	}
}

// TestPIPE163i_TheKeysThisLaneKeptAreAdoptedOrLoadBearing is the other
// direction: the keys this lane did NOT collapse, and why each one stayed.
//
// commands_probed is the one genuine adoption in this file set. The rest are
// load-bearing facts rather than duplicate spellings, and recording that here
// stops the next sweep from reading them as leftovers.
func TestPIPE163i_TheKeysThisLaneKeptAreAdoptedOrLoadBearing(t *testing.T) {
	if reader := pipeline.AdoptedKeyReader("commands_probed"); reader == "" {
		t.Error("commands_probed is no longer adopted; stage 54 kept its " +
			"spelling only because a durable reader pinned it, so if that " +
			"reader is gone it should fold into the population subject")
	}
	// These are not adopted and were still kept: each names a fact no other
	// key carries. A vocabulary sweep that removes them removes evidence.
	for key, why := range map[string]string{
		"iteration_budget": "the declared bound; not derivable from what ran",
		"mismatched":       "which artifacts differed, which no count carries",
		"toolchain":        "the toolchain identity the comparison ran under",
		"entry_points":     "which entry points, not how many",
		"package_mains":    "the produced mains this stage could not drive",
	} {
		if reader := pipeline.AdoptedKeyReader(key); reader != "" {
			t.Logf("%q has since been adopted by %s (kept here because %s)",
				key, reader, why)
		}
	}
}
