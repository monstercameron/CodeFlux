package pipeline

import (
	"fmt"
	"sort"
	"strings"
)

// PIPE-171: the resource-bound registry, sibling to RetryBounds.
//
// WHY A SIBLING TABLE RATHER THAN WIDER KINDS. Two lanes arrived with bounds
// that RetryBounds could not represent and correctly refused to misfile: a
// durable capture ceiling (PIPE-168c) and six queued-writer bounds
// (PIPE-169a). The obvious move is to add kinds to RetryBoundKind, and it is
// wrong twice over.
//
// It is wrong on the merits: RetryBoundKind is retry-shaped by design, and its
// validation is retry-shaped with it -- AskCapPattern is required on ask caps
// and forbidden elsewhere, RuntimeTunable is legal only on the transport layer
// because retry COUNTS are gate semantics. A "RetryBoundKind" whose members
// include durable-capture-bound makes the type's own name false, and a reader
// who trusts the name reads a queue capacity as something that governs
// convergence. That is the same category error this registry already refuses
// for MinimumPromotionAttemptsBeforeExpiry, which is exempted from the retry
// scan precisely because a floor beside a table of ceilings invites the
// misreading the registry exists to prevent.
//
// It is also wrong against the tree: RetryBoundKinds is pinned at exactly six
// members by TestPIPE171V1_TheClosedKindAndUnitSetsAreClosedAndSorted, and a
// closed set that grows whenever something does not fit is not closed.
//
// WHAT IS SHARED, AND WHAT IS NOT. The UNIT vocabulary is shared: milliseconds
// mean the same thing bounding a flush interval as bounding a backoff, and two
// unit types would be one fact under two names. The KIND vocabularies are
// separate, because they answer different questions. The conformance scan is
// shared: one go/ast pass over the covered packages checks both tables in both
// directions, so a bound that is representable here and unregistered fails
// exactly as loudly as an unregistered retry bound does.

// ResourceBoundKind is the closed set of reasons a resource bound exists.
//
// None of these is a retry. Each bounds a quantity of resource -- memory held,
// records buffered, bytes stored, time waited at shutdown -- rather than a
// number of times something is attempted after failing.
type ResourceBoundKind string

const (
	// ResourceBoundQueueCapacity bounds how much work may be waiting at once:
	// a channel's depth, or a count of large items in flight. Exceeding it is
	// backpressure or a recorded drop, never unbounded growth.
	ResourceBoundQueueCapacity ResourceBoundKind = "queue-capacity"
	// ResourceBoundBatch bounds one batch: how many records it carries, or how
	// long it may accumulate before it must flush.
	ResourceBoundBatch ResourceBoundKind = "batch-bound"
	// ResourceBoundShutdown bounds what a closing subsystem will wait for, so
	// shutdown neither loses buffered work nor hangs the process forever.
	ResourceBoundShutdown ResourceBoundKind = "shutdown-bound"
	// ResourceBoundDurableCapture bounds what is written to the database: the
	// largest artifact a single row may store. It caps one pathological
	// producer's contribution to a run's durable footprint.
	ResourceBoundDurableCapture ResourceBoundKind = "durable-capture-bound"
)

// ResourceBoundKinds returns the closed set, sorted.
func ResourceBoundKinds() []ResourceBoundKind {
	return []ResourceBoundKind{
		ResourceBoundBatch, ResourceBoundDurableCapture,
		ResourceBoundQueueCapacity, ResourceBoundShutdown,
	}
}

// Valid reports whether kind is one of the four.
func (kind ResourceBoundKind) Valid() bool {
	for _, known := range ResourceBoundKinds() {
		if kind == known {
			return true
		}
	}
	return false
}

// ResourceBound is one registered resource bound, mirroring a constant that
// stays where it is -- registration, not relocation, exactly as RetryBound.
type ResourceBound struct {
	// Name is the source constant's own identifier, which is also the key the
	// scan matches on.
	Name string
	// Value is the bound, read according to Unit.
	Value int64
	Kind  ResourceBoundKind
	Unit  RetryBoundUnit
	// MirroredBy names a second place the same number is enforced, empty when
	// there is only one.
	//
	// It exists because two of these are restated as SQL CHECK constraints in
	// migrations, and a bound enforced in two places that disagree is worse
	// than a bound enforced in one: the writer accepts what the schema then
	// rejects, at the moment of the write, in a transaction somebody has
	// already committed to. Naming the mirror is what lets a reader check the
	// pair.
	MirroredBy string
	// Rationale is one sentence saying why THIS number, on the same terms
	// RetryBound uses: a rationale beginning with ARBITRARY is a bound nobody
	// has justified yet, recorded rather than dressed up.
	Rationale string
	// Source is "<path>:<const>" so a reader goes from a row to the code.
	Source string
}

// SourcePath is the file half of Source.
func (bound ResourceBound) SourcePath() string {
	path, _, _ := strings.Cut(bound.Source, ":")
	return path
}

// Justified matches RetryBound.Justified, case-insensitively, for the reason
// PIPE-171 V1 gave there: a marker that depends on the shift key lets an
// unjustified number wear a justified one's clothes.
func (bound ResourceBound) Justified() bool {
	return !strings.HasPrefix(
		strings.ToUpper(strings.TrimSpace(bound.Rationale)), "ARBITRARY")
}

// Validate reports every structural problem with one entry, as data.
//
// THE BOUNDEDNESS INVARIANT applies here in a stricter form than it does to
// retries: there is no ZeroByDesign. A retry bound may legitimately be zero --
// the codex adapter's RetryPolicy declines retry authority, and that zero
// means "none", not "no limit". A resource bound of zero means a queue that
// holds nothing, a batch that never fills, or a row that stores no bytes;
// none of those is a bound somebody chose, so zero here is always a mistake
// and the type does not offer a flag to excuse it.
func (bound ResourceBound) Validate() []string {
	var problems []string
	if strings.TrimSpace(bound.Name) == "" {
		problems = append(problems,
			"a bound with no name cannot be matched to a source constant")
	}
	if !bound.Kind.Valid() {
		problems = append(problems, fmt.Sprintf(
			"kind %q is none of the four declared resource kinds", bound.Kind))
	}
	if !bound.Unit.Valid() {
		problems = append(problems, fmt.Sprintf(
			"unit %q is none of the declared units, so Value cannot be read",
			bound.Unit))
	}
	switch {
	case bound.Value < 0:
		problems = append(problems, fmt.Sprintf(
			"value %d is negative, which is not a bound", bound.Value))
	case bound.Value == 0:
		problems = append(problems, "value 0 is a queue that holds nothing, "+
			"a batch that never fills, or a row that stores no bytes; a "+
			"resource bound has no zero-by-design case the way a retry bound "+
			"does")
	}
	if strings.TrimSpace(bound.Rationale) == "" {
		problems = append(problems, "a bound with no rationale is the state "+
			"this registry exists to end; record ARBITRARY explicitly instead")
	}
	path, constant, found := strings.Cut(bound.Source, ":")
	switch {
	case !found || strings.TrimSpace(path) == "" || strings.TrimSpace(constant) == "":
		problems = append(problems, fmt.Sprintf(
			"source %q is not <path>:<const>", bound.Source))
	case constant != bound.Name:
		problems = append(problems, fmt.Sprintf(
			"source names constant %q but the entry is named %q",
			constant, bound.Name))
	}
	return problems
}

// ValidateResourceBounds checks every entry and the table as a whole.
func ValidateResourceBounds(bounds []ResourceBound) []string {
	var problems []string
	seen := map[string]string{}
	for _, bound := range bounds {
		for _, problem := range bound.Validate() {
			problems = append(problems, bound.Name+": "+problem)
		}
		if previous, duplicate := seen[bound.Name]; duplicate {
			problems = append(problems, fmt.Sprintf(
				"%s: registered twice (%s and %s)",
				bound.Name, previous, bound.Source))
		}
		seen[bound.Name] = bound.Source
	}
	sort.Strings(problems)
	return problems
}

// ResourceBoundsOfKind groups the registry.
func ResourceBoundsOfKind(kind ResourceBoundKind) []ResourceBound {
	var matching []ResourceBound
	for _, bound := range ResourceBounds {
		if bound.Kind == kind {
			matching = append(matching, bound)
		}
	}
	return matching
}

// ResourceBoundNamed returns one bound by its constant name.
func ResourceBoundNamed(name string) (ResourceBound, bool) {
	for _, bound := range ResourceBounds {
		if bound.Name == name {
			return bound, true
		}
	}
	return ResourceBound{}, false
}

// ResourceBounds is the registry.
//
// Every entry here arrived WITH its rationale already written at the constant,
// which is worth recording: the sixteen bounds PIPE-167a audited were twelve
// arbitrary to four justified, and these seven are seven for seven. The
// difference is that these were registered as they were written rather than
// archaeologically, which is the habit the registry was built to create.
var ResourceBounds = []ResourceBound{
	{
		Name: "MaximumTurnReplyBytes", Value: 65536,
		Kind: ResourceBoundDurableCapture, Unit: RetryUnitBytes,
		MirroredBy: "the schema CHECK on agent_turn_replies.reply_redacted",
		Rationale: "Measured, not picked: the largest coding-turn reply " +
			"observed across rung 6's 310 recorded turns is 13,051 bytes and " +
			"the mean is 2,466, so 64 KiB holds the worst observed case five " +
			"times over while capping one pathological turn's contribution to " +
			"a run's database. It caps what is STORED and never what is " +
			"hashed -- the whole reply is hashed and its true length recorded, " +
			"then a prefix is stored and the row marked truncated.",
		Source: "internal/storage/turn_reply_repository.go:MaximumTurnReplyBytes",
	},
	{
		Name: "queuedWriterQueueCapacity", Value: 4096,
		Kind: ResourceBoundQueueCapacity, Unit: RetryUnitItems,
		Rationale: "Four thousand keeps the queue's own memory trivial for the " +
			"small records it carries while absorbing a burst far larger than " +
			"any single stage's output. A full queue is a real condition with " +
			"a real consequence -- dropped observational records -- rather " +
			"than unbounded growth, which is the trade AGENTS.md asks for by " +
			"name.",
		Source: "internal/storage/queued_writer.go:queuedWriterQueueCapacity",
	},
	{
		Name: "queuedWriterBatchRecords", Value: 64,
		Kind: ResourceBoundBatch, Unit: RetryUnitItems,
		Rationale: "The first of two flush triggers. Sixty-four is small " +
			"enough that one batch's transaction is short -- SQLite has one " +
			"writer, so a long batch delays every other writer -- and large " +
			"enough that a burst amortizes the per-transaction cost across " +
			"dozens of records instead of paying it each time.",
		Source: "internal/storage/queued_writer.go:queuedWriterBatchRecords",
	},
	{
		Name: "queuedWriterBatchInterval", Value: 250,
		Kind: ResourceBoundBatch, Unit: RetryUnitMilliseconds,
		Rationale: "The second flush trigger, and also THE MONITOR'S " +
			"STALENESS BOUND: runmonitor polls this database from a separate " +
			"process and can only see committed rows, so the longest a record " +
			"can sit invisible to it is one batch interval. At a third of " +
			"runmonitor's 750ms poll it is comfortably beneath the resolution " +
			"anyone reads that narration at, while still batching a burst " +
			"usefully.",
		Source: "internal/storage/queued_writer.go:queuedWriterBatchInterval",
	},
	{
		Name: "queuedWriterInFlightBlobs", Value: 8,
		Kind: ResourceBoundQueueCapacity, Unit: RetryUnitItems,
		Rationale: "Blobs are orders of magnitude larger than the " +
			"observational records sharing the queue, so bounding them by " +
			"COUNT alongside VirtualOutputMaximumBytes is what bounds the " +
			"queue's real memory: eight in flight at the 16 MiB per-blob " +
			"ceiling is 128 MiB worst case, and a caller blocking for a slot " +
			"is correct backpressure rather than a failure.",
		Source: "internal/storage/queued_writer.go:queuedWriterInFlightBlobs",
	},
	{
		Name: "queuedWriterShutdownTimeout", Value: 10000,
		Kind: ResourceBoundShutdown, Unit: RetryUnitMilliseconds,
		Rationale: "Shutdown must not lose buffered records and must not hang " +
			"a process forever on a database that has stopped accepting " +
			"writes, so the flush a closing database waits for is bounded and " +
			"a timeout is reported rather than swallowed.",
		Source: "internal/storage/queued_writer.go:queuedWriterShutdownTimeout",
	},
	{
		Name: "maximumQueuedTasks", Value: 1000,
		Kind: ResourceBoundQueueCapacity, Unit: RetryUnitItems,
		Rationale: "ARBITRARY: declared bare with no comment. It bounds the " +
			"scheduler's visible task queue, which makes it the widest " +
			"queue-capacity bound in the registry by two orders of magnitude " +
			"and the only one whose number nothing argues for. Found by the " +
			"PIPE-171 scan rather than submitted by a lane.",
		Source: "internal/coordinator/scheduler.go:maximumQueuedTasks",
	},
	{
		Name: "maximumBatchedViolations", Value: 20,
		Kind: ResourceBoundBatch, Unit: RetryUnitItems,
		Rationale: "A pathological candidate can violate a per-item rule " +
			"once per item, and a diagnostic listing four hundred of them is " +
			"less useful than one listing twenty because it will not fit in " +
			"the response the model is composing against. The count is always " +
			"stated in full even when the list is trimmed, so the model is " +
			"never told there were twenty when there were four hundred.",
		Source: "internal/coordinator/planning_batch_diagnostic.go:maximumBatchedViolations",
	},
	{
		Name: "VirtualOutputMaximumBytes", Value: 16777216,
		Kind: ResourceBoundDurableCapture, Unit: RetryUnitBytes,
		MirroredBy: "a CHECK constraint in migration 000105",
		Rationale: "Chosen against the measurement that opened the ticket: the " +
			"run report that motivated it was 7.6MB, so the ceiling has to " +
			"clear that with room, and it has to stay small enough that " +
			"queuedWriterInFlightBlobs times this number is memory a process " +
			"can hold without thinking about it -- eight at 16 MiB is 128 MiB " +
			"worst case. Restated as a migration CHECK because a bound only " +
			"the writer enforces is one the next writer can forget.",
		Source: "internal/storage/virtual_output.go:VirtualOutputMaximumBytes",
	},
}
