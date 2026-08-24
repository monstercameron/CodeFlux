package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestDecodeAuthoredDataModelBuildsAValidatableDeclaration(t *testing.T) {
	payload := `{"types":[{"name":"wordCount","kind":"struct",` +
		`"invariants":["count is at least 1 for every aggregated word"],` +
		`"unrepresentable_states":["a fractional count, because count is int"]}]}`
	declaration, err := decodeAuthoredDataModel(payload, []string{"wordCount"})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := pipeline.ValidateDataModel(declaration); err != nil {
		t.Fatalf("the decoded declaration must validate: %v", err)
	}
	if len(declaration.Types) != 1 || declaration.Types[0].Kind != "struct" {
		t.Fatalf("declaration mis-built: %+v", declaration)
	}
}

func TestDecodeAuthoredDataModelRefusesMissingCoverage(t *testing.T) {
	payload := `{"types":[{"name":"wordCount","kind":"struct",` +
		`"invariants":[],"unrepresentable_states":[]}]}`
	_, err := decodeAuthoredDataModel(payload, []string{"wordCount", "tally"})
	if err == nil || !strings.Contains(err.Error(), `"tally"`) {
		t.Fatalf("a scanned type the model skipped must refuse; got %v", err)
	}
}
