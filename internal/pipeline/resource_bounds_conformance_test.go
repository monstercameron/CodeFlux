package pipeline

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// PIPE-171: the resource registry's half of the both-directions scan.
//
// It shares the retry registry's go/ast pass (scanBoundConstants) and applies
// the same two directions to ResourceBounds, so a bound that is REPRESENTABLE
// here and unregistered fails exactly as loudly as an unregistered retry bound
// does. That property is the whole reason the sibling table was worth building
// rather than widening RetryBoundKind: a second table with no scan behind it
// would be a document, and a document is what the registry replaced.

// TestPIPE171_TheResourceRegistryIsStructurallySound checks the table against
// its own invariants before either direction of the comparison.
func TestPIPE171_TheResourceRegistryIsStructurallySound(t *testing.T) {
	if len(ResourceBounds) == 0 {
		t.Fatal("the resource-bound registry is empty")
	}
	for _, problem := range ValidateResourceBounds(ResourceBounds) {
		t.Error(problem)
	}
}

// TestPIPE171_NoResourceBoundIsZeroOrNegative is the boundedness invariant in
// its stricter resource form.
//
// A retry bound may legitimately be zero -- the codex adapter declines retry
// authority, and that zero means "none" rather than "no limit". A resource
// bound of zero is a queue that holds nothing or a row that stores no bytes,
// so there is no by-design case and the type offers no flag to excuse one.
func TestPIPE171_NoResourceBoundIsZeroOrNegative(t *testing.T) {
	for _, bound := range ResourceBounds {
		if bound.Value <= 0 {
			t.Errorf("%s = %d; a resource bound has no zero-by-design case",
				bound.Name, bound.Value)
		}
	}
}

// TestPIPE171_EveryResourceBoundMatchesItsSourceConstant is the
// registry-to-source direction: drift.
func TestPIPE171_EveryResourceBoundMatchesItsSourceConstant(t *testing.T) {
	root := repositoryRootForRetryScan(t)
	scanned := scanResourceShapedConstants(t, root)

	for _, bound := range ResourceBounds {
		found, present := scanned[bound.Name]
		if !present {
			t.Errorf("%s is registered from %s but the scan found no such "+
				"constant; either it was renamed or removed, or it moved out "+
				"of the covered packages", bound.Name, bound.Source)
			continue
		}
		if found.Value != bound.Value {
			t.Errorf("%s: the registry says %d and %s:%d says %d. The registry "+
				"is describing a harness that no longer exists",
				bound.Name, bound.Value, found.File, found.Line, found.Value)
		}
		if found.Unit == RetryUnitMilliseconds && bound.Unit != RetryUnitMilliseconds {
			t.Errorf("%s is a duration in source but is registered as %q",
				bound.Name, bound.Unit)
		}
		wantPath := filepath.ToSlash(bound.SourcePath())
		if gotPath := filepath.ToSlash(found.File); gotPath != wantPath {
			t.Errorf("%s is registered at %s but was found at %s",
				bound.Name, wantPath, gotPath)
		}
		if _, err := os.Stat(filepath.Join(root, bound.SourcePath())); err != nil {
			t.Errorf("%s names source file %s, which cannot be read: %v",
				bound.Name, bound.SourcePath(), err)
		}
	}
}

// TestPIPE171_EveryResourceShapedConstantIsRegistered is the source-to-registry
// direction: growth.
func TestPIPE171_EveryResourceShapedConstantIsRegistered(t *testing.T) {
	root := repositoryRootForRetryScan(t)
	scanned := scanResourceShapedConstants(t, root)

	names := make([]string, 0, len(scanned))
	for name := range scanned {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if _, exempt := resourceBoundScanExemptions[name]; exempt {
			continue
		}
		// A constant may legitimately be a RETRY bound whose name happens to
		// carry a resource concept word; it is registered, just in the other
		// table.
		if _, registered := RetryBoundNamed(name); registered {
			continue
		}
		if _, registered := ResourceBoundNamed(name); registered {
			continue
		}
		found := scanned[name]
		t.Errorf("%s:%d declares %s = %d, which is resource-shaped and "+
			"unregistered. Add it to ResourceBounds with a rationale, or "+
			"record it in resourceBoundScanExemptions with the reason it is "+
			"not a resource bound", found.File, found.Line, name, found.Value)
	}
}

// TestPIPE171_NoResourceExemptionOutlivesItsConstant keeps the resource
// exemption list from becoming a graveyard, the same discipline the retry side
// applies to its own.
func TestPIPE171_NoResourceExemptionOutlivesItsConstant(t *testing.T) {
	root := repositoryRootForRetryScan(t)
	scanned := scanResourceShapedConstants(t, root)

	names := make([]string, 0, len(resourceBoundScanExemptions))
	for name := range resourceBoundScanExemptions {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if _, present := scanned[name]; !present {
			t.Errorf("%s is recorded as a resource-scan exemption (%q) but the "+
				"scan no longer finds it; delete the exemption", name,
				resourceBoundScanExemptions[name])
		}
		if reason := strings.TrimSpace(resourceBoundScanExemptions[name]); reason == "" {
			t.Errorf("%s is exempted with no reason, which is a mute button "+
				"rather than a judgement", name)
		}
	}
}

// TestPIPE171_TheOutOfScopeRulingsCarryTheirReasons pins the third list.
//
// boundsRuledOutOfScanScope holds decisions about constants the scan cannot
// see, so unlike the two exemption maps it cannot be checked against the
// source. What CAN be checked is that every ruling states a reason -- the
// point of writing a ruling down is that the next auditor reads why instead of
// re-deriving it, and an entry with an empty reason has already failed at
// that.
func TestPIPE171_TheOutOfScopeRulingsCarryTheirReasons(t *testing.T) {
	if len(boundsRuledOutOfScanScope) == 0 {
		t.Skip("no out-of-scope rulings are recorded")
	}
	for subject, reason := range boundsRuledOutOfScanScope {
		if strings.TrimSpace(subject) == "" {
			t.Error("a ruling names no subject")
		}
		if strings.TrimSpace(reason) == "" {
			t.Errorf("the ruling for %q states no reason", subject)
		}
	}
}

// TestPIPE171_TheTwoRegistriesDoNotOverlap is the sibling-table invariant.
//
// One constant, one table. A name in both would mean two rows claiming to
// describe the same number under two vocabularies, and a reader joining on the
// name would get whichever the code happened to check first -- which is the
// collision the vocabulary rules refuse everywhere else.
func TestPIPE171_TheTwoRegistriesDoNotOverlap(t *testing.T) {
	for _, resource := range ResourceBounds {
		if retry, found := RetryBoundNamed(resource.Name); found {
			t.Errorf("%s is registered in both tables (%s and %s); a bound is "+
				"a retry bound or a resource bound, not both",
				resource.Name, retry.Source, resource.Source)
		}
	}
}

// TestPIPE171_TheResourceKindSetIsClosedAndSorted mirrors the retry side's
// closed-set pin.
func TestPIPE171_TheResourceKindSetIsClosedAndSorted(t *testing.T) {
	kinds := ResourceBoundKinds()
	if len(kinds) != 4 {
		t.Errorf("ResourceBoundKinds holds %d kind(s); the doc says four",
			len(kinds))
	}
	for index := 1; index < len(kinds); index++ {
		if kinds[index-1] >= kinds[index] {
			t.Errorf("ResourceBoundKinds is not sorted at %d: %q then %q",
				index, kinds[index-1], kinds[index])
		}
	}
	for _, kind := range kinds {
		if !kind.Valid() {
			t.Errorf("%q is enumerated and not valid", kind)
		}
	}
	for _, rejected := range []ResourceBoundKind{
		"", " ", "queue", "Queue-Capacity", "batch", "durable-capture",
		"model-turn-repair",
	} {
		if rejected.Valid() {
			t.Errorf("%q is accepted; the resource kind set is not closed", rejected)
		}
	}

	grouped := 0
	for _, kind := range kinds {
		grouped += len(ResourceBoundsOfKind(kind))
	}
	if grouped != len(ResourceBounds) {
		t.Errorf("the kind groups hold %d of %d registered bound(s), so an "+
			"entry has a kind no group collects", grouped, len(ResourceBounds))
	}
	if len(ResourceBoundsOfKind("invented")) != 0 {
		t.Error("an unknown kind returns members")
	}
	if _, found := ResourceBoundNamed("nothingIsCalledThis"); found {
		t.Error("ResourceBoundNamed found a bound that does not exist")
	}
}

// TestPIPE171_AMirroredBoundNamesWhereItIsMirrored pins the pairing rule.
//
// Two of these numbers are restated as SQL CHECK constraints. A bound enforced
// in two places that disagree is worse than a bound enforced in one: the
// writer accepts what the schema then rejects, inside a transaction somebody
// has already committed to. The registry cannot check the SQL, but it can
// refuse to let the second enforcement point go unnamed.
func TestPIPE171_AMirroredBoundNamesWhereItIsMirrored(t *testing.T) {
	mirrored := 0
	for _, bound := range ResourceBounds {
		if strings.TrimSpace(bound.MirroredBy) == "" {
			continue
		}
		mirrored++
		if !strings.Contains(strings.ToUpper(bound.MirroredBy), "CHECK") {
			t.Errorf("%s says it is mirrored by %q, which does not name a "+
				"constraint a reader could go and read",
				bound.Name, bound.MirroredBy)
		}
	}
	if mirrored == 0 {
		t.Error("no bound records a mirror; both durable-capture bounds are " +
			"restated as schema CHECKs and should say so")
	}
}
