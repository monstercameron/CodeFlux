package providers

import (
	"errors"
	"testing"
)

// TestR36SPINE011_StructuredPlanningInputDerivesToolsFalse proves the
// derivation a structured planning call actually goes through: no approved
// tools in, ToolsApproved=false out, with no tool name carried at all.
func TestR36SPINE011_StructuredPlanningInputDerivesToolsFalse(t *testing.T) {
	for name, tools := range map[string][]ToolDeclaration{
		"nil":   nil,
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			capabilities := InvocationCapabilitiesFromApprovedTools(tools)
			if capabilities.ToolsApproved {
				t.Fatalf("structured planning input derived ToolsApproved=true, want false")
			}
			if len(capabilities.ApprovedToolNames) != 0 {
				t.Fatalf("structured planning input derived tool names %v, want none", capabilities.ApprovedToolNames)
			}
			if err := capabilities.Validate(); err != nil {
				t.Fatalf("derived capabilities failed validation: %v", err)
			}
		})
	}
}

// TestR36SPINE011_ToolBearingInputDerivesExactSortedDeduplicatedSet proves
// the mirror derivation: the exact approved tool set an ordinary turn
// actually had, sorted and deduplicated, never the adapter's general
// capability standing in for it.
func TestR36SPINE011_ToolBearingInputDerivesExactSortedDeduplicatedSet(t *testing.T) {
	capabilities := InvocationCapabilitiesFromApprovedTools([]ToolDeclaration{
		{Name: "search-text"}, {Name: "read-file"}, {Name: "read-file"}, {Name: "patch"},
	})
	if !capabilities.ToolsApproved {
		t.Fatalf("tool-bearing input derived ToolsApproved=false, want true")
	}
	want := []string{"patch", "read-file", "search-text"}
	if len(capabilities.ApprovedToolNames) != len(want) {
		t.Fatalf("approved tool names = %v, want %v", capabilities.ApprovedToolNames, want)
	}
	for index, name := range want {
		if capabilities.ApprovedToolNames[index] != name {
			t.Fatalf("approved tool names = %v, want sorted deduplicated %v", capabilities.ApprovedToolNames, want)
		}
	}
	if err := capabilities.Validate(); err != nil {
		t.Fatalf("derived capabilities failed validation: %v", err)
	}
}

// TestR36SPINE011_ValidateRefusesACapabilityNotActuallyHeld is the direct
// unit-level proof of the ticket's own Verify condition: a capability the
// invocation did not actually have is never accepted as present, in either
// direction -- tools claimed approved with nothing named, and tools claimed
// unapproved while still naming one.
func TestR36SPINE011_ValidateRefusesACapabilityNotActuallyHeld(t *testing.T) {
	cases := map[string]InvocationCapabilities{
		"approved with nothing named": {ToolsApproved: true},
		"unapproved but names a tool": {ApprovedToolNames: []string{"read-file"}},
		"duplicate approved name":     {ToolsApproved: true, ApprovedToolNames: []string{"patch", "patch"}},
		"blank approved name":         {ToolsApproved: true, ApprovedToolNames: []string{"  "}},
	}
	for name, capabilities := range cases {
		t.Run(name, func(t *testing.T) {
			err := capabilities.Validate()
			if !errors.Is(err, ErrInvalidInvocationCapabilities) {
				t.Fatalf("Validate() error = %v, want ErrInvalidInvocationCapabilities", err)
			}
		})
	}
}

// TestR36SPINE011_ValidateAcceptsGenuineCapabilityShapes is the positive
// contrast: the two shapes an actual invocation legitimately has.
func TestR36SPINE011_ValidateAcceptsGenuineCapabilityShapes(t *testing.T) {
	cases := map[string]InvocationCapabilities{
		"no tools":      {},
		"one tool":      {ToolsApproved: true, ApprovedToolNames: []string{"read-file"}},
		"several tools": {ToolsApproved: true, ApprovedToolNames: []string{"read-file", "patch", "build"}},
	}
	for name, capabilities := range cases {
		t.Run(name, func(t *testing.T) {
			if err := capabilities.Validate(); err != nil {
				t.Fatalf("Validate() = %v, want nil for a genuine capability shape", err)
			}
		})
	}
}
