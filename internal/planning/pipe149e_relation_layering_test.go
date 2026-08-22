package planning

import "testing"

// PIPE-149e. The relation layering rule stops demanding a prerequisite the
// proposal cannot supply, and keeps demanding one it can.

func layeringRelations(kinds map[string]string) map[string]SemanticRelation {
	relations := map[string]SemanticRelation{}
	for id, kind := range kinds {
		relations[id] = SemanticRelation{ID: id, Kind: kind}
	}
	return relations
}

// The rung-151 case: an HTTP service has no coupled-record relations, and a
// deferred-subject constraint may not cite a state-flow, so there is nothing
// it is permitted to name.
func TestPIPE149e_AnImpossiblePrerequisiteIsNotDemanded(t *testing.T) {
	relations := layeringRelations(map[string]string{
		"relation-program-bind-constraint": "constraint",
		"relation-login-objective":         "objective",
	})
	if !relationLayeringSatisfied(nil, relations, "coupled-record", "state-flow") {
		t.Fatal("a proposal containing no relation of any permitted prerequisite kind must not be required to cite one")
	}
}

// An absent citation is not refused even when a relation of a permitted kind
// exists elsewhere in the proposal.
//
// This test asserted the opposite until rung 151's 2026-08-22 pass 19 refuted
// it. The original reasoning was that a plan which COULD have built the DAG
// and did not should still fail. That treats "some relation of the right kind
// exists somewhere" as evidence that it is a prerequisite of THIS relation,
// which it is not: pass 19 rejected `relation-listener-address` thirty-four
// times as a constraint because the proposal contained a state-flow about the
// login journey, which has nothing to do with the address a listener binds.
// Demanding the citation asked the model to assert a dependency that was not
// true, and it looped rather than invent one.
func TestPIPE149e_AnAbsentCitationIsNotRefused(t *testing.T) {
	relations := layeringRelations(map[string]string{
		"relation-record": "coupled-record",
		"relation-bind":   "constraint",
	})
	if !relationLayeringSatisfied(nil, relations, "coupled-record", "state-flow") {
		t.Fatal("an absent prerequisite must not be refused merely because a relation of " +
			"a permitted kind exists elsewhere in the proposal")
	}
	if !relationLayeringSatisfied([]string{"relation-record"}, relations, "coupled-record", "state-flow") {
		t.Fatal("citing an available prerequisite must still satisfy the rule")
	}
}

// Citing a relation of the wrong kind is a defect whether or not a correct one
// exists, because the citation itself is wrong rather than absent.
func TestPIPE149e_CitingTheWrongKindStillRefuses(t *testing.T) {
	relations := layeringRelations(map[string]string{
		"relation-objective": "objective",
		"relation-bind":      "constraint",
	})
	if relationLayeringSatisfied([]string{"relation-objective"}, relations, "coupled-record", "state-flow") {
		t.Fatal("citing a relation of a kind the rule does not permit must refuse")
	}
}

func TestPIPE149e_CitingAnUnknownRelationStillRefuses(t *testing.T) {
	relations := layeringRelations(map[string]string{"relation-record": "coupled-record"})
	if relationLayeringSatisfied([]string{"relation-ghost"}, relations, "coupled-record", "state-flow") {
		t.Fatal("citing a relation that does not exist must refuse")
	}
}

// The underlying helper is unchanged, so the strict rule remains available and
// its behaviour is pinned here against accidental drift.
func TestPIPE149e_TheStrictHelperIsUnchanged(t *testing.T) {
	relations := layeringRelations(map[string]string{"relation-record": "coupled-record"})
	if relationDependenciesHaveKinds(nil, relations, "coupled-record") {
		t.Fatal("the strict helper must still refuse an empty citation list")
	}
	if !relationDependenciesHaveKinds([]string{"relation-record"}, relations, "coupled-record") {
		t.Fatal("the strict helper must still accept a correct citation")
	}
}
