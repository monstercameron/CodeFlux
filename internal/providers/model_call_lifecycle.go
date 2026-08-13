package providers

import "context"

// ModelCallLifecycle is the durable boundary used by real model adapters.
// BeginLogicalRequest must succeed before external I/O. Physical attempts are
// then reported through AttemptRecorder, and CompleteLogicalRequest settles the
// one logical request exactly once. A deterministic replay invokes none of it.
type ModelCallLifecycle interface {
	AttemptRecorder
	BeginLogicalRequest(context.Context, RequestIdentity, TokenPrice) error
	CompleteLogicalRequest(context.Context, ModelCallCompletion) error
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
