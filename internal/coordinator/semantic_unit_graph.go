// R38-DECOMP-001: ONE authoritative semantic-unit graph.
//
// THE DEFECT THIS CLOSES. Six things this run learns about its own produced
// declarations already exist, and none of them had ever been read back
// together:
//
//   - which declarations are atoms and which are molecules
//     (atom_identity.go's classifyDeclaration -- the one place that
//     question is answered; this file re-decides nothing it already
//     settled)
//   - which molecules discharge a composition obligation (checkMoleculeTests,
//     agent_stage_obligations.go)
//   - which functions declare a control obligation (checkControlTests, same
//     file)
//   - which declarations reached the durable registry (registrationRecord,
//     agent_stage_registration.go)
//   - which contracts were reused rather than written (recallDecision,
//     agent_stage_recall.go)
//   - which //codeflux:behavior-unit markers a declaration's doc comment
//     carries (producedFunction.PlanningBehaviorUnitIDs,
//     agent_stage_structure.go)
//
// A plan can name three units that all land inside one function -- three
// behavior-unit markers on one doc comment is exactly that, and
// R36-SPINE-007 already makes the binding structural rather than inferred.
// Every downstream count that does not know about that fusion reports three
// units where the run wrote one, and nothing before this file made the
// fusion visible as data a reader could act on.
//
// BuildSemanticUnitGraph is the one place that assembles these six existing
// notions into one graph. It performs no I/O and reclassifies nothing: every
// fact it reads was already decided elsewhere, by the function this file's
// own doc comment names as the source. Persistence lives in
// internal/storage/semantic_unit_graph_repository.go, which round-trips
// exactly this shape through real SQLite and adds no field this file does
// not already carry.
package coordinator

import (
	"fmt"
	"sort"
)

// UnitKind is one of the six semantic-unit kinds R38-DECOMP-001 requires the
// graph to cover. The set is closed: a seventh kind is a new decomposition
// concept and belongs in a reviewed change to this file, not a caller
// inventing a string.
type UnitKind string

const (
	// UnitKindAtom is a leaf declaration: it calls no other produced
	// function (atom_identity.go's declarationAtom).
	UnitKindAtom UnitKind = "atom"
	// UnitKindMolecule composes other produced functions
	// (atom_identity.go's declarationMolecule).
	UnitKindMolecule UnitKind = "molecule"
	// UnitKindComposition is the composition obligation a molecule's join
	// raises: what joining its parts must guarantee (docs/plan.md stage
	// 18/27, "composition-obligations").
	UnitKindComposition UnitKind = "composition"
	// UnitKindControl is the control obligation a branching declaration
	// raises: what every path through it must do (docs/plan.md stage
	// 22/35, "control-obligations").
	UnitKindControl UnitKind = "control"
	// UnitKindRegistration is one registration attempt's outcome, admitted
	// or refused (docs/plan.md stage 26/40-41, "atom/molecule-registration").
	UnitKindRegistration UnitKind = "registration"
	// UnitKindReuse is one recall binding: reuse an existing contract or
	// write a new one (docs/plan.md stage 6/13, "recall").
	UnitKindReuse UnitKind = "reuse"
)

// Valid reports whether kind is one of the six closed values.
func (kind UnitKind) Valid() bool {
	switch kind {
	case UnitKindAtom, UnitKindMolecule, UnitKindComposition, UnitKindControl,
		UnitKindRegistration, UnitKindReuse:
		return true
	default:
		return false
	}
}

// AllUnitKinds returns the closed set in a fixed, deterministic order. Tests
// that must cover "all six unit kinds" range over this rather than
// hand-listing the constants a second time, so the two cannot drift.
func AllUnitKinds() []UnitKind {
	return []UnitKind{
		UnitKindAtom, UnitKindMolecule, UnitKindComposition, UnitKindControl,
		UnitKindRegistration, UnitKindReuse,
	}
}

// SemanticUnitID identifies one node in the graph. It is namespaced by kind
// so an atom and a control obligation over the same declaration name never
// collide -- a real case, since every branching molecule owns both a
// molecule unit and a control unit.
type SemanticUnitID string

func atomUnitID(name string) SemanticUnitID         { return SemanticUnitID("atom:" + name) }
func moleculeUnitID(name string) SemanticUnitID     { return SemanticUnitID("molecule:" + name) }
func compositionUnitID(name string) SemanticUnitID  { return SemanticUnitID("composition:" + name) }
func controlUnitID(name string) SemanticUnitID      { return SemanticUnitID("control:" + name) }
func registrationUnitID(name string) SemanticUnitID { return SemanticUnitID("registration:" + name) }
func reuseUnitID(name string) SemanticUnitID        { return SemanticUnitID("reuse:" + name) }

// SemanticUnit is one node of the graph.
type SemanticUnit struct {
	ID   SemanticUnitID
	Kind UnitKind
	// Name is the declaration or contract key this unit is about -- never a
	// second identity, always the same name classifyDeclaration,
	// registrationRecord, or recallDecision already used.
	Name string
	// DependsOn are outgoing edges to other units in this same graph,
	// sorted and deduplicated.
	DependsOn []SemanticUnitID
	// PlannedUnitIDs are the //codeflux:behavior-unit marker IDs bound to
	// this declaration, sorted and deduplicated. Set only on atom and
	// molecule units; every other kind carries none because only a
	// declaration -- not an obligation, registration, or reuse record --
	// is what a plan's behavior unit binds to.
	PlannedUnitIDs []string
}

// FusionRecord documents that more than one planned unit shares exactly one
// implementation declaration. Its existence, not merely its content, is the
// signal a reader needs: a plan naming three units that all bind to one
// function silently reads as three units until something records that they
// are one.
type FusionRecord struct {
	DeclarationName string
	UnitID          SemanticUnitID
	// PlannedUnitIDs holds at least two entries by construction --
	// NewFusionRecord refuses to build one with fewer.
	PlannedUnitIDs []string
}

// SemanticUnitGraph is the one authoritative graph R38-DECOMP-001 asks for.
type SemanticUnitGraph struct {
	Units   []SemanticUnit
	Fusions []FusionRecord
}

// UnitsByKind returns every unit of one kind, in the graph's stored order
// (already sorted by ID at construction).
func (graph SemanticUnitGraph) UnitsByKind(kind UnitKind) []SemanticUnit {
	var matched []SemanticUnit
	for _, unit := range graph.Units {
		if unit.Kind == kind {
			matched = append(matched, unit)
		}
	}
	return matched
}

// FindUnit looks a unit up by ID.
func (graph SemanticUnitGraph) FindUnit(id SemanticUnitID) (SemanticUnit, bool) {
	for _, unit := range graph.Units {
		if unit.ID == id {
			return unit, true
		}
	}
	return SemanticUnit{}, false
}

// UnitCount reports, per kind, how many units the graph actually holds.
// Fused declarations still contribute exactly one atom-or-molecule unit --
// this is the count R38-DECOMP-001 requires to "reflect the fusion rather
// than over-counting": the caller who wants the number of PLANNED units a
// fused declaration answers for reads Fusions instead, and the two numbers
// are deliberately allowed to disagree.
func (graph SemanticUnitGraph) UnitCount() map[UnitKind]int {
	counts := make(map[UnitKind]int, len(AllUnitKinds()))
	for _, kind := range AllUnitKinds() {
		counts[kind] = 0
	}
	for _, unit := range graph.Units {
		counts[unit.Kind]++
	}
	return counts
}

// BuildSemanticUnitGraph derives the one authoritative graph from this run's
// already-decided facts. It classifies nothing on its own:
//
//   - atom/molecule kind and in-scope membership come from
//     classifyDeclaration (atom_identity.go), the single definition every
//     other notion in this package already reads;
//   - composition units are raised for every in-scope molecule
//     (checkMoleculeTests already tests exactly this population);
//   - control units are raised for every in-scope declaration with at least
//     one branch (checkControlTests already tests exactly this population);
//   - registration units mirror registerVerifiedAtoms' own output, admitted
//     or refused;
//   - reuse units mirror bindRecallDecisions' own output, reuse or write.
//
// functions is this run's complete parsed declaration set (readProducedFunctions'
// output). registrations and recalls may be nil when a caller has not yet
// reached those stages; the graph then simply carries no units of that kind,
// which is the honest state of a run that has not registered or recalled
// anything yet -- not an error.
func BuildSemanticUnitGraph(
	functions []producedFunction,
	registrations []registrationRecord,
	recalls map[string]recallDecision,
) (SemanticUnitGraph, error) {
	byName := make(map[string]producedFunction, len(functions))
	for _, function := range functions {
		if function.Name == "" {
			return SemanticUnitGraph{}, fmt.Errorf(
				"semantic unit graph: a produced function has no name")
		}
		if _, duplicate := byName[function.Name]; duplicate {
			return SemanticUnitGraph{}, fmt.Errorf(
				"semantic unit graph: produced function %q is not unique in this run",
				function.Name)
		}
		byName[function.Name] = function
	}

	units := map[SemanticUnitID]SemanticUnit{}
	var fusions []FusionRecord

	for _, name := range sortedFunctionNames(byName) {
		function := byName[name]
		role := classifyDeclaration(function)
		if !role.InScope() {
			continue
		}

		var declarationUnitID SemanticUnitID
		var dependsOn []SemanticUnitID
		for _, callee := range function.Calls {
			calleeFunction, found := byName[callee]
			if !found {
				// Calls only ever names another produced function
				// (producedFunction.Calls' own contract), but a caller
				// assembling functions from a narrowed subset can still
				// omit the callee's declaration. Skip rather than
				// fabricate an edge to a unit that does not exist in this
				// graph.
				continue
			}
			if !classifyDeclaration(calleeFunction).InScope() {
				continue
			}
			dependsOn = append(dependsOn, unitIDForKind(calleeFunction, callee))
		}
		dependsOn = sortedUnitIDs(dependsOn)

		planned := sortedUniqueStrings(function.PlanningBehaviorUnitIDs)
		switch role.Kind {
		case declarationAtom:
			declarationUnitID = atomUnitID(name)
			units[declarationUnitID] = SemanticUnit{
				ID: declarationUnitID, Kind: UnitKindAtom, Name: name,
				DependsOn: dependsOn, PlannedUnitIDs: planned,
			}
		case declarationMolecule:
			declarationUnitID = moleculeUnitID(name)
			units[declarationUnitID] = SemanticUnit{
				ID: declarationUnitID, Kind: UnitKindMolecule, Name: name,
				DependsOn: dependsOn, PlannedUnitIDs: planned,
			}

			compositionID := compositionUnitID(name)
			compositionDeps := append([]SemanticUnitID{declarationUnitID}, dependsOn...)
			units[compositionID] = SemanticUnit{
				ID: compositionID, Kind: UnitKindComposition, Name: name,
				DependsOn: sortedUnitIDs(compositionDeps),
			}
		default:
			return SemanticUnitGraph{}, fmt.Errorf(
				"semantic unit graph: %q has an unrecognized declaration kind %q",
				name, role.Kind)
		}

		if function.Branches > 0 {
			controlID := controlUnitID(name)
			units[controlID] = SemanticUnit{
				ID: controlID, Kind: UnitKindControl, Name: name,
				DependsOn: []SemanticUnitID{declarationUnitID},
			}
		}

		if len(planned) > 1 {
			fusions = append(fusions, FusionRecord{
				DeclarationName: name, UnitID: declarationUnitID,
				PlannedUnitIDs: planned,
			})
		}
	}

	for _, record := range registrations {
		if record.Name == "" {
			return SemanticUnitGraph{}, fmt.Errorf(
				"semantic unit graph: a registration record has no name")
		}
		id := registrationUnitID(record.Name)
		var dependsOn []SemanticUnitID
		if unit, ok := units[atomUnitID(record.Name)]; ok {
			dependsOn = []SemanticUnitID{unit.ID}
		} else if unit, ok := units[moleculeUnitID(record.Name)]; ok {
			dependsOn = []SemanticUnitID{unit.ID}
		}
		units[id] = SemanticUnit{
			ID: id, Kind: UnitKindRegistration, Name: record.Name,
			DependsOn: dependsOn,
		}
	}

	for _, key := range sortedRecallKeys(recalls) {
		decision := recalls[key]
		id := reuseUnitID(key)
		var dependsOn []SemanticUnitID
		if decision.Decision == "write" {
			if unit, ok := units[atomUnitID(key)]; ok {
				dependsOn = []SemanticUnitID{unit.ID}
			} else if unit, ok := units[moleculeUnitID(key)]; ok {
				dependsOn = []SemanticUnitID{unit.ID}
			}
		}
		units[id] = SemanticUnit{
			ID: id, Kind: UnitKindReuse, Name: key,
			DependsOn: dependsOn,
		}
	}

	graph := SemanticUnitGraph{Units: sortedUnits(units), Fusions: sortedFusions(fusions)}
	if err := validateSemanticUnitGraph(graph); err != nil {
		return SemanticUnitGraph{}, err
	}
	return graph, nil
}

// unitIDForKind resolves the graph identity a produced function's own
// classification would receive, without re-deciding that classification: it
// is only ever asked about a function already known to be in scope.
func unitIDForKind(function producedFunction, name string) SemanticUnitID {
	if classifyDeclaration(function).Kind == declarationAtom {
		return atomUnitID(name)
	}
	return moleculeUnitID(name)
}

// validateSemanticUnitGraph is the graph's own closure check: every edge
// must resolve inside the graph, and this is also the source-level shape a
// second, competing "semantic unit graph" would have to reimplement rather
// than reuse -- see TestR38DECOMP001_OnlyOneAuthoritativeGraphStructureExists.
func validateSemanticUnitGraph(graph SemanticUnitGraph) error {
	known := make(map[SemanticUnitID]bool, len(graph.Units))
	for _, unit := range graph.Units {
		if known[unit.ID] {
			return fmt.Errorf("semantic unit graph: duplicate unit id %q", unit.ID)
		}
		known[unit.ID] = true
		if !unit.Kind.Valid() {
			return fmt.Errorf("semantic unit graph: unit %q has an invalid kind %q", unit.ID, unit.Kind)
		}
	}
	for _, unit := range graph.Units {
		for _, dependency := range unit.DependsOn {
			if !known[dependency] {
				return fmt.Errorf(
					"semantic unit graph: unit %q depends on unknown unit %q",
					unit.ID, dependency)
			}
		}
	}
	for _, fusion := range graph.Fusions {
		if len(fusion.PlannedUnitIDs) < 2 {
			return fmt.Errorf(
				"semantic unit graph: fusion for %q names fewer than two planned units",
				fusion.DeclarationName)
		}
		if !known[fusion.UnitID] {
			return fmt.Errorf(
				"semantic unit graph: fusion for %q names unknown unit %q",
				fusion.DeclarationName, fusion.UnitID)
		}
	}
	return nil
}

func sortedRecallKeys(recalls map[string]recallDecision) []string {
	keys := make([]string, 0, len(recalls))
	for key := range recalls {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedUnitIDs(ids []SemanticUnitID) []SemanticUnitID {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[SemanticUnitID]bool, len(ids))
	unique := make([]SemanticUnitID, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i] < unique[j] })
	return unique
}

func sortedUniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		unique = append(unique, value)
	}
	sort.Strings(unique)
	return unique
}

func sortedUnits(units map[SemanticUnitID]SemanticUnit) []SemanticUnit {
	result := make([]SemanticUnit, 0, len(units))
	for _, unit := range units {
		result = append(result, unit)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func sortedFusions(fusions []FusionRecord) []FusionRecord {
	result := append([]FusionRecord(nil), fusions...)
	sort.Slice(result, func(i, j int) bool { return result[i].DeclarationName < result[j].DeclarationName })
	return result
}
