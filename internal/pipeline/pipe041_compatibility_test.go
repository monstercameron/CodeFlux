package pipeline

import (
	"errors"
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestPIPE041_StageSitsAt64 asserts against the real Flow/Requires table,
// not a literal, per the fan-out coordination note that 19 concurrent
// lanes are adding sibling stages at the same time -- the same shape
// TestPIPE040_StageSitsAt63 uses for its own sibling stage.
func TestPIPE041_StageSitsAt64(t *testing.T) {
	if StageCompatibility != 64 {
		t.Fatalf("StageCompatibility = %d, want 64", StageCompatibility)
	}
	stage, ok := StageByNumber(64)
	if !ok {
		t.Fatal("no stage recorded at number 64")
	}
	if stage.Name != "compatibility" {
		t.Fatalf("stage 64 is named %q, want %q", stage.Name, "compatibility")
	}
	if stage.Gate == "" {
		t.Fatal("compatibility states no gate")
	}
}

// TestPIPE041_DeclaredInCheckIndexes proves the vocabulary got wired
// everywhere a stage has to be, the same shape TestPIPE040_DeclaredInCheckIndexes
// and TestPIPE026_DependencyBudgetIsAStageOfTheFlow use for their own
// sibling stages.
func TestPIPE041_DeclaredInCheckIndexes(t *testing.T) {
	if _, ok := CheckFor(StageCompatibility); !ok {
		t.Error("StageCompatibility has no entry in Checks")
	}
	if _, ok := CaptureClassFor(StageCompatibility); !ok {
		t.Error("StageCompatibility has no entry in CaptureIndex")
	}
	if _, ok := RequirementFor(StageCompatibility); !ok {
		t.Error("StageCompatibility has no entry in Requirements")
	}
	if _, ok := ResourceClassFor(StageCompatibility); !ok {
		t.Error("StageCompatibility has no entry in ResourceClasses")
	}
	if phase, ok := PhaseOf(StageCompatibility); !ok || phase != PhaseVerification {
		t.Errorf("PhaseOf(StageCompatibility) = %q, %v; want %q, true", phase, ok, PhaseVerification)
	}

	// Filtered to findings that name this ticket's own stage rather than
	// asserting the whole-repository validators are clean outright: other
	// sibling tickets are appending their own stages to these same tables
	// in the same wave, and a sibling's still-incomplete stage must not
	// make this ticket's own test red for a gap that is not this ticket's
	// to fix.
	mentionsThisStage := func(findings []string) []string {
		var relevant []string
		for _, finding := range findings {
			if strings.Contains(finding, "compatibility") || strings.Contains(finding, "stage 64") {
				relevant = append(relevant, finding)
			}
		}
		return relevant
	}
	if findings := mentionsThisStage(ValidateChecks()); len(findings) > 0 {
		t.Fatalf("ValidateChecks findings for compatibility: %v", findings)
	}
	if findings := mentionsThisStage(ValidateRequirements()); len(findings) > 0 {
		t.Fatalf("ValidateRequirements findings for compatibility: %v", findings)
	}
	if findings := mentionsThisStage(ValidateResourceClasses()); len(findings) > 0 {
		t.Fatalf("ValidateResourceClasses findings for compatibility: %v", findings)
	}
}

// ---------------------------------------------------------------------
// Claim 3: interoperate with an older peer's wire contract.
// ---------------------------------------------------------------------

// TestPIPE041_RealProtoFieldRemovalFailsByName is claim 3 proven against
// this repository's own actual wire contract rather than invented field
// numbers: it parses the real SessionEvent message out of
// api/proto/codeflux/v1/session.proto with ParseProtoMessageFields, then
// simulates an older "previous" version that additionally had a field the
// current message no longer declares. ValidateCompatibility must refuse
// that with a typed *RemovedFieldError naming the field.
func TestPIPE041_RealProtoFieldRemovalFailsByName(t *testing.T) {
	source, err := os.ReadFile("../../api/proto/codeflux/v1/session.proto")
	if err != nil {
		t.Fatalf("read the real session.proto: %v", err)
	}
	current, err := ParseProtoMessageFields(source, "SessionEvent")
	if err != nil {
		t.Fatalf("ParseProtoMessageFields(SessionEvent): %v", err)
	}

	// "revision" is a real, currently-declared top-level field of
	// SessionEvent. Confirm the real file still declares it before using
	// its absence as the simulated break -- otherwise a rename in
	// session.proto would silently turn this test into a no-op.
	revisionNumber, declared := current["revision"]
	if !declared {
		t.Fatal("session.proto's SessionEvent no longer declares 'revision'; " +
			"this test's fixture assumption is stale")
	}

	var previous []FieldSurfaceEntry
	for field, number := range current {
		previous = append(previous, FieldSurfaceEntry{
			Message: "SessionEvent", Field: field,
			PreviousNumber: number, CurrentNumber: number,
		})
	}
	// Simulate the current version having dropped "revision" entirely:
	// present in the previous declaration, absent from the current one.
	for index, entry := range previous {
		if entry.Field == "revision" {
			previous[index].CurrentNumber = 0
		}
	}

	_, err = ValidateCompatibility(CompatibilityDeclaration{FieldSurface: previous})
	if err == nil {
		t.Fatal("ValidateCompatibility accepted a removed field")
	}
	var removed *RemovedFieldError
	if !errors.As(err, &removed) {
		t.Fatalf("got %T, want *RemovedFieldError: %v", err, err)
	}
	if removed.Field != "revision" || removed.Message != "SessionEvent" || removed.Number != revisionNumber {
		t.Errorf("error names %+v, want field revision, message SessionEvent, number %d",
			removed, revisionNumber)
	}
}

// TestPIPE041_PurelyAdditiveFieldChangePasses is the other half of claim
// 3's boundary: a field present in the current real message but absent
// from the previous version -- exactly what shipping a new field looks
// like -- must never be refused.
func TestPIPE041_PurelyAdditiveFieldChangePasses(t *testing.T) {
	source, err := os.ReadFile("../../api/proto/codeflux/v1/session.proto")
	if err != nil {
		t.Fatalf("read the real session.proto: %v", err)
	}
	current, err := ParseProtoMessageFields(source, "SessionEvent")
	if err != nil {
		t.Fatalf("ParseProtoMessageFields(SessionEvent): %v", err)
	}

	var entries []FieldSurfaceEntry
	for field, number := range current {
		entries = append(entries, FieldSurfaceEntry{
			Message: "SessionEvent", Field: field,
			PreviousNumber: number, CurrentNumber: number,
		})
	}
	// A field the previous version never had at all -- PreviousNumber left
	// zero -- is purely additive and must not be refused regardless of
	// what number it lands on.
	entries = append(entries, FieldSurfaceEntry{
		Message: "SessionEvent", Field: "brand_new_field",
		PreviousNumber: 0, CurrentNumber: 40,
	})

	if _, err := ValidateCompatibility(CompatibilityDeclaration{FieldSurface: entries}); err != nil {
		t.Fatalf("ValidateCompatibility refused a purely additive change: %v", err)
	}
}

// TestPIPE041_RenumberedFieldFailsAsARenumberDistinctFromARemoval proves
// the second, more dangerous half of claim 3: a field that survives by
// name but changes wire number is refused with a typed error distinct
// from RemovedFieldError, because an older peer's bytes for the old
// number would silently be misread as whatever the new number now means,
// rather than simply being dropped.
func TestPIPE041_RenumberedFieldFailsAsARenumberDistinctFromARemoval(t *testing.T) {
	entries := []FieldSurfaceEntry{
		{Message: "SessionEvent", Field: "revision", PreviousNumber: 7, CurrentNumber: 11},
	}
	_, err := ValidateCompatibility(CompatibilityDeclaration{FieldSurface: entries})
	if err == nil {
		t.Fatal("ValidateCompatibility accepted a renumbered field")
	}
	var renumbered *RenumberedFieldError
	if !errors.As(err, &renumbered) {
		t.Fatalf("got %T, want *RenumberedFieldError: %v", err, err)
	}
	if renumbered.Previous != 7 || renumbered.Current != 11 {
		t.Errorf("error carries %d -> %d, want 7 -> 11", renumbered.Previous, renumbered.Current)
	}
	var removed *RemovedFieldError
	if errors.As(err, &removed) {
		t.Fatal("a renumbered field was refused as removed instead")
	}
}

// ---------------------------------------------------------------------
// Claim 1: the new version reads the previous version's data -- the sharp
// case, "legacy reads as unknown, never as the strongest value".
// ---------------------------------------------------------------------

// TestPIPE041_LegacyRowReadsAsUnknownNeverAsStrongest is the sharp-case
// fixture the ticket asks for, grounded in this repository's own real
// production mechanism rather than an invented vocabulary: domain.
// ParseEvidenceLevel is the actual read path evidence_level column values
// go through, and domain.EvidenceLevelUnknown is what it produces for a
// row written before that column carried a meaningful value (the empty
// string). This proves the real function resolves a legacy row correctly,
// and separately proves ValidateCompatibility's own LegacyReads check
// would catch it if it did not.
func TestPIPE041_LegacyRowReadsAsUnknownNeverAsStrongest(t *testing.T) {
	strongest := domain.MustEvidenceLevel(domain.AssuranceLevelFullyEvaluated)
	unknown := domain.EvidenceLevelUnknown

	if strongest.String() == unknown.String() {
		t.Fatal("fixture assumption broke: the strongest and unknown labels coincide")
	}

	// The real read path: a row with nothing recorded for evidence_level
	// (the schema stores "" for that case -- see
	// storage.RecordPipelineStageResult's own comment) resolves through
	// domain.ParseEvidenceLevel to EvidenceLevelUnknown, never to the
	// strongest value.
	resolved := domain.ParseEvidenceLevel("")
	if resolved.IsKnown() {
		t.Fatal("domain.ParseEvidenceLevel(\"\") reads as a known level; the real production fixture broke")
	}
	if resolved.String() == strongest.String() {
		t.Fatal("a legacy evidence_level row resolved to the strongest value")
	}

	entry := LegacyReadEntry{
		Column: "evidence_level", Legacy: true,
		Resolved: resolved.String(), Unknown: unknown.String(), Strongest: strongest.String(),
	}
	if _, err := ValidateCompatibility(CompatibilityDeclaration{LegacyReads: []LegacyReadEntry{entry}}); err != nil {
		t.Fatalf("ValidateCompatibility refused a correctly-resolved legacy row: %v", err)
	}

	// PROVE DISCRIMINATION: simulate what a broken read path would have
	// produced -- a legacy row silently promoted to the strongest defined
	// value, the exact failure domain.EvidenceLevel's own doc comment
	// names as the one this pattern exists to prevent. This is a
	// deliberately wrong LegacyReadEntry value, not a change to any
	// production source, so nothing needs to be reverted.
	broken := LegacyReadEntry{
		Column: "evidence_level", Legacy: true,
		Resolved: strongest.String(), Unknown: unknown.String(), Strongest: strongest.String(),
	}
	_, err := ValidateCompatibility(CompatibilityDeclaration{LegacyReads: []LegacyReadEntry{broken}})
	if err == nil {
		t.Fatal("ValidateCompatibility accepted a legacy row resolved to the strongest value")
	}
	var misread *LegacyValueMisreadError
	if !errors.As(err, &misread) {
		t.Fatalf("got %T, want *LegacyValueMisreadError: %v", err, err)
	}
	if misread.Column != "evidence_level" || misread.Resolved != strongest.String() {
		t.Errorf("error carries %+v, want column evidence_level, resolved %q", misread, strongest.String())
	}
}

// TestPIPE041_NonLegacyRowIsUncheckedByTheLegacyRule proves LegacyReads
// only applies its rule to rows actually declared Legacy: a row that
// legitimately carries the strongest value because it earned it (Legacy:
// false) must never be refused.
func TestPIPE041_NonLegacyRowIsUncheckedByTheLegacyRule(t *testing.T) {
	strongest := domain.MustEvidenceLevel(domain.AssuranceLevelFullyEvaluated).String()
	entry := LegacyReadEntry{
		Column: "evidence_level", Legacy: false,
		Resolved: strongest, Unknown: domain.EvidenceLevelUnknown.String(), Strongest: strongest,
	}
	if _, err := ValidateCompatibility(CompatibilityDeclaration{LegacyReads: []LegacyReadEntry{entry}}); err != nil {
		t.Fatalf("ValidateCompatibility refused a non-legacy row legitimately at the strongest value: %v", err)
	}
}

// ---------------------------------------------------------------------
// Claim 2: migrations tested in both directions -- honestly, against what
// this repository actually has.
// ---------------------------------------------------------------------

// TestPIPE041_MigrationsAreForwardOnlyAndBackupRestoreIsTheActualReverseMechanism
// checks, against the real files, what this repository's TESTS list asks
// this stage to determine rather than assume: does a down-migration
// convention exist at all. It does not -- migrations/doc.go states the
// package embeds forward migrations only, and internal/storage/backup.go
// is where the actual undo mechanism (a full-database restore) lives.
// ValidateCompatibility's MigrationDirectionEvidence is asserted to
// require a caller to state both facts explicitly rather than default
// either one.
func TestPIPE041_MigrationsAreForwardOnlyAndBackupRestoreIsTheActualReverseMechanism(t *testing.T) {
	migrationsDoc, err := os.ReadFile("../../migrations/doc.go")
	if err != nil {
		t.Fatalf("read migrations/doc.go: %v", err)
	}
	if !strings.Contains(string(migrationsDoc), "forward migrations") {
		t.Fatalf("migrations/doc.go no longer states this package is forward-only; "+
			"this stage's honest claim about reverse migrations needs re-checking: %s",
			migrationsDoc)
	}

	backupSource, err := os.ReadFile("../../internal/storage/backup.go")
	if err != nil {
		t.Fatalf("read internal/storage/backup.go: %v", err)
	}
	for _, want := range []string{"func (database *Database) Backup(", "func (database *Database) Restore("} {
		if !strings.Contains(string(backupSource), want) {
			t.Errorf("internal/storage/backup.go no longer declares %q; "+
				"the reverse mechanism this stage names no longer exists as described", want)
		}
	}

	// No literal "*_down.sql" or "*.down.sql" convention exists under
	// migrations/ -- confirmed by directory listing rather than assumed.
	entries, err := os.ReadDir("../../migrations")
	if err != nil {
		t.Fatalf("read migrations/: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.Contains(name, "down") {
			t.Fatalf("migrations/%s names a down migration; this stage's forward-only "+
				"claim is stale and MigrationDirectionEvidence.Reverse must be revised", name)
		}
	}

	honest := MigrationDirectionEvidence{
		Forward: "PIPE-045a: rows written before migration 82 widened stage_number " +
			"still read correctly by name after the migration ran",
		Reverse: "no down-migration SQL exists (migrations/doc.go); Migrate's own " +
			"recovery is a full-database backup taken before the migration and " +
			"restored on failure (internal/storage/backup.go Backup/Restore)",
	}
	if _, err := ValidateCompatibility(CompatibilityDeclaration{MigrationDirection: honest}); err != nil {
		t.Fatalf("ValidateCompatibility refused an honestly-stated migration direction: %v", err)
	}
}

// TestPIPE041_UnstatedMigrationDirectionIsRefusedNotAssumed proves
// ValidateCompatibility refuses to treat silence as proof: leaving either
// direction blank is refused by name rather than defaulted to "proven".
func TestPIPE041_UnstatedMigrationDirectionIsRefusedNotAssumed(t *testing.T) {
	t.Run("forward unstated", func(t *testing.T) {
		_, err := ValidateCompatibility(CompatibilityDeclaration{
			MigrationDirection: MigrationDirectionEvidence{Reverse: "backup/restore"},
		})
		var unproven *UnprovenMigrationDirectionError
		if !errors.As(err, &unproven) || unproven.Direction != "forward" {
			t.Fatalf("got %v, want *UnprovenMigrationDirectionError{Direction: \"forward\"}", err)
		}
	})
	t.Run("reverse unstated", func(t *testing.T) {
		_, err := ValidateCompatibility(CompatibilityDeclaration{
			MigrationDirection: MigrationDirectionEvidence{Forward: "PIPE-045a"},
		})
		var unproven *UnprovenMigrationDirectionError
		if !errors.As(err, &unproven) || unproven.Direction != "reverse" {
			t.Fatalf("got %v, want *UnprovenMigrationDirectionError{Direction: \"reverse\"}", err)
		}
	})
	t.Run("both unstated and nothing else declared is not an error", func(t *testing.T) {
		// The honest state of a declaration that examines no field, no
		// legacy column, and states no migration claim at all -- the same
		// "an empty budget is an honest budget" reasoning
		// NewDependencyBudget's own doc comment gives.
		if _, err := ValidateCompatibility(CompatibilityDeclaration{}); err != nil {
			t.Fatalf("ValidateCompatibility refused an entirely empty declaration: %v", err)
		}
	})
}

// ---------------------------------------------------------------------
// ParseProtoMessageFields itself.
// ---------------------------------------------------------------------

// TestPIPE041_ParseProtoMessageFieldsHandlesOneofNesting proves the parser
// this stage's own tests depend on correctly finds the message's own
// matching closing brace rather than stopping at a nested oneof's closing
// brace -- SessionEvent's "oneof payload { ... }" block would otherwise
// truncate the parse and silently drop every field after it.
func TestPIPE041_ParseProtoMessageFieldsHandlesOneofNesting(t *testing.T) {
	source, err := os.ReadFile("../../api/proto/codeflux/v1/session.proto")
	if err != nil {
		t.Fatalf("read the real session.proto: %v", err)
	}
	fields, err := ParseProtoMessageFields(source, "SessionEvent")
	if err != nil {
		t.Fatalf("ParseProtoMessageFields(SessionEvent): %v", err)
	}
	for _, want := range []struct {
		name   string
		number int
	}{
		{"sequence", 1},
		{"revision", 7},
		{"payload_version", 10},
		// Inside the nested oneof block; only reached if brace-depth
		// tracking, not a scan-to-next-"message" heuristic, is what finds
		// the message's own end.
		{"task_projection_invalidated", 39},
	} {
		got, declared := fields[want.name]
		if !declared {
			t.Errorf("SessionEvent field %q was not parsed at all", want.name)
			continue
		}
		if got != want.number {
			t.Errorf("SessionEvent.%s parsed as field %d, want %d", want.name, got, want.number)
		}
	}
	// The message that immediately follows SessionEvent in the file must
	// NOT have leaked into this parse -- proof the closing brace found was
	// SessionEvent's own, not TaskProjectionInvalidatedEvent's.
	if _, leaked := fields["entity"]; leaked {
		t.Error("ParseProtoMessageFields(SessionEvent) leaked a field from the following message")
	}
}

func TestPIPE041_ParseProtoMessageFieldsRefusesAnUnknownMessage(t *testing.T) {
	source, err := os.ReadFile("../../api/proto/codeflux/v1/session.proto")
	if err != nil {
		t.Fatalf("read the real session.proto: %v", err)
	}
	if _, err := ParseProtoMessageFields(source, "NoSuchMessage"); err == nil {
		t.Fatal("ParseProtoMessageFields accepted a message name not present in the source")
	}
}
