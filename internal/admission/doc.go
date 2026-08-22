// Package admission implements two composable seams onto a provider request
// admission point: PIPE-069's dynamic-ceiling governor, and PIPE-070's
// pre-admission budget and forecast gate.
//
// Neither type in this package depends on internal/providers,
// internal/storage, or internal/domain. internal/providers.AdmissionController
// is deliberately free of pricing, budget, and storage concerns (see its own
// doc comment), and the coordinator-level budget ledger
// (internal/coordinator/provider_budget_execution.go) is deliberately free of
// the admission point's in-process concurrency machinery. This package sits
// between them: it defines the minimal interfaces it needs
// (NarrowingCeiling, Acquirer) rather than importing either package, so it
// composes with whichever concrete admission point a caller already has —
// internal/providers.AdmissionController satisfies both today — without
// creating a dependency edge in either direction.
//
// # PIPE-069: the concurrency ceiling narrows and stays narrowed
//
// BackpressureGovernor wraps a NarrowingCeiling (Ceiling() int; Narrow(int))
// and gives "narrow the ceiling for the remainder of the run under sustained
// rate limiting, instead of retrying at full width into a limit" one call:
// OnSustainedBackpressure. It never widens the ceiling itself — recovery is
// explicit, meaning the only way capacity returns to its configured maximum
// is a new admission point for a new run, not an automatic timer or a
// success streak counted mid-run. See governor.go.
//
// # PIPE-070: budget and forecast are enforced before admission, atomically
//
// BudgetGate and ForecastGate each hold one atomically-guarded running total
// against one cap, so that N concurrent callers evaluating "am I under
// budget" cannot each get "yes" while collectively spending past the cap —
// the reservation itself is the check, not a read followed by a later write.
// BudgetGate enforces the hard, already-approved cost bound (what the
// coordinator's ExecuteBudgetedProviderRequest.ApprovedUsagePerAttempt
// documents as "a hard usage bound, not the forecast"); ForecastGate
// separately enforces a softer, look-ahead projection against its own cap,
// using its own running total, so a forecast breach and a hard-budget breach
// are two different events a caller can tell apart. See budget_gate.go and
// forecast_gate.go.
//
// Point composes a NarrowingCeiling-aware Acquirer with an optional
// BudgetGate and ForecastGate into the one call a real admission point makes
// before provider I/O: Admit reserves forecast, then hard budget, then a
// concurrency slot, in that order, unwinding everything already reserved the
// moment any step refuses — so a refusal never leaves a partial reservation
// behind and never happens after I/O has already started. See point.go.
package admission
