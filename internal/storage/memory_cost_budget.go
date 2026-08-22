// Package storage: what the memory subsystem costs, and what it gives up first
// (MEM-063, §X.4, D13, §25).
//
// MEM-011a asked for extraction as a cost line, which was right when extraction
// was three functions. The subsystem now has capture, retrieval, ranking,
// rendering, traversal, collision detection and a mint pipeline, and nothing
// stated the total. A subsystem whose price nobody can see is one nobody can
// decide to keep.
//
// THE SHED ORDER IS THE LOAD-BEARING PART. Under a breach, memory degrades
// toward its DETERMINISTIC CORE rather than toward nothing: model gates go
// first, then descents, then projections, and retrieval and rendering are never
// shed. A run with no memory is a run from before the subsystem existed, which
// is a known-good state; a run with retrieval but no rendering is one that
// spends the cost of reading and throws the answer away.
package storage

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryCostComponent names one line of the subsystem's spend.
type MemoryCostComponent string

const (
	// MemoryCostRetrieval is the pre-work gate: discovery, eligibility, the
	// durable candidate rows.
	MemoryCostRetrieval MemoryCostComponent = "retrieval"
	// MemoryCostRendering is turning admitted artifacts into prompt text.
	MemoryCostRendering MemoryCostComponent = "rendering"
	// MemoryCostDescents is mid-run descent into more explicit layers.
	MemoryCostDescents MemoryCostComponent = "descents"
	// MemoryCostModelGates is every model-backed gate.
	MemoryCostModelGates MemoryCostComponent = "model-gates"
	// MemoryCostCapture is extraction, the mint pipeline, and the quality
	// gates.
	MemoryCostCapture MemoryCostComponent = "capture"
)

// MemoryCostComponents is the declared set, in report order.
//
// Five, and the report must sum to the total: a component nobody declared is
// spend nobody can attribute, which is how a cost line becomes decoration.
func MemoryCostComponents() []MemoryCostComponent {
	return []MemoryCostComponent{
		MemoryCostRetrieval, MemoryCostRendering, MemoryCostDescents,
		MemoryCostModelGates, MemoryCostCapture,
	}
}

// MemorySubsystemBudgetFraction is the share of a run's own budget the memory
// subsystem may spend.
//
// Five percent, expressed as a fraction of the run's budget snapshot rather
// than as an absolute: an absolute cap is either generous on a large task or
// crippling on a small one, and the whole point is that memory should cost a
// small, PREDICTABLE proportion of the work it is helping with.
const MemorySubsystemBudgetFraction = 5

// MemoryCostReport is one run's memory spend, by component.
//
// Costs are token counts rather than currency here: currency needs a pricing
// revision, and the report has to be produceable for a run whose provider had
// no recorded price. The caller converts through provider_pricing_revisions
// when it has one, and reports the payback line as UNMEASURED when it does not
// -- never as zero, which would claim the subsystem paid nothing back.
type MemoryCostReport struct {
	Components map[MemoryCostComponent]domain.TokenCount
	// BudgetTokens is the run's whole allowance, from its budget snapshot.
	// Zero means the run had no recorded budget, which makes the fraction
	// unmeasurable rather than unlimited.
	BudgetTokens domain.TokenCount
}

// Total sums the declared components.
func (report MemoryCostReport) Total() domain.TokenCount {
	var total domain.TokenCount
	for _, component := range MemoryCostComponents() {
		total += report.Components[component]
	}
	return total
}

// Breached reports whether the subsystem spent more than its share.
//
// A run with no recorded budget never breaches: an unmeasurable fraction is not
// a large one, and shedding capability because the budget could not be read
// would degrade exactly the runs whose accounting is already broken.
func (report MemoryCostReport) Breached() bool {
	if report.BudgetTokens == 0 {
		return false
	}
	return int64(report.Total())*100 > int64(report.BudgetTokens)*MemorySubsystemBudgetFraction
}

// Line renders the one-line summary §25 asks for.
//
// The payback line reads UNMEASURED rather than zero when nothing has measured
// it. Zero is a claim -- "this subsystem paid nothing back" -- and it is a claim
// nobody has evidence for while the efficacy work is deferred.
func (report MemoryCostReport) Line() string {
	var parts []string
	for _, component := range MemoryCostComponents() {
		parts = append(parts, fmt.Sprintf("%s %d", component, report.Components[component]))
	}
	share := "share unmeasured"
	if report.BudgetTokens > 0 {
		share = fmt.Sprintf("%d%% of budget", int64(report.Total())*100/int64(report.BudgetTokens))
	}
	return fmt.Sprintf("memory cost: %d tokens (%s) — %s; payback unmeasured",
		report.Total(), strings.Join(parts, ", "), share)
}

// MemoryShedOrder is the fixed order capability is given up in, most
// expendable first.
//
// Model gates go first because they are the most expensive and the least
// load-bearing: every one of them has a deterministic fallback by design.
// Descents next: a descent buys depth the run may not need. Projections last of
// the sheddable three, because losing them costs compression rather than
// correctness.
func MemoryShedOrder() []MemoryCostComponent {
	return []MemoryCostComponent{MemoryCostModelGates, MemoryCostDescents}
}

// MemoryProjectionsAreSheddable names the third sheddable capability, which is
// not a cost COMPONENT of its own -- materialising a projection is capture
// spend -- but is shed third.
const MemoryProjectionsAreSheddable = true

// IsSheddable reports whether this component may be given up under a breach.
//
// RETRIEVAL AND RENDERING ARE NEVER SHED, and the reason is not that they are
// cheap. Retrieval is the subsystem: shedding it leaves a run identical to one
// from before memory existed, which is a known-good state but also a total
// loss. Rendering is worse -- shedding it means paying the whole cost of
// retrieval and then throwing the answer away, which is the only outcome
// strictly worse than not looking.
func (component MemoryCostComponent) IsSheddable() bool {
	switch component {
	case MemoryCostModelGates, MemoryCostDescents:
		return true
	case MemoryCostRetrieval, MemoryCostRendering, MemoryCostCapture:
		return false
	default:
		return false
	}
}

// ShedForBreach returns what to give up, in order, until the report is inside
// its share.
//
// Returns the components to shed rather than a new report: shedding is a
// decision about the REST of the run, and a function that pretended to recost
// the past would be describing spend that already happened.
func ShedForBreach(report MemoryCostReport) []MemoryCostComponent {
	if !report.Breached() {
		return nil
	}
	remaining := report.Total()
	allowance := domain.TokenCount(int64(report.BudgetTokens) * MemorySubsystemBudgetFraction / 100)
	var shed []MemoryCostComponent
	for _, component := range MemoryShedOrder() {
		if remaining <= allowance {
			break
		}
		shed = append(shed, component)
		remaining -= report.Components[component]
	}
	return shed
}

// RecordMemoryCostComponent adds one measured cost to a run's memory line.
type RecordMemoryCostComponent struct {
	EpisodeID domain.EpisodeID
	Component MemoryCostComponent
	Tokens    domain.TokenCount
}

// RecordMemoryCost accumulates one component's spend for one episode.
//
// Additive rather than set: a run pays retrieval several times, and a setter
// would silently keep only the last one.
func (repositories *Repositories) RecordMemoryCost(
	ctx context.Context,
	input RecordMemoryCostComponent,
) error {
	switch {
	case input.EpisodeID.IsZero():
		return errors.New("episode ID must not be empty")
	case !input.Component.isDeclared():
		return errors.New("memory cost component is not declared")
	case input.Tokens > math.MaxInt64:
		// PIPE-148a. THIS IS THE ONLY WAY A COST LINE CAN GO BACKWARDS.
		//
		// TokenCount is unsigned, so no caller can hand this function a
		// negative. What a caller CAN hand it is a value above MaxInt64,
		// which the int64 conversion below wraps to a negative -- 2^63+400
		// arrives as -9223372036854775408 -- and the accumulator is
		// `tokens = tokens + excluded.tokens`, so that subtracts.
		//
		// The column's CHECK (tokens >= 0) catches only the case where the
		// RESULT goes below zero. A run that had recorded 1,000 tokens and
		// receives a wrapped -400 lands on 600, passes the CHECK, and
		// silently under-reports its spend -- which is exactly when
		// Breached() is being asked whether a live budget breach exists.
		//
		// Every sibling boundary rejects rather than clamps
		// (providers.ValidateUsage, internal/providers/accounting.go), and
		// rejecting is right here too: a token count this large is a defect
		// in the caller, and clamping it would record a number nobody
		// measured.
		return fmt.Errorf(
			"memory cost tokens %d exceeds the %d the ledger can represent; "+
				"a count this large is a caller defect, and converting it would "+
				"subtract from recorded spend",
			uint64(input.Tokens), int64(math.MaxInt64),
		)
	}
	_, micros := repositories.timestamp()
	_, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_cost_components
		 (episode_id, component, tokens, updated_at_unix_micros)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(episode_id, component)
		 DO UPDATE SET tokens = tokens + excluded.tokens,
		               updated_at_unix_micros = excluded.updated_at_unix_micros`,
		input.EpisodeID, string(input.Component), int64(input.Tokens), micros,
	)
	return classify("record memory cost", err)
}

func (component MemoryCostComponent) isDeclared() bool {
	for _, declared := range MemoryCostComponents() {
		if component == declared {
			return true
		}
	}
	return false
}

// GetMemoryCostReport reads one episode's memory spend.
//
// Every declared component appears in the map, at zero when nothing recorded
// it, so the report's own arithmetic is checkable: a component missing from the
// map and a component that cost nothing would otherwise be the same reading.
func (repositories *Repositories) GetMemoryCostReport(
	ctx context.Context,
	episodeID domain.EpisodeID,
	budgetTokens domain.TokenCount,
) (MemoryCostReport, error) {
	if episodeID.IsZero() {
		return MemoryCostReport{}, errors.New("episode ID must not be empty")
	}
	report := MemoryCostReport{
		Components:   map[MemoryCostComponent]domain.TokenCount{},
		BudgetTokens: budgetTokens,
	}
	for _, component := range MemoryCostComponents() {
		report.Components[component] = 0
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT component, tokens FROM memory_cost_components WHERE episode_id = ?`,
		episodeID,
	)
	if err != nil {
		return MemoryCostReport{}, classify("read memory cost report", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			component string
			tokens    int64
		)
		if err := rows.Scan(&component, &tokens); err != nil {
			return MemoryCostReport{}, classify("scan memory cost component", err)
		}
		report.Components[MemoryCostComponent(component)] = domain.TokenCount(tokens)
	}
	return report, classify("read memory cost report", rows.Err())
}
