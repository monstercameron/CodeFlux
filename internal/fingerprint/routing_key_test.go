package fingerprint

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

func sampleRoutingKeyInput() RoutingKeyInput {
	return RoutingKeyInput{
		TaskClass:           TaskClassBugFix,
		DifficultyTier:      DifficultyTierConditional,
		RequestedAuthority:  []AuthorityClass{AuthorityClassTaskWrite, AuthorityClassNetwork},
		RequiredAssurance:   domain.AssuranceLevelContractChecked,
		Risk:                domain.RiskLevelElevated,
		AffectedPathCount:   2,
		AffectedSymbolCount: 5,
	}
}

// TestMEM022_DifficultyTierMirrorsPipelineVocabulary guards against the
// fingerprint package's mirrored DifficultyTier constants silently drifting
// from internal/pipeline's PIPE-086/PIPE-092 vocabulary, the way AuthorityClass
// already guards against drift from internal/executor's. This is a test-only
// import of internal/pipeline (internal/pipeline does not import
// internal/fingerprint, so there is no production import-cycle risk); the
// production routing_key.go file imports neither.
func TestMEM022_DifficultyTierMirrorsPipelineVocabulary(t *testing.T) {
	want := map[string]DifficultyTier{
		pipeline.TierDirect:      DifficultyTierDirect,
		pipeline.TierConditional: DifficultyTierConditional,
		pipeline.TierStructural:  DifficultyTierStructural,
		pipeline.TierAlgorithmic: DifficultyTierAlgorithmic,
	}
	if len(want) != len(pipeline.KnownTiers()) {
		t.Fatalf("pipeline.KnownTiers() has %d tiers, fingerprint mirrors %d",
			len(pipeline.KnownTiers()), len(want))
	}
	for _, known := range pipeline.KnownTiers() {
		mirrored, ok := want[known]
		if !ok {
			t.Fatalf("pipeline tier %q has no DifficultyTier mirror", known)
		}
		if string(mirrored) != known {
			t.Fatalf("DifficultyTier %q does not match pipeline tier string %q", mirrored, known)
		}
		if !mirrored.IsValid() {
			t.Fatalf("mirrored tier %q reports invalid", mirrored)
		}
	}
	if len(allDifficultyTiers) != len(pipeline.KnownTiers()) {
		t.Fatalf("fingerprint declares %d tiers, pipeline declares %d -- vocabularies have drifted apart",
			len(allDifficultyTiers), len(pipeline.KnownTiers()))
	}
}

// TestMEM022_BuildRoutingKeyIsAPureFunctionOfStructuredFieldsOnly is the
// ticket's central claim: two "tasks" whose RoutingKeyInput agrees on every
// structured field produce the identical key, and RoutingKeyInput has no
// field through which a requirement body (or any other prose) could ever
// reach the projection and break that -- there is nothing to accidentally
// pass two different bodies THROUGH, because the type does not have a body
// field. What is asserted here is what a caller would observe: build the
// same structured-field input twice, from what stand in for two completely
// different tasks, and get back the same key.
func TestMEM022_BuildRoutingKeyIsAPureFunctionOfStructuredFieldsOnly(t *testing.T) {
	// "Task A": a bug fix touching 2 files fixing a nil-pointer panic in the
	// checkout flow.
	taskA := sampleRoutingKeyInput()
	// "Task B": a bug fix touching 2 files fixing an off-by-one error in
	// pagination. Nothing about the requirement text overlaps with task A's
	// at all -- only the structured fields do, and they are identical.
	taskB := sampleRoutingKeyInput()

	keyA, err := BuildRoutingKey(taskA)
	if err != nil {
		t.Fatalf("task A: %v", err)
	}
	keyB, err := BuildRoutingKey(taskB)
	if err != nil {
		t.Fatalf("task B: %v", err)
	}
	hashA, err := keyA.Key()
	if err != nil {
		t.Fatalf("task A key: %v", err)
	}
	hashB, err := keyB.Key()
	if err != nil {
		t.Fatalf("task B key: %v", err)
	}
	if hashA != hashB {
		t.Fatalf("two tasks with identical structured fields produced different keys: %s vs %s", hashA, hashB)
	}

	// Same claim again, but this time the two "different requirement
	// bodies" also differ in their RAW affected-path counts (1 vs 3) that
	// fall in the SAME band -- this is what banding is FOR, and is the part
	// a naive unbanded projection over the raw count would get wrong.
	sameBandLow := sampleRoutingKeyInput()
	sameBandLow.AffectedPathCount = 1
	sameBandHigh := sampleRoutingKeyInput()
	sameBandHigh.AffectedPathCount = 3

	keyLow, err := BuildRoutingKey(sameBandLow)
	if err != nil {
		t.Fatalf("same-band low: %v", err)
	}
	keyHigh, err := BuildRoutingKey(sameBandHigh)
	if err != nil {
		t.Fatalf("same-band high: %v", err)
	}
	hashLow, err := keyLow.Key()
	if err != nil {
		t.Fatal(err)
	}
	hashHigh, err := keyHigh.Key()
	if err != nil {
		t.Fatal(err)
	}
	if hashLow != hashHigh {
		t.Fatalf("affected-path counts 1 and 3 (same band %s) produced different keys: %s vs %s",
			AffectedCountBandSmall, hashLow, hashHigh)
	}

	// And crossing a band edge (3 -> 4) MUST change the key, or the band
	// boundary is decorative.
	acrossBoundary := sampleRoutingKeyInput()
	acrossBoundary.AffectedPathCount = 4
	keyAcross, err := BuildRoutingKey(acrossBoundary)
	if err != nil {
		t.Fatal(err)
	}
	hashAcross, err := keyAcross.Key()
	if err != nil {
		t.Fatal(err)
	}
	if hashAcross == hashHigh {
		t.Fatalf("affected-path counts 3 and 4 cross a band edge but produced the same key: %s", hashAcross)
	}
}

// TestMEM022_BandAffectedCount_TableDriven covers every declared boundary,
// including the exact edge values and zero.
func TestMEM022_BandAffectedCount_TableDriven(t *testing.T) {
	tests := []struct {
		name    string
		count   int
		want    AffectedCountBand
		wantErr bool
	}{
		{"negative refused", -1, "", true},
		{"zero", 0, AffectedCountBandNone, false},
		{"one, bottom of small", 1, AffectedCountBandSmall, false},
		{"three, top edge of small", 3, AffectedCountBandSmall, false},
		{"four, bottom edge of medium", 4, AffectedCountBandMedium, false},
		{"ten, top edge of medium", 10, AffectedCountBandMedium, false},
		{"eleven, bottom of large", 11, AffectedCountBandLarge, false},
		{"large arbitrary", 500, AffectedCountBandLarge, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := BandAffectedCount(tc.count)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("count %d: expected an error, got band %q", tc.count, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("count %d: unexpected error: %v", tc.count, err)
			}
			if got != tc.want {
				t.Fatalf("count %d: got band %q, want %q", tc.count, got, tc.want)
			}
		})
	}
}

// TestMEM022_BuildRoutingKeyRefusesEveryUndeclaredField proves each
// structured field is actually validated rather than passed through.
func TestMEM022_BuildRoutingKeyRefusesEveryUndeclaredField(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(RoutingKeyInput) RoutingKeyInput
	}{
		{"undeclared task class", func(in RoutingKeyInput) RoutingKeyInput {
			in.TaskClass = "not-a-real-class"
			return in
		}},
		{"undeclared difficulty tier", func(in RoutingKeyInput) RoutingKeyInput {
			in.DifficultyTier = "not-a-real-tier"
			return in
		}},
		{"undeclared risk", func(in RoutingKeyInput) RoutingKeyInput {
			in.Risk = "not-a-real-risk"
			return in
		}},
		{"undeclared assurance", func(in RoutingKeyInput) RoutingKeyInput {
			in.RequiredAssurance = "not-a-real-assurance"
			return in
		}},
		{"invalidated assurance refused even though declared", func(in RoutingKeyInput) RoutingKeyInput {
			in.RequiredAssurance = domain.AssuranceLevelInvalidated
			return in
		}},
		{"undeclared requested authority", func(in RoutingKeyInput) RoutingKeyInput {
			in.RequestedAuthority = []AuthorityClass{"not-a-real-authority"}
			return in
		}},
		{"negative affected path count", func(in RoutingKeyInput) RoutingKeyInput {
			in.AffectedPathCount = -1
			return in
		}},
		{"negative affected symbol count", func(in RoutingKeyInput) RoutingKeyInput {
			in.AffectedSymbolCount = -1
			return in
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BuildRoutingKey(tc.mutate(sampleRoutingKeyInput()))
			if err == nil {
				t.Fatal("expected an error, got none")
			}
		})
	}
}

// TestMEM022_ProjectionVersionRecordedOnEveryBuiltKey is the other half of
// MEM-022's stated Output: every key BuildRoutingKey produces carries the
// current projection version, unconditionally.
func TestMEM022_ProjectionVersionRecordedOnEveryBuiltKey(t *testing.T) {
	key, err := BuildRoutingKey(sampleRoutingKeyInput())
	if err != nil {
		t.Fatal(err)
	}
	if key.ProjectionVersion == "" {
		t.Fatal("built routing key carries no projection version")
	}
	if key.ProjectionVersion != RoutingKeyProjectionVersion {
		t.Fatalf("got projection version %q, want %q", key.ProjectionVersion, RoutingKeyProjectionVersion)
	}
}

// TestMEM023_RequireCurrentRoutingKeyProjectionVersion covers the refusal
// table-driven: an exact match passes, and everything else -- including an
// unversioned legacy value and a version one bump away -- is refused with
// the typed error naming both versions.
func TestMEM023_RequireCurrentRoutingKeyProjectionVersion(t *testing.T) {
	tests := []struct {
		name          string
		recordVersion string
		wantErr       bool
	}{
		{"exact current version passes", RoutingKeyProjectionVersion, false},
		{"older version refused", "routing-key-v0", true},
		{"newer version refused", "routing-key-v2", true},
		{"empty/unversioned legacy row refused", "", true},
		{"whitespace-only value refused, not treated as current", "   ", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := RequireCurrentRoutingKeyProjectionVersion(tc.recordVersion)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("record version %q: expected refusal, got nil", tc.recordVersion)
				}
				var mismatch *RoutingKeyProjectionVersionMismatchError
				if !errors.As(err, &mismatch) {
					t.Fatalf("record version %q: error is not *RoutingKeyProjectionVersionMismatchError: %v (%T)",
						tc.recordVersion, err, err)
				}
				if mismatch.RecordVersion != tc.recordVersion {
					t.Fatalf("mismatch.RecordVersion = %q, want %q", mismatch.RecordVersion, tc.recordVersion)
				}
				if mismatch.CurrentVersion != RoutingKeyProjectionVersion {
					t.Fatalf("mismatch.CurrentVersion = %q, want %q", mismatch.CurrentVersion, RoutingKeyProjectionVersion)
				}
				if !errors.Is(err, ErrRoutingKeyProjectionVersionMismatch) {
					t.Fatalf("record version %q: errors.Is against the sentinel failed", tc.recordVersion)
				}
				return
			}
			if err != nil {
				t.Fatalf("record version %q: unexpected refusal: %v", tc.recordVersion, err)
			}
		})
	}
}

// TestMEM023_RefusalIsNotBypassableByAZeroValue is a named, explicit
// assertion of the property the ticket calls out by name: the Go zero value
// for the field a caller would forget to set (the empty string) must NOT be
// silently treated as "the current version". If a future edit added a
// `if recordVersion == "" { return nil }` fast path, this test is what would
// catch it.
func TestMEM023_RefusalIsNotBypassableByAZeroValue(t *testing.T) {
	var zeroValue string // the Go zero value, exactly what an unset struct field holds
	err := RequireCurrentRoutingKeyProjectionVersion(zeroValue)
	if err == nil {
		t.Fatal("the zero-value projection version was accepted as current")
	}
	var mismatch *RoutingKeyProjectionVersionMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("zero value did not produce the typed refusal: %v (%T)", err, err)
	}
}

// TestMEM022_RoutingKeyValueValidateRefusesAForeignProjectionVersion proves
// Validate (not just RequireCurrentRoutingKeyProjectionVersion) refuses a
// RoutingKeyValue that claims a projection version other than the current
// one -- guarding a caller who builds or deserializes a RoutingKeyValue by
// hand rather than through BuildRoutingKey.
func TestMEM022_RoutingKeyValueValidateRefusesAForeignProjectionVersion(t *testing.T) {
	key, err := BuildRoutingKey(sampleRoutingKeyInput())
	if err != nil {
		t.Fatal(err)
	}
	key.ProjectionVersion = "routing-key-v0"
	if err := key.Validate(); err == nil {
		t.Fatal("Validate accepted a foreign projection version")
	}
	if _, err := key.CanonicalJSON(); err == nil {
		t.Fatal("CanonicalJSON accepted a foreign projection version")
	}
	if _, err := key.Key(); err == nil {
		t.Fatal("Key accepted a foreign projection version")
	}
}
