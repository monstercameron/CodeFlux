// Package storage: the hypothesis promotion ladder (MEM-056, §4.5, §4.4).
//
// A hypothesis is inert by construction: navigation domain, evidence strength
// none, never injected. It leaves that state by one of four routes, or it
// expires. Routes ① and ② are MECHANICAL -- they need no control arm and no
// model judgement -- which is why they ship first.
//
// PROPOSE-AND-EXECUTE, NEVER PROPOSE-AND-JUDGE. Do not ask a model whether a
// failure has a reproducible input and a stable oracle: ask it to write the
// test, then RUN the test. The distinction is the whole safety argument. A
// model asked to judge answers from what the failure looks like; a test that
// runs answers from what the program does, and only the second can be wrong in
// a way anybody notices.
package storage

import (
	"context"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryPromotionRoute names how a hypothesis might stop being inert.
type MemoryPromotionRoute string

const (
	// PromotionByMechanising is route ①: the observation becomes a checkable
	// predicate, runs in warn mode, and its false-positive rate is measured.
	// Mechanical, no control arm.
	PromotionByMechanising MemoryPromotionRoute = "mechanise"
	// PromotionByReproducing is route ②: propose a test, run it, and require
	// FAIL at the old revision and PASS at the new. Mechanical, no control arm.
	PromotionByReproducing MemoryPromotionRoute = "reproduce"
	// PromotionByCorroborating is route ③: the same normalised statement
	// across k episodes with DISJOINT exposure families. Needs enough episodes
	// to have disjoint families.
	PromotionByCorroborating MemoryPromotionRoute = "corroborate"
	// PromotionByExperiment is route ④: surviving a clean/exposed experiment.
	// Needs the clean-room machinery.
	PromotionByExperiment MemoryPromotionRoute = "experiment"
)

// IsValid reports whether the route is declared.
func (route MemoryPromotionRoute) IsValid() bool {
	switch route {
	case PromotionByMechanising, PromotionByReproducing,
		PromotionByCorroborating, PromotionByExperiment:
		return true
	default:
		return false
	}
}

// IsMechanical reports whether this route can decide without a control arm.
//
// The two mechanical routes are the ones that ask the WORLD rather than a
// population: a predicate either fires falsely or it does not, and a test
// either fails at the old revision and passes at the new or it does not.
func (route MemoryPromotionRoute) IsMechanical() bool {
	return route == PromotionByMechanising || route == PromotionByReproducing
}

// MemoryPromotionOutcome is what one attempt concluded.
type MemoryPromotionOutcome string

const (
	// PromotionPromoted: the hypothesis earned a successor.
	PromotionPromoted MemoryPromotionOutcome = "promoted"
	// PromotionRefused: the route ran and the hypothesis failed it. A
	// falsification, not an absence.
	PromotionRefused MemoryPromotionOutcome = "refused"
	// PromotionInconclusive: the route ran and could not decide.
	PromotionInconclusive MemoryPromotionOutcome = "inconclusive"
	// PromotionNotApplicable: this route cannot apply to this hypothesis --
	// there is nothing to mechanise, or no revision pair to reproduce against.
	//
	// Distinct from refused on purpose: four not-applicable attempts mean the
	// hypothesis was never the kind of thing any route could promote, while
	// four refusals mean it was tried and failed. Expiry reads the same, and
	// the diagnosis does not.
	PromotionNotApplicable MemoryPromotionOutcome = "not-applicable"
)

// IsValid reports whether the outcome is declared.
func (outcome MemoryPromotionOutcome) IsValid() bool {
	switch outcome {
	case PromotionPromoted, PromotionRefused, PromotionInconclusive, PromotionNotApplicable:
		return true
	default:
		return false
	}
}

// ReproductionEvidence is what route ② requires, and it is the RESULT of
// running a test rather than a claim about one.
//
// Both fields must be observed. A test that passes at the new revision and was
// never run at the old one demonstrates nothing: it may have passed there too,
// in which case it reproduces nothing and the hypothesis is unsupported.
type ReproductionEvidence struct {
	// FailedAtOldRevision is the demonstration that there was a defect.
	FailedAtOldRevision bool
	// PassedAtNewRevision is the demonstration that it is gone.
	PassedAtNewRevision bool
	// RepeatsAgree is the third requirement §4.5 names: a test that disagrees
	// with itself is a flake, and a flake promoted to a regression case makes
	// every later run pay for noise.
	RepeatsAgree bool
	// ReproducibleInput and Oracle are what the regression case will carry.
	ReproducibleInput string
	Oracle            string
	ExpectedOutcome   string
}

// Reproduces reports whether the evidence actually demonstrates a reproduction.
func (evidence ReproductionEvidence) Reproduces() bool {
	return evidence.FailedAtOldRevision && evidence.PassedAtNewRevision && evidence.RepeatsAgree &&
		strings.TrimSpace(evidence.ReproducibleInput) != "" &&
		strings.TrimSpace(evidence.Oracle) != "" &&
		strings.TrimSpace(evidence.ExpectedOutcome) != ""
}

// RecordMemoryPromotionAttempt declares one attempt on the ladder.
type RecordMemoryPromotionAttempt struct {
	ArtifactID             domain.MemoryArtifactID
	Route                  MemoryPromotionRoute
	Outcome                MemoryPromotionOutcome
	ReasonRedacted         string
	PromotedToArtifactID   *domain.MemoryArtifactID
	ExposureCountAtAttempt int
	IdempotencyKey         string
}

// RecordMemoryPromotionAttempt writes what was tried.
//
// Recorded whatever the outcome, including not-applicable. An attempt nobody
// recorded is indistinguishable from a ladder nobody ran, and those are
// opposite findings.
func (repositories *Repositories) RecordMemoryPromotionAttempt(
	ctx context.Context,
	input RecordMemoryPromotionAttempt,
) error {
	switch {
	case input.ArtifactID.IsZero():
		return errors.New("memory artifact ID must not be empty")
	case !input.Route.IsValid():
		return errors.New("memory promotion route is not declared")
	case !input.Outcome.IsValid():
		return errors.New("memory promotion outcome is not declared")
	case strings.TrimSpace(input.ReasonRedacted) == "":
		return errors.New("a promotion attempt must record why it concluded what it did")
	case strings.TrimSpace(input.IdempotencyKey) == "":
		return errors.New("a promotion attempt must carry an idempotency key")
	case input.ExposureCountAtAttempt < 0:
		return errors.New("exposure count must not be negative")
	case (input.Outcome == PromotionPromoted) != (input.PromotedToArtifactID != nil):
		return errors.New("only a promoted attempt names the artifact it produced")
	}
	_, micros := repositories.timestamp()
	var successor any
	if input.PromotedToArtifactID != nil {
		successor = *input.PromotedToArtifactID
	}
	_, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_hypothesis_promotion_attempts
		 (artifact_id, route, attempted_at_unix_micros, outcome, reason_redacted,
		  promoted_to_artifact_id, exposure_count_at_attempt, idempotency_key)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(artifact_id, idempotency_key) DO NOTHING`,
		input.ArtifactID, string(input.Route), micros, string(input.Outcome),
		input.ReasonRedacted, successor, input.ExposureCountAtAttempt, input.IdempotencyKey,
	)
	return classify("record memory promotion attempt", err)
}

// MemoryPromotionAttempt is one recorded attempt.
type MemoryPromotionAttempt struct {
	Route                  MemoryPromotionRoute
	Outcome                MemoryPromotionOutcome
	ReasonRedacted         string
	PromotedToArtifactID   *domain.MemoryArtifactID
	ExposureCountAtAttempt int
}

// ListMemoryPromotionAttempts reads what the ladder tried for one hypothesis,
// oldest first.
func (repositories *Repositories) ListMemoryPromotionAttempts(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) ([]MemoryPromotionAttempt, error) {
	if artifactID.IsZero() {
		return nil, errors.New("memory artifact ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT route, outcome, reason_redacted, promoted_to_artifact_id, exposure_count_at_attempt
		 FROM memory_hypothesis_promotion_attempts
		 WHERE artifact_id = ?
		 ORDER BY attempted_at_unix_micros, idempotency_key`,
		artifactID,
	)
	if err != nil {
		return nil, classify("list memory promotion attempts", err)
	}
	defer rows.Close()
	var attempts []MemoryPromotionAttempt
	for rows.Next() {
		var (
			attempt   MemoryPromotionAttempt
			successor *string
		)
		if err := rows.Scan(&attempt.Route, &attempt.Outcome, &attempt.ReasonRedacted,
			&successor, &attempt.ExposureCountAtAttempt); err != nil {
			return nil, classify("scan memory promotion attempt", err)
		}
		if successor != nil {
			parsed, parseErr := domain.ParseMemoryArtifactID(*successor)
			if parseErr != nil {
				return nil, classify("scan memory promotion successor", parseErr)
			}
			attempt.PromotedToArtifactID = &parsed
		}
		attempts = append(attempts, attempt)
	}
	return attempts, classify("list memory promotion attempts", rows.Err())
}

// MemoryHypothesisExpiryVerdict is why a hypothesis may or may not be retired.
type MemoryHypothesisExpiryVerdict struct {
	Expired bool
	// LadderRan distinguishes the two readings expiry has. False means nothing
	// ever tried, which is a bug in the ladder rather than a fact about the
	// hypothesis, and retiring on it would blame the memory for the machinery.
	LadderRan bool
	Reason    string
}

// MinimumPromotionAttemptsBeforeExpiry is how many routes must have been tried.
//
// Four: every declared route. A hypothesis is not expired because the two
// mechanical routes did not apply -- corroboration and experiment may still
// promote it later, and retiring early would discard exactly the observations
// that need time to recur.
const MinimumPromotionAttemptsBeforeExpiry = 4

// JudgeHypothesisExpiry reads the attempt log and says whether the hypothesis
// has had its chance.
//
// The verdict distinguishes "expired after four honest attempts" from "nobody
// ran the ladder", which is the reason the attempt table exists at all.
func (repositories *Repositories) JudgeHypothesisExpiry(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) (MemoryHypothesisExpiryVerdict, error) {
	attempts, err := repositories.ListMemoryPromotionAttempts(ctx, artifactID)
	if err != nil {
		return MemoryHypothesisExpiryVerdict{}, err
	}
	if len(attempts) == 0 {
		return MemoryHypothesisExpiryVerdict{
			Reason: "no route has ever been attempted, so nothing has been learned about this hypothesis",
		}, nil
	}
	routes := map[MemoryPromotionRoute]bool{}
	for _, attempt := range attempts {
		if attempt.Outcome == PromotionPromoted {
			return MemoryHypothesisExpiryVerdict{
				LadderRan: true,
				Reason:    "this hypothesis was promoted by the " + string(attempt.Route) + " route",
			}, nil
		}
		routes[attempt.Route] = true
	}
	if len(routes) < MinimumPromotionAttemptsBeforeExpiry {
		return MemoryHypothesisExpiryVerdict{
			LadderRan: true,
			Reason:    "not every route has been attempted, and the untried ones may still promote it",
		}, nil
	}
	return MemoryHypothesisExpiryVerdict{
		Expired: true, LadderRan: true,
		Reason: "every declared route was attempted and none promoted it",
	}, nil
}

// PromoteHypothesisByReproduction is route ②, end to end.
//
// It takes the RESULT of a test that ran, not a proposal to run one, and mints
// an accepted-regression-case carrying the input, the oracle and the expected
// outcome. The hypothesis itself is left alone: §31 makes a successor a NEW
// identity with no inherited confidence, and rewriting the hypothesis in place
// would give a claim nobody corroborated the maturity its successor earned.
func (repositories *Repositories) PromoteHypothesisByReproduction(
	ctx context.Context,
	episode Episode,
	hypothesisID domain.MemoryArtifactID,
	evidence ReproductionEvidence,
	classification domain.RegressionClassification,
	demonstratedFailure domain.EvidenceID,
	binding domain.RevisionBinding,
) (MintMemoryOutcome, error) {
	if hypothesisID.IsZero() {
		return MintMemoryOutcome{}, errors.New("hypothesis artifact ID must not be empty")
	}
	exposures, err := repositories.countHypothesisExposures(ctx, hypothesisID)
	if err != nil {
		return MintMemoryOutcome{}, err
	}
	record := func(outcome MemoryPromotionOutcome, reason string, successor *domain.MemoryArtifactID) error {
		return repositories.RecordMemoryPromotionAttempt(ctx, RecordMemoryPromotionAttempt{
			ArtifactID: hypothesisID, Route: PromotionByReproducing, Outcome: outcome,
			ReasonRedacted: reason, PromotedToArtifactID: successor,
			ExposureCountAtAttempt: exposures,
			IdempotencyKey:         "reproduce:" + episode.ID.String(),
		})
	}
	if !evidence.Reproduces() {
		// REFUSED, not not-applicable: the route ran and the evidence did not
		// demonstrate a reproduction. A test that passes at the new revision
		// and was never run at the old one may have passed there too.
		if err := record(PromotionRefused,
			"the test did not both fail at the old revision and pass at the new, or repeats disagreed", nil); err != nil {
			return MintMemoryOutcome{}, err
		}
		return MintMemoryOutcome{Refused: true}, nil
	}
	content, err := domain.NewAcceptedRegressionCaseMemoryContent(domain.AcceptedRegressionCaseContent{
		Repository: episode.RepositoryID, Classification: classification,
		ReproducibleInput: evidence.ReproducibleInput, Oracle: evidence.Oracle,
		// The evidence row for the run that FAILED. §31 requires a regression
		// case to name the demonstration rather than assert one, and this is
		// the field that makes the claim checkable by somebody else later.
		DemonstratedFailure: demonstratedFailure,
		ExpectedOutcome:     evidence.ExpectedOutcome, Binding: binding,
	})
	if err != nil {
		if recordErr := record(PromotionNotApplicable,
			"the observation does not carry the fields a regression case requires", nil); recordErr != nil {
			return MintMemoryOutcome{}, recordErr
		}
		return MintMemoryOutcome{Refused: true}, nil
	}
	minted, err := repositories.MintMemoryCandidateThroughPipeline(ctx, MintMemoryCandidate{
		Episode: episode, Content: content,
		DeterministicSeed: "promote-reproduce:" + hypothesisID.String(),
	})
	if err != nil {
		return MintMemoryOutcome{}, err
	}
	if minted.Refused {
		if err := record(PromotionRefused,
			"the mint pipeline refused the successor at the "+string(minted.Gate)+" gate", nil); err != nil {
			return MintMemoryOutcome{}, err
		}
		return minted, nil
	}
	successor := minted.Upsert.ArtifactID
	// The successor derives from the hypothesis: the claim is the same one,
	// now carrying the demonstration it lacked.
	if err := repositories.RecordMemoryArtifactDerivedFrom(ctx, successor, hypothesisID); err != nil {
		return MintMemoryOutcome{}, err
	}
	if err := record(PromotionPromoted,
		"a test failed at the old revision, passed at the new, and agreed on repeat", &successor); err != nil {
		return MintMemoryOutcome{}, err
	}
	return minted, nil
}

// countHypothesisExposures reads how many episodes had seen the hypothesis when
// the ladder ran, which is what makes an expiry auditable afterwards.
func (repositories *Repositories) countHypothesisExposures(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) (int, error) {
	var count int
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM memory_artifact_supporting_episode
		 WHERE artifact_id = ? AND relation = 'exposed'`,
		artifactID,
	).Scan(&count)
	if err != nil {
		return 0, classify("count hypothesis exposures", err)
	}
	return count, nil
}
