package providers

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// ModelCallLifecycle is the durable boundary used by real model adapters.
// BeginLogicalRequest must succeed before external I/O. Physical attempts are
// then reported through AttemptRecorder, and CompleteLogicalRequest settles the
// one logical request exactly once. A deterministic replay invokes none of it.
type ModelCallLifecycle interface {
	AttemptRecorder
	BeginLogicalRequest(context.Context, RequestIdentity, TokenPrice) error
	CompleteLogicalRequest(context.Context, ModelCallCompletion) error
}

// InvocationCapabilities is what ONE specific invocation actually had, as
// distinct from what the adapter or model is generally capable of
// (R36-SPINE-011). A structured planning call that received no tools must
// set ToolsApproved=false even though the same adapter carries tools on an
// ordinary turn; a tool-bearing call must name the exact set it was actually
// approved to use.
type InvocationCapabilities struct {
	ToolsApproved     bool
	ApprovedToolNames []string
}

// ErrInvalidInvocationCapabilities means a caller tried to claim a capability
// the invocation could not actually have had, or omitted the tool names for
// one it claimed to have.
var ErrInvalidInvocationCapabilities = errors.New("invalid provider invocation capabilities")

// Validate refuses the two shapes of "a capability the invocation did not
// actually have recorded as present": ToolsApproved=false carrying a tool
// name, and ToolsApproved=true carrying none.
func (capabilities InvocationCapabilities) Validate() error {
	if !capabilities.ToolsApproved {
		if len(capabilities.ApprovedToolNames) != 0 {
			return fmt.Errorf("%w: tools not approved but %d tool name(s) present",
				ErrInvalidInvocationCapabilities, len(capabilities.ApprovedToolNames))
		}
		return nil
	}
	if len(capabilities.ApprovedToolNames) == 0 {
		return fmt.Errorf("%w: tools approved but no tool named", ErrInvalidInvocationCapabilities)
	}
	seen := make(map[string]struct{}, len(capabilities.ApprovedToolNames))
	for _, name := range capabilities.ApprovedToolNames {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || trimmed != name {
			return fmt.Errorf("%w: approved tool name must be non-empty and trimmed", ErrInvalidInvocationCapabilities)
		}
		if _, duplicate := seen[trimmed]; duplicate {
			return fmt.Errorf("%w: approved tool set names %q twice", ErrInvalidInvocationCapabilities, trimmed)
		}
		seen[trimmed] = struct{}{}
	}
	return nil
}

// InvocationCapabilitiesFromApprovedTools derives what one invocation
// actually had from the exact tool declarations it was given, rather than
// from the adapter's general capability: an empty ApprovedTools list -- the
// shape a structured planning call has -- records ToolsApproved=false, and a
// non-empty one records the exact sorted, deduplicated name set.
func InvocationCapabilitiesFromApprovedTools(tools []ToolDeclaration) InvocationCapabilities {
	if len(tools) == 0 {
		return InvocationCapabilities{}
	}
	seen := make(map[string]struct{}, len(tools))
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		name := strings.TrimSpace(tool.Name)
		if name == "" {
			continue
		}
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	if len(names) == 0 {
		return InvocationCapabilities{}
	}
	sort.Strings(names)
	return InvocationCapabilities{ToolsApproved: true, ApprovedToolNames: names}
}

// InvocationCapabilityRecorder is an optional extension of ModelCallLifecycle.
// A model adapter that knows what one invocation actually had -- tools
// approved or not, and the exact set when they were -- reports it here,
// separately from BeginLogicalRequest's identity and price, so recording the
// fact never changes ModelCallLifecycle's existing contract or its other
// implementers. A lifecycle that does not implement this interface simply
// never receives the call; nothing about the durable logical request
// requires it.
type InvocationCapabilityRecorder interface {
	RecordInvocationCapabilities(context.Context, domain.ModelRequestID, InvocationCapabilities) error
}

// ModelCallCompletion is the terminal attributable result of one logical
// model request. Evidence is already redacted by the adapter boundary.
type ModelCallCompletion struct {
	Identity         RequestIdentity
	Usage            Usage
	Cost             ExactAmount
	EvidenceRedacted string
	Err              error
}

type modelCallLifecycleContextKey struct{}

// WithModelCallLifecycle binds durable accounting to provider work beneath ctx.
func WithModelCallLifecycle(ctx context.Context, lifecycle ModelCallLifecycle) context.Context {
	if lifecycle == nil {
		return ctx
	}
	return context.WithValue(ctx, modelCallLifecycleContextKey{}, lifecycle)
}

// ModelCallLifecycleFromContext returns the accounting boundary, when present.
func ModelCallLifecycleFromContext(ctx context.Context) ModelCallLifecycle {
	if ctx == nil {
		return nil
	}
	lifecycle, _ := ctx.Value(modelCallLifecycleContextKey{}).(ModelCallLifecycle)
	return lifecycle
}

// ContextAttemptRecorder forwards retries to the lifecycle in the request
// context. With no lifecycle it is intentionally a no-op for adapter tests.
type ContextAttemptRecorder struct{}

func (ContextAttemptRecorder) PrepareProviderAttempt(ctx context.Context, attempt PhysicalAttempt) error {
	if lifecycle := ModelCallLifecycleFromContext(ctx); lifecycle != nil {
		return lifecycle.PrepareProviderAttempt(ctx, attempt)
	}
	return nil
}

func (ContextAttemptRecorder) CompleteProviderAttempt(ctx context.Context, record AttemptRecord) error {
	if lifecycle := ModelCallLifecycleFromContext(ctx); lifecycle != nil {
		return lifecycle.CompleteProviderAttempt(ctx, record)
	}
	return nil
}
