package pipeline

import (
	"fmt"
	"strings"
)

// PIPE-023. The resource-and-effect declaration stage (45) names every
// resource the work acquires — every file handle, goroutine, database
// transaction, network connection, and subprocess a contract's declared
// effects commit to opening — together with the path on which each one is
// released. docs/plan.md §33's refined flow states the gate in exactly
// those terms at its own stage 9: "every resource the work acquires is
// named with the path on which it is released".
//
// A declared resource with no release path is the defect this stage exists
// to catch, so DeclareResourcesAndEffects refuses it outright rather than
// recording a warning — AGENTS.md independently requires that "every
// background goroutine has an owner, cancellation path, and test" and that
// "unbounded goroutines, queues, output buffers, retries" be avoided, and a
// resource this stage let through with no release path is exactly the
// unowned goroutine or leaked handle those rules are written against.
//
// PIPE-030 (stage 52, resource-lifetime) proves every resource this stage
// declares is actually released on every path, with no handle, goroutine,
// or memory growth under repetition. ResourceAndEffectDeclaration.
// DeclaredResources is the named accessor it is asked to consume rather
// than re-deriving the declaration from the contracts a second time.

// ResourceKind is the closed set of resource categories this stage can
// name. It is deliberately not file-handle-shaped only: AGENTS.md's
// background-goroutine and effect-discipline rules name goroutines,
// database transactions, network connections, and subprocesses as
// resources with the same lifetime obligation a file handle has, so the
// vocabulary has to be able to express all of them.
type ResourceKind string

const (
	// ResourceKindFileHandle is an open file or directory descriptor.
	ResourceKindFileHandle ResourceKind = "file-handle"
	// ResourceKindGoroutine is a background goroutine, named here rather
	// than left implicit because AGENTS.md requires every one of them to
	// have an owner and a cancellation path — a claim only meaningful if
	// the goroutine is named as a resource with a release path in the
	// first place.
	ResourceKindGoroutine ResourceKind = "goroutine"
	// ResourceKindDatabaseTransaction is an open SQLite transaction.
	ResourceKindDatabaseTransaction ResourceKind = "database-transaction"
	// ResourceKindNetworkConnection is an open socket, listener, or
	// client connection.
	ResourceKindNetworkConnection ResourceKind = "network-connection"
	// ResourceKindSubprocess is a spawned child process.
	ResourceKindSubprocess ResourceKind = "subprocess"
)

// Valid reports whether a value is one of the five declared kinds.
func (kind ResourceKind) Valid() bool {
	switch kind {
	case ResourceKindFileHandle, ResourceKindGoroutine,
		ResourceKindDatabaseTransaction, ResourceKindNetworkConnection,
		ResourceKindSubprocess:
		return true
	default:
		return false
	}
}

// DeclaredResource names one resource the work acquires and the path on
// which it is released.
type DeclaredResource struct {
	// Name identifies the resource — a variable, a field, or a short
	// description precise enough that a reader of PIPE-030's evidence
	// knows exactly what was opened.
	Name string
	// Kind is the resource category, drawn from the closed set above.
	Kind ResourceKind
	// ReleasePath names where and how this resource is released — a
	// defer statement, a context-cancellation path, a done channel, or
	// an explicit Close/Rollback call site. Empty means no release path
	// was named, which DeclareResourcesAndEffects refuses rather than
	// accepting silently.
	ReleasePath string
}

// ResourceAndEffectDeclaration is the artifact PIPE-030 (resource-lifetime)
// verifies against: every resource this run's contracts acquire, each
// named with the path on which it is released.
type ResourceAndEffectDeclaration struct {
	resources []DeclaredResource
}

// DeclaredResources returns the declaration's resources, in the order they
// were recorded.
//
// This is the named accessor PIPE-030 (resource-lifetime) is asked to
// consume rather than re-deriving the declaration from source itself — the
// same seam DependencyBudget.Entries exposes for PIPE-033's
// dependency-audit.
func (declaration ResourceAndEffectDeclaration) DeclaredResources() []DeclaredResource {
	return declaration.resources
}

// ResourceDeclaredWithoutReleasePathError is returned when a declared
// resource names no path on which it is released.
//
// A declared resource with no release path is not a lesser finding than an
// undeclared one — it is the specific defect this stage exists to catch,
// so it is a refusal rather than a warning: DeclareResourcesAndEffects
// returns no declaration at all when it fires, rather than a declaration
// that silently carries the gap.
type ResourceDeclaredWithoutReleasePathError struct {
	// Name is the resource that was refused, unmodified, so the message
	// names exactly what has to be fixed.
	Name string
}

func (err *ResourceDeclaredWithoutReleasePathError) Error() string {
	return fmt.Sprintf(
		"resource %q is declared with no path on which it is released",
		err.Name)
}

// UnrecognisedResourceKindError is returned when a declared resource names
// a kind outside the closed set ResourceKind.Valid checks.
//
// Kept distinct from ResourceDeclaredWithoutReleasePathError, the same way
// PIPE-026's UnpinnedDependencyError and UnjustifiedDependencyError stay
// apart: the two refusals name different remedies, and collapsing them
// would hide which fact is actually missing.
type UnrecognisedResourceKindError struct {
	Name string
	Kind ResourceKind
}

func (err *UnrecognisedResourceKindError) Error() string {
	return fmt.Sprintf(
		"resource %q declares kind %q, which is none of the closed set "+
			"this stage names", err.Name, err.Kind)
}

// DeclareResourcesAndEffects performs StageResourceAndEffectDeclaration
// (PIPE-023): it accepts every resource this run's contracts say the work
// acquires and refuses, by name, the first one declared with no release
// path or with a kind outside the closed set.
//
// A nil or empty resources slice is not an error: it is the honest
// declaration of a unit whose contract acquires nothing, and
// DeclareResourcesAndEffects returns it as a valid, zero-resource
// ResourceAndEffectDeclaration rather than refusing it as though the
// declaration were missing — the same distinction NewDependencyBudget
// draws for a standard-library-only program's empty budget.
func DeclareResourcesAndEffects(resources []DeclaredResource) (ResourceAndEffectDeclaration, error) {
	for _, resource := range resources {
		if strings.TrimSpace(resource.ReleasePath) == "" {
			return ResourceAndEffectDeclaration{},
				&ResourceDeclaredWithoutReleasePathError{Name: resource.Name}
		}
		if !resource.Kind.Valid() {
			return ResourceAndEffectDeclaration{},
				&UnrecognisedResourceKindError{Name: resource.Name, Kind: resource.Kind}
		}
	}
	recorded := make([]DeclaredResource, len(resources))
	copy(recorded, resources)
	return ResourceAndEffectDeclaration{resources: recorded}, nil
}
