package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

type FileRole string

const (
	FileProductionSource FileRole = "production-source"
	FileTestSource       FileRole = "test-source"
	FileConfiguration    FileRole = "configuration"
	FileMigration        FileRole = "migration"
	FileGeneratedSource  FileRole = "generated-source"
	FileDocumentation    FileRole = "documentation"
	FileFixture          FileRole = "fixture"
	FileManifest         FileRole = "manifest"
)

type ExecutionUnit struct {
	ID                string   `json:"id"`
	NodeID            string   `json:"node_id"`
	Order             uint32   `json:"order"`
	Path              string   `json:"path"`
	Role              FileRole `json:"role"`
	ObligationIDs     []string `json:"obligation_ids"`
	VerificationIDs   []string `json:"verification_ids"`
	DependencyUnitIDs []string `json:"dependency_unit_ids"`
	Tools             []string `json:"tools"`
	RouteFloor        string   `json:"route_floor"`
	RequiredTests     []string `json:"required_tests,omitempty"`
}

// ExecutionSpecification is retained authority on an execution graph node.
// The deterministic compiler reads it; callers cannot substitute paths,
// tools, order, dependencies, or routing at compile time.
type ExecutionSpecification struct {
	ID                  string
	Order               uint32
	Path                string
	Role                FileRole
	VerificationNodeIDs []string
	DependencyNodeIDs   []string
	Tools               []string
	RouteFloor          string
	RequiredTests       []string
}

type CompileOptions struct {
	RepositoryRevision string
	AvailableTools     []string
	RouteRanks         map[string]uint8
	RoutePolicyID      string
	MinimumRouteFloor  string
}

func (options CompileOptions) PolicySHA256() (string, error) {
	encoded, err := canonicalCompilePolicy(options)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

type CompiledPlan struct {
	SchemaVersion       uint32                `json:"schema_version"`
	GraphID             string                `json:"graph_id"`
	GraphRevision       uint64                `json:"graph_revision"`
	RepositoryRevision  string                `json:"repository_revision"`
	CompilePolicyID     string                `json:"compile_policy_id"`
	CompilePolicySHA256 string                `json:"compile_policy_sha256"`
	Units               []ExecutionUnit       `json:"units"`
	Implementation      ImplementationContext `json:"implementation"`
	PlanSHA256          string                `json:"plan_sha256"`
	CanonicalJSON       []byte                `json:"-"`
}

// ImplementationContext is the executable handoff. IDs in execution units are
// indexes into this authenticated context, never substitutes for the contracts
// themselves.
type ImplementationContext struct {
	Interfaces           []CompiledInterface              `json:"interfaces"`
	Architecture         []CompiledArchitecture           `json:"architecture"`
	ActiveObligations    []Obligation                     `json:"active_obligations"`
	SemanticSources      []SemanticSource                 `json:"semantic_sources"`
	SemanticRelations    []SemanticRelation               `json:"semantic_relations"`
	BehaviorUnits        []BehaviorUnit                   `json:"behavior_units"`
	BehaviorDependencies []BehaviorDependency             `json:"behavior_dependencies"`
	OracleAttachments    []BehaviorVerificationAttachment `json:"oracle_attachments"`
	// UnitContracts are the host-compiled behavior-unit contracts
	// (PIPE-151g): deterministic projections of the reviewed graph, one per
	// behavior unit, carried inside the sealed plan so synthesis and later
	// verification read the same contract object the planner minted.
	UnitContracts        []UnitContract              `json:"unit_contracts,omitempty"`
	Verification         []CompiledVerification      `json:"verification"`
	InterfaceResolutions []InterfaceChoiceResolution `json:"interface_resolutions"`
}

type CompiledInterface struct {
	NodeID        string                 `json:"node_id"`
	Specification InterfaceSpecification `json:"specification"`
}

type CompiledVerification struct {
	NodeID        string                    `json:"node_id"`
	Specification VerificationSpecification `json:"specification"`
}

type CompiledArchitecture struct {
	NodeID        string                    `json:"node_id"`
	Specification ArchitectureSpecification `json:"specification"`
}

func Compile(graph Graph, options CompileOptions) (CompiledPlan, error) {
	if err := graph.Validate(); err != nil {
		return CompiledPlan{}, fmt.Errorf("compile planning graph: %w", err)
	}
	if cleanID(options.RepositoryRevision) == "" || options.RepositoryRevision != graph.RepositoryRevision {
		return CompiledPlan{}, errors.New("compile planning graph: repository revision is stale")
	}
	minimumRoute, minimumOK := options.RouteRanks[options.MinimumRouteFloor]
	if cleanID(options.RoutePolicyID) == "" || !minimumOK || minimumRoute == 0 {
		return CompiledPlan{}, errors.New("compile planning graph: minimum route floor is unavailable")
	}
	if minimumRoute < graph.Profile.RouteRiskFloor {
		return CompiledPlan{}, fmt.Errorf("compile planning graph: route policy floor rank %d is below profile risk floor %d",
			minimumRoute, graph.Profile.RouteRiskFloor)
	}
	for _, expansion := range graph.Expansions {
		if expansion.State == ExpansionRequested {
			return CompiledPlan{}, errors.New("compile planning graph: expansion frontier is unresolved")
		}
	}
	nodes := make(map[string]Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if node.State == NodeProposed || node.State == NodeConflicting {
			return CompiledPlan{}, fmt.Errorf("compile planning graph: node %q is unresolved", node.ID)
		}
		nodes[node.ID] = node
		// Invalidated nodes are retained immutable history. Their unresolved
		// fields describe an older candidate, not the current implementation
		// contract. Compile and handoff already use only accepted nodes; enforce
		// interface completion against that same active set so a repaired
		// blocking ambiguity cannot survive solely through historical retention.
		if node.State == NodeAccepted && node.Interface != nil {
			if len(node.Interface.UnresolvedFields) > 0 {
				return CompiledPlan{}, fmt.Errorf("compile planning graph: interface %q has unresolved fields", node.ID)
			}
			for _, surface := range node.Interface.Surfaces {
				for _, unresolved := range surface.Unresolved {
					if unresolved.Class == ResolutionBlockingAmbiguity || unresolved.Class == ResolutionRequiresUser {
						return CompiledPlan{}, fmt.Errorf("compile planning graph: interface surface %q has blocking unresolved field %q", surface.ID, unresolved.Field)
					}
					// PIPE-149n. An implementation choice with no recorded
					// resolution no longer blocks compilation.
					//
					// The two classes above genuinely block: a blocking
					// ambiguity changes what acceptance means, and
					// requires-user needs authority nobody in the run has.
					// `implementation-choice` is the opposite by its own
					// definition -- the interface phase classifies an entry
					// that way precisely when an implementation may choose
					// freely without changing requested or accepted behaviour.
					// Refusing to compile until every one of them carries an
					// owned, verified, decided resolution demands ceremony for
					// a decision that was declared free, and the cost grows
					// with how thorough the interface phase was: rung 151's
					// 2026-08-22 pass 7 produced fifty of them.
					//
					// This is the compiler half of the same demotion the
					// execution phase received. Without it the refusal would
					// only move: the phase would accept a partially resolved
					// decomposition and compilation would reject it here, which
					// is worse than refusing early because the run pays for the
					// whole cascade first.
					//
					// A resolution that IS present is still fully checked, by
					// the loop below and by validateInterfaceChoiceResolutions;
					// nothing about a recorded decision is weakened.
				}
			}
		}
	}
	for _, resolution := range graph.InterfaceResolutions {
		verification := nodes[resolution.VerificationNodeID]
		if verification.Verification == nil || verification.Verification.SchemaVersion != 5 {
			return CompiledPlan{}, fmt.Errorf("compile planning graph: implementation choice %q has only legacy or excluded verification ownership", resolution.UnresolvedID)
		}
	}
	obligations := make(map[string]Obligation, len(graph.Obligations))
	active := map[string]bool{}
	for _, obligation := range graph.Obligations {
		obligations[obligation.ID] = obligation
		if obligation.State == ObligationConflict {
			return CompiledPlan{}, fmt.Errorf("compile planning graph: obligation %q conflicts", obligation.ID)
		}
		if obligation.State == ObligationActive {
			if cleanID(obligation.OracleProvenanceID) == "" {
				return CompiledPlan{}, fmt.Errorf("compile planning graph: obligation %q has no verification provenance", obligation.ID)
			}
			oracle, ok := nodes[obligation.OracleProvenanceID]
			if !ok || oracle.Kind != NodeVerification || oracle.State != NodeAccepted ||
				oracle.Authority == AuthorityModel ||
				oracle.Verification == nil || oracle.Verification.OracleClass == OracleImplementationCandidate ||
				!slices.Contains(oracle.InputObligationIDs, obligation.ID) ||
				!hasEdge(graph.Edges, obligation.SourceNodeID, oracle.ID, EdgeVerifiedBy) {
				return CompiledPlan{}, fmt.Errorf("compile planning graph: obligation %q has an invalid verification oracle", obligation.ID)
			}
			active[obligation.ID] = true
		}
	}
	canonical := executionUnitsFromGraph(graph.Nodes)
	slices.SortFunc(canonical, func(left, right ExecutionUnit) int {
		if left.Order != right.Order {
			return int(left.Order) - int(right.Order)
		}
		return strings.Compare(left.ID, right.ID)
	})
	if err := validateExecutionUnits(canonical, graph.Edges, nodes, obligations, active, options); err != nil {
		return CompiledPlan{}, err
	}
	canonicalGraphJSON, err := graph.CanonicalJSON()
	if err != nil {
		return CompiledPlan{}, fmt.Errorf("compile planning graph: canonicalize handoff: %w", err)
	}
	var canonicalGraph Graph
	if err := json.Unmarshal(canonicalGraphJSON, &canonicalGraph); err != nil {
		return CompiledPlan{}, fmt.Errorf("compile planning graph: decode canonical handoff: %w", err)
	}
	implementation := implementationContextFromGraph(canonicalGraph)
	plan := CompiledPlan{
		SchemaVersion: GraphSchemaVersion, GraphID: graph.ID, GraphRevision: graph.Revision,
		RepositoryRevision: graph.RepositoryRevision, Units: canonical, Implementation: implementation, CompilePolicyID: options.RoutePolicyID,
	}
	policyJSON, err := canonicalCompilePolicy(options)
	if err != nil {
		return CompiledPlan{}, err
	}
	policySum := sha256.Sum256(policyJSON)
	plan.CompilePolicySHA256 = hex.EncodeToString(policySum[:])
	digestInput, err := json.Marshal(struct {
		SchemaVersion       uint32                `json:"schema_version"`
		GraphID             string                `json:"graph_id"`
		GraphRevision       uint64                `json:"graph_revision"`
		RepositoryRevision  string                `json:"repository_revision"`
		CompilePolicyID     string                `json:"compile_policy_id"`
		CompilePolicySHA256 string                `json:"compile_policy_sha256"`
		Units               []ExecutionUnit       `json:"units"`
		Implementation      ImplementationContext `json:"implementation"`
	}{plan.SchemaVersion, plan.GraphID, plan.GraphRevision, plan.RepositoryRevision,
		plan.CompilePolicyID, plan.CompilePolicySHA256, plan.Units, plan.Implementation})
	if err != nil {
		return CompiledPlan{}, fmt.Errorf("compile planning graph: encode plan: %w", err)
	}
	sum := sha256.Sum256(digestInput)
	plan.PlanSHA256 = hex.EncodeToString(sum[:])
	plan.CanonicalJSON, err = json.Marshal(plan)
	if err != nil {
		return CompiledPlan{}, fmt.Errorf("compile planning graph: encode canonical plan: %w", err)
	}
	return plan, nil
}

func ValidateCompiledPlanEncoding(plan CompiledPlan) error {
	if plan.SchemaVersion != GraphSchemaVersion || cleanID(plan.GraphID) == "" ||
		plan.GraphRevision == 0 || cleanID(plan.RepositoryRevision) == "" || cleanID(plan.CompilePolicyID) == "" ||
		len(plan.CompilePolicySHA256) != 64 ||
		len(plan.PlanSHA256) != 64 || len(plan.CanonicalJSON) == 0 {
		return errors.New("compiled plan identity is invalid")
	}
	payload, err := json.Marshal(struct {
		SchemaVersion       uint32                `json:"schema_version"`
		GraphID             string                `json:"graph_id"`
		GraphRevision       uint64                `json:"graph_revision"`
		RepositoryRevision  string                `json:"repository_revision"`
		CompilePolicyID     string                `json:"compile_policy_id"`
		CompilePolicySHA256 string                `json:"compile_policy_sha256"`
		Units               []ExecutionUnit       `json:"units"`
		Implementation      ImplementationContext `json:"implementation"`
	}{plan.SchemaVersion, plan.GraphID, plan.GraphRevision, plan.RepositoryRevision,
		plan.CompilePolicyID, plan.CompilePolicySHA256, plan.Units, plan.Implementation})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(payload)
	if hex.EncodeToString(sum[:]) != plan.PlanSHA256 {
		return errors.New("compiled plan hash does not match its fields")
	}
	want := plan
	want.CanonicalJSON = nil
	canonical, err := json.Marshal(want)
	if err != nil {
		return err
	}
	if !slices.Equal(plan.CanonicalJSON, canonical) {
		return errors.New("compiled plan canonical JSON does not match its fields")
	}
	return nil
}

func canonicalCompilePolicy(options CompileOptions) ([]byte, error) {
	type route struct {
		Name string `json:"name"`
		Rank uint8  `json:"rank"`
	}
	routes := make([]route, 0, len(options.RouteRanks))
	for name, rank := range options.RouteRanks {
		routes = append(routes, route{name, rank})
	}
	slices.SortFunc(routes, func(a, b route) int { return strings.Compare(a.Name, b.Name) })
	tools := sortedCopy(options.AvailableTools)
	return json.Marshal(struct {
		ID      string   `json:"id"`
		Routes  []route  `json:"routes"`
		Tools   []string `json:"tools"`
		Minimum string   `json:"minimum"`
	}{
		options.RoutePolicyID, routes, tools, options.MinimumRouteFloor})
}

func implementationContextFromGraph(graph Graph) ImplementationContext {
	context := ImplementationContext{InterfaceResolutions: append([]InterfaceChoiceResolution(nil), graph.InterfaceResolutions...)}
	for _, node := range graph.Nodes {
		if node.State != NodeAccepted {
			continue
		}
		if node.Interface != nil {
			context.Interfaces = append(context.Interfaces, CompiledInterface{NodeID: node.ID, Specification: *node.Interface})
			for _, source := range InterfaceSemanticCatalog(node.ID, *node.Interface) {
				context.SemanticSources = append(context.SemanticSources, source)
			}
		}
		if node.Semantics != nil {
			context.SemanticRelations = append(context.SemanticRelations, node.Semantics.Relations...)
		}
		if node.Architecture != nil {
			context.Architecture = append(context.Architecture, CompiledArchitecture{NodeID: node.ID, Specification: *node.Architecture})
		}
		if node.Behavior != nil {
			context.BehaviorUnits = append(context.BehaviorUnits, node.Behavior.Units...)
			context.BehaviorDependencies = append(context.BehaviorDependencies, node.Behavior.Dependencies...)
			context.OracleAttachments = append(context.OracleAttachments, node.Behavior.VerificationAttachments...)
		}
		if node.Verification != nil {
			context.Verification = append(context.Verification, CompiledVerification{NodeID: node.ID, Specification: *node.Verification})
		}
	}
	for _, obligation := range graph.Obligations {
		if obligation.State == ObligationActive {
			context.ActiveObligations = append(context.ActiveObligations, obligation)
		}
	}
	slices.SortFunc(context.Interfaces, func(a, b CompiledInterface) int { return strings.Compare(a.NodeID, b.NodeID) })
	slices.SortFunc(context.Architecture, func(a, b CompiledArchitecture) int { return strings.Compare(a.NodeID, b.NodeID) })
	slices.SortFunc(context.ActiveObligations, func(a, b Obligation) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(context.SemanticSources, func(a, b SemanticSource) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(context.SemanticRelations, func(a, b SemanticRelation) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(context.BehaviorUnits, func(a, b BehaviorUnit) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(context.BehaviorDependencies, func(a, b BehaviorDependency) int {
		return strings.Compare(a.FromUnitID+"\x00"+a.ToUnitID, b.FromUnitID+"\x00"+b.ToUnitID)
	})
	slices.SortFunc(context.OracleAttachments, func(a, b BehaviorVerificationAttachment) int {
		return strings.Compare(a.RelationID+"\x00"+a.UnitID, b.RelationID+"\x00"+b.UnitID)
	})
	slices.SortFunc(context.Verification, func(a, b CompiledVerification) int { return strings.Compare(a.NodeID, b.NodeID) })
	slices.SortFunc(context.InterfaceResolutions, func(a, b InterfaceChoiceResolution) int { return strings.Compare(a.ID, b.ID) })
	// Compiled last, from the sorted context, so the contracts and their
	// digests are deterministic for a given graph (PIPE-151g).
	context.UnitContracts = CompileUnitContracts(context)
	return context
}

func validateExecutionUnits(
	units []ExecutionUnit,
	edges []Edge,
	nodes map[string]Node,
	obligations map[string]Obligation,
	active map[string]bool,
	options CompileOptions,
) error {
	if len(units) == 0 {
		return errors.New("compile planning graph: no execution units")
	}
	minimumRoute, minimumOK := options.RouteRanks[options.MinimumRouteFloor]
	if cleanID(options.RoutePolicyID) == "" || !minimumOK || minimumRoute == 0 {
		return errors.New("compile planning graph: minimum route floor is unavailable")
	}
	byID, paths, owned := map[string]ExecutionUnit{}, map[string]bool{}, map[string]bool{}
	for index, unit := range units {
		node, nodeOK := nodes[unit.NodeID]
		if cleanID(unit.ID) == "" || unit.Order == 0 || unit.Order != uint32(index+1) ||
			!nodeOK || node.Kind != NodeExecution || node.State != NodeAccepted ||
			!validFileRole(unit.Role) || !validPlanPath(unit.Path) || paths[strings.ToLower(unit.Path)] ||
			len(unit.VerificationIDs) == 0 || len(unit.Tools) == 0 {
			return fmt.Errorf("compile planning graph: execution unit %q is invalid", unit.ID)
		}
		if _, duplicate := byID[unit.ID]; duplicate {
			return fmt.Errorf("compile planning graph: duplicate execution unit %q", unit.ID)
		}
		if !sameStringSet(unit.ObligationIDs, node.InputObligationIDs) {
			return fmt.Errorf("compile planning graph: execution unit %q does not match its node frontier", unit.ID)
		}
		if hasDuplicateStrings(unit.VerificationIDs) || hasDuplicateStrings(unit.Tools) ||
			hasDuplicateStrings(unit.DependencyUnitIDs) || hasDuplicateStrings(unit.RequiredTests) {
			return fmt.Errorf("compile planning graph: execution unit %q repeats a capability or dependency", unit.ID)
		}
		verificationSet := map[string]bool{}
		for _, verificationID := range unit.VerificationIDs {
			verificationSet[verificationID] = true
		}
		for _, obligationID := range unit.ObligationIDs {
			obligation, ok := obligations[obligationID]
			if !ok || obligation.State != ObligationActive {
				return fmt.Errorf("compile planning graph: unit %q owns inactive obligation %q", unit.ID, obligationID)
			}
			if owned[obligationID] {
				return fmt.Errorf("compile planning graph: obligation %q has multiple execution owners", obligationID)
			}
			if !verificationSet[obligation.OracleProvenanceID] {
				return fmt.Errorf("compile planning graph: unit %q omits oracle for obligation %q", unit.ID, obligationID)
			}
			owned[obligationID] = true
		}
		for _, verificationID := range unit.VerificationIDs {
			verification, ok := nodes[verificationID]
			if !ok || verification.Kind != NodeVerification || verification.State != NodeAccepted || !hasEdge(edges, verificationID, unit.NodeID, EdgeCompiledTo) {
				return fmt.Errorf("compile planning graph: unit %q names invalid verification %q", unit.ID, verificationID)
			}
		}
		for _, tool := range unit.Tools {
			if !slices.Contains(options.AvailableTools, tool) {
				return fmt.Errorf("compile planning graph: tool %q is unavailable", tool)
			}
		}
		routeIndex, routeOK := options.RouteRanks[unit.RouteFloor]
		if !routeOK || routeIndex == 0 {
			return fmt.Errorf("compile planning graph: route floor %q is unavailable", unit.RouteFloor)
		}
		if routeIndex < minimumRoute {
			return fmt.Errorf("compile planning graph: route floor %q is below the required floor", unit.RouteFloor)
		}
		paths[strings.ToLower(unit.Path)] = true
		byID[unit.ID] = unit
	}
	for _, unit := range units {
		for _, dependencyID := range unit.DependencyUnitIDs {
			dependency, ok := byID[dependencyID]
			if !ok || dependency.Order >= unit.Order {
				return fmt.Errorf("compile planning graph: unit %q has an unready dependency %q", unit.ID, dependencyID)
			}
		}
	}
	// A file-level DAG can contain support units such as a schema migration,
	// package-local model, or manifest that does not independently own a
	// top-level obligation. Admit it only when it is on the transitive dependency
	// path of a unit that does own one; this enables honest multi-file plans
	// without allowing decorative or unrelated files into the execution scope.
	requiredSupport := map[string]bool{}
	var markDependencies func(string)
	markDependencies = func(id string) {
		for _, dependencyID := range byID[id].DependencyUnitIDs {
			if requiredSupport[dependencyID] {
				continue
			}
			requiredSupport[dependencyID] = true
			markDependencies(dependencyID)
		}
	}
	for _, unit := range units {
		if len(unit.ObligationIDs) != 0 {
			markDependencies(unit.ID)
		}
	}
	for _, unit := range units {
		if unit.Role != FileTestSource && len(unit.ObligationIDs) == 0 && !requiredSupport[unit.ID] {
			return fmt.Errorf("compile planning graph: support unit %q is not required by an obligation owner", unit.ID)
		}
	}
	for obligationID := range active {
		if !owned[obligationID] {
			return fmt.Errorf("compile planning graph: active obligation %q has no execution owner", obligationID)
		}
	}
	return nil
}

func validFileRole(role FileRole) bool {
	return slices.Contains([]FileRole{FileProductionSource, FileTestSource,
		FileConfiguration, FileMigration, FileGeneratedSource, FileDocumentation,
		FileFixture, FileManifest}, role)
}

func validPlanPath(value string) bool {
	if strings.TrimSpace(value) != value || value == "" || strings.Contains(value, "\\") || path.IsAbs(value) {
		return false
	}
	cleaned := path.Clean(value)
	return cleaned == value && cleaned != "." && cleaned != ".." && !strings.HasPrefix(cleaned, "../")
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	seen := map[string]bool{}
	for _, value := range left {
		if seen[value] {
			return false
		}
		seen[value] = true
	}
	for _, value := range right {
		if !seen[value] {
			return false
		}
	}
	return true
}

func executionUnitsFromGraph(nodes []Node) []ExecutionUnit {
	units := make([]ExecutionUnit, 0)
	unitIDByNode := map[string]string{}
	for _, node := range nodes {
		if node.Kind == NodeExecution && node.Execution != nil && node.State == NodeAccepted {
			unitIDByNode[node.ID] = node.Execution.ID
		}
	}
	for _, node := range nodes {
		if node.Kind != NodeExecution || node.Execution == nil || node.State != NodeAccepted {
			continue
		}
		specification := node.Execution
		unit := ExecutionUnit{
			ID: specification.ID, NodeID: node.ID, Order: specification.Order,
			Path: specification.Path, Role: specification.Role,
			ObligationIDs:   append([]string(nil), node.InputObligationIDs...),
			VerificationIDs: append([]string(nil), specification.VerificationNodeIDs...),
			Tools:           append([]string(nil), specification.Tools...), RouteFloor: specification.RouteFloor,
			RequiredTests: append([]string(nil), specification.RequiredTests...),
		}
		for _, dependencyNodeID := range specification.DependencyNodeIDs {
			unit.DependencyUnitIDs = append(unit.DependencyUnitIDs, unitIDByNode[dependencyNodeID])
		}
		slices.Sort(unit.ObligationIDs)
		slices.Sort(unit.VerificationIDs)
		slices.Sort(unit.DependencyUnitIDs)
		slices.Sort(unit.Tools)
		slices.Sort(unit.RequiredTests)
		units = append(units, unit)
	}
	return units
}

func hasEdge(edges []Edge, from, to string, kind EdgeKind) bool {
	return slices.ContainsFunc(edges, func(edge Edge) bool {
		return edge.From == from && edge.To == to && edge.Kind == kind
	})
}

func hasDuplicateStrings(values []string) bool {
	seen := map[string]bool{}
	for _, value := range values {
		if cleanID(value) == "" || seen[value] {
			return true
		}
		seen[value] = true
	}
	return false
}
