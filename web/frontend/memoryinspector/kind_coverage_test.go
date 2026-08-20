package memoryinspector

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	frontendi18n "codeflux.dev/codeflux/web/frontend/i18n"
)

// MEM-051. The interface half of the exhaustiveness spine.
//
// Both switches here fall back rather than fail, so a kind added to the schema
// and forgotten in the browser renders as "Unknown" in the filter and takes the
// default tone in the list. Nothing else catches that: the artifact stores, the
// API returns it, and only a person looking at the screen would notice.

// TestEveryDeclaredKindHasAName.
func TestEveryDeclaredKindHasAName(t *testing.T) {
	translator := frontendi18n.EnglishRegistry().Resolve()
	for _, kind := range domain.AllMemoryArtifactKinds() {
		message := kindMessageID(kind)
		if message == frontendi18n.MsgCommonUnknown {
			t.Errorf("%q renders as Unknown in the filter", kind)
			continue
		}
		text, err := translator.Text(message)
		if err != nil {
			t.Errorf("%q names a message the catalog does not carry: %v", kind, err)
			continue
		}
		if text == "" {
			t.Errorf("%q has a message id with no english text", kind)
		}
	}
}

// TestTheFilterOffersEveryDeclaredKind.
//
// The picker is built from domain's list rather than a copy, so this asserts
// the wiring rather than the contents -- but a copy is exactly what was here
// before MEM-051, and it had gone stale by three kinds within one migration.
func TestTheFilterOffersEveryDeclaredKind(t *testing.T) {
	if len(allMemoryArtifactKinds) != len(domain.AllMemoryArtifactKinds()) {
		t.Fatalf("the picker offers %d kinds and %d are declared",
			len(allMemoryArtifactKinds), len(domain.AllMemoryArtifactKinds()))
	}
	offered := map[domain.MemoryArtifactKind]bool{}
	for _, kind := range allMemoryArtifactKinds {
		offered[kind] = true
	}
	for _, kind := range domain.AllMemoryArtifactKinds() {
		if !offered[kind] {
			t.Errorf("%q is storable and cannot be filtered for", kind)
		}
	}
}

// TestEveryDeclaredKindHasACorrectionRuleOrARefusal.
//
// A kind that reaches CorrectableFieldName's default arm gets the generic
// unsupported-kind error, which is the right answer only when it was DECIDED.
// Routing evidence is decided: every field is a measurement, and a measurement
// a person can retype is not one. This pins that the other kinds were decided
// too, rather than reaching the default by omission.
func TestEveryDeclaredKindHasACorrectionRuleOrARefusal(t *testing.T) {
	uncorrectable := map[domain.MemoryArtifactKind]bool{
		domain.MemoryArtifactKindRoutingEvidence: true,
	}
	for _, kind := range domain.AllMemoryArtifactKinds() {
		field, err := CorrectableFieldName(kind)
		switch {
		case uncorrectable[kind]:
			if err == nil {
				t.Errorf("%q offers a correctable field, but every field it has is an observation", kind)
			}
		case err != nil:
			t.Errorf("%q has no correctable field: %v", kind, err)
		case field == "":
			t.Errorf("%q named an empty correctable field", kind)
		}
	}
}
