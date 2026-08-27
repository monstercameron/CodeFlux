package coordinator

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/atomname"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/retrieval/recallkey"
	"codeflux.dev/codeflux/internal/storage"
)

// registrationRecord is what became of one produced declaration's
// registration attempt (PIPE-048, PIPE-049): either it was admitted and
// persisted, or it was not, and why.
type registrationRecord struct {
	Name         string
	Registered   bool
	RevisionID   string
	AtomID       string
	ContractHash string
	// SkipReason is set whenever Registered is false. It is never empty in
	// that case: a registration attempt that did nothing always says why,
	// the same discipline recallDecision's Justification already follows.
	SkipReason string
	// File and ImplementationHash are what registration actually committed to,
	// carried so the run can prove at the end that the final candidate still
	// contains this declaration and that it still hashes to this. Without
	// them, "registered" means "somebody once wrote this" rather than "this is
	// in the code" -- and the second is the only one a later run can act on.
	File               string
	ImplementationHash string
}

const maximumRegistrationPreparationWorkers = 4

type registrationCandidate struct {
	function     producedFunction
	dependencies []atomdoc.DependencyBinding
}

type preparedRegistration struct {
	record   registrationRecord
	function producedFunction
	worktree string
	revision *atomdoc.DocumentationRevision
}

// registerVerifiedAtoms is StageAtomRegistration's performer (PIPE-048).
//
// It writes one atom_documentation_revisions row for every produced
// function that (a) calls no other produced function -- the flow's own
// definition of an atom, carried on producedFunction.Calls -- and (b)
// carries a schema-v1 //codeflux:atom documentation comment on its
// declaration, the only authoring mode internal/atomdoc's
// ClassifyAtomDocumentationAuthoring recognises for a Go-implemented atom.
// A produced function missing that comment is not silently registered with
// invented content: it is recorded as not registered, with the reason, so
// the stage's own evidence states plainly that documentation -- not this
// stage -- is what is missing.
//
// It never runs before the atom it registers has already been produced and
// examined by this same run (recallKnownAtoms calls it after
// bindRecallDecisions), so every row it writes carries scope.revision as
// SourceRepositoryRevision: "the exact revision the atom was verified at"
// PIPE-048 asks for.
func (execution *AgentExecution) registerVerifiedAtoms(
	ctx context.Context,
	scope agentScope,
	worktree string,
	atoms map[string]producedFunction,
	registry map[atomdoc.ContractHash]storage.AtomDocumentationRevision,
	verified map[string]bool,
) []registrationRecord {
	// Migration 44's documentation-implementation reconciliation moved to
	// recallKnownAtomsWithCandidates (PIPE-151bg): it repairs PRIOR runs'
	// rows for the read side, so it cannot live behind this run's own
	// registration gate.
	names := sortedFunctionNames(atoms)
	candidates := make([]registrationCandidate, 0, len(names))
	var refused []registrationRecord
	for _, name := range names {
		// Only the atoms the run was actually asked to document.
		//
		// The documentation ask narrows to what is worth remembering:
		// worthAdmitting exists because asking for nineteen fields about a
		// task-local procedure that prints and returns nothing put it in the
		// same queue as a reusable parser, and ladder rung 2 spent its attempts
		// oscillating over it. Registration did not narrow the same way, so it
		// counted declarations nobody had ever been asked about and reported
		// them as failures.
		//
		// Ladder rung 4 on 2026-08-03 read "0 of 3 produced atom(s) reached the
		// registry" when one atom had been asked for, documented, and refused
		// on a missing field, and the other two had never been mentioned. Two
		// places deciding one fact, disagreeing, and the ledger reporting the
		// stricter one as the truth.
		// NOT A BARE CONTINUE. Dropping a non-candidate silently is what made
		// "0 of 0 produced atom(s)" -- reported as "this run produced no
		// candidate atom" -- indistinguishable from two atoms both refused.
		// Rung 14 reported atoms_registered:0 for a run that produced two
		// leaves, and no part of the record said which rule had excluded them.
		if role := classifyDeclaration(atoms[name]); !role.Registrable {
			if !role.InScope() {
				continue
			}
			refused = append(refused, registrationRecord{
				Name:       name,
				SkipReason: "this leaf is not a registry candidate: " + role.Refusal,
			})
			continue
		}
		// PIPE-151bg: RegisteredUnits must be a subset of VerifiedUnits, and
		// a nil map used to DISABLE this gate rather than close it — rung
		// 156 registered atoms disjoint from the verified set that way.
		if !verified[name] {
			refused = append(refused, registrationRecord{
				Name:       name,
				SkipReason: "this exact atom has no successful direct verification in this run's newest verification evidence",
			})
			continue
		}
		candidates = append(candidates, registrationCandidate{function: atoms[name]})
	}
	registered := execution.prepareAndPersistRegistrations(
		ctx, scope, worktree, candidates, registry)
	return append(refused, registered...)
}

// backfillHistoricalAtomImplementations binds pre-migration documentation to
// source already retained in the same project. This is intentionally
// conservative: both the normalized documentation identity and exact contract
// hash must match. A source artifact is never inferred from a friendly name.
func (execution *AgentExecution) backfillHistoricalAtomImplementations(
	ctx context.Context,
	scope agentScope,
) {
	if execution == nil || execution.repositories == nil || scope.projectID.IsZero() {
		return
	}
	documented, err := execution.repositories.
		ListAtomDocumentationDiscoveryTextByProject(ctx, scope.projectID)
	if err != nil || len(documented) == 0 {
		return
	}
	implementations, err := execution.repositories.
		ListAtomImplementationsByProject(ctx, scope.projectID)
	if err != nil {
		return
	}
	present := make(map[string]bool, len(implementations))
	for _, implementation := range implementations {
		present[implementation.DocumentationRevisionID.String()] = true
	}
	if len(present) < len(documented) {
		artifacts, listErr := execution.repositories.ListProducedFiles(ctx, scope.projectID, 0)
		if listErr == nil {
			sources := indexReusableFunctionSources(artifacts)
			for _, documentation := range documented {
				if present[documentation.RevisionID] {
					continue
				}
				var match *reusableFunctionSource
				for index := range sources[documentation.NormalizedInputHash] {
					candidate := &sources[documentation.NormalizedInputHash][index]
					if candidate.contractHash == documentation.ContractHash {
						match = candidate
						break
					}
				}
				if match == nil {
					continue
				}
				revisionID, parseErr := atomdoc.ParseDocumentationRevisionID(documentation.RevisionID)
				artifactID, artifactErr := domain.ParseArtifactID(match.artifactID)
				if parseErr != nil || artifactErr != nil {
					continue
				}
				if _, recordErr := execution.repositories.RecordAtomImplementation(ctx,
					storage.RecordAtomImplementation{
						ProjectID: scope.projectID, DocumentationRevisionID: revisionID,
						SourceArtifactID: artifactID, DeclarationName: match.name,
						Language: "go", Implementation: match.source,
					}); recordErr != nil {
					continue
				}
				revision, readErr := execution.repositories.GetAtomDocumentationRevision(ctx, revisionID)
				if readErr == nil {
					execution.ensureAtomSourceName(ctx, scope, revision, producedFunction{
						Name: match.name, File: match.path,
					})
				}
			}
		}
	}

	// Migration 45 likewise cannot derive structural facts in SQL. Reconcile
	// every exact implementation row through the same conservative evaluator;
	// unsupported declarations remain visible as a gap rather than receiving
	// invented favorable facts.
	implementations, err = execution.repositories.ListAtomImplementationsByProject(ctx, scope.projectID)
	if err != nil {
		return
	}
	contracts, err := execution.repositories.ListAtomSemanticContractsByProject(ctx, scope.projectID)
	if err != nil {
		return
	}
	contractPresent := make(map[string]bool, len(contracts))
	for _, contract := range contracts {
		contractPresent[contract.DocumentationRevisionID.String()] = true
	}
	for _, implementation := range implementations {
		if contractPresent[implementation.DocumentationRevisionID.String()] {
			continue
		}
		function, parseErr := producedFunctionFromStoredImplementation(implementation)
		if parseErr != nil {
			continue
		}
		revision, readErr := execution.repositories.GetAtomDocumentationRevision(
			ctx, implementation.DocumentationRevisionID)
		if readErr != nil {
			continue
		}
		_, _ = execution.repositories.RecordAtomSemanticContract(ctx,
			storage.RecordAtomSemanticContract{
				DocumentationRevisionID: implementation.DocumentationRevisionID,
				ProjectID:               scope.projectID, SourceArtifactID: implementation.SourceArtifactID,
				ImplementationHash: implementation.ImplementationHash,
				Facts:              semanticFactsForFunction(function, revision.Document),
			})
	}
}

func producedFunctionFromStoredImplementation(
	implementation storage.AtomImplementation,
) (producedFunction, error) {
	files := token.NewFileSet()
	tree, err := parser.ParseFile(files, "", "package atom\n"+implementation.Implementation,
		parser.SkipObjectResolution)
	if err != nil {
		return producedFunction{}, err
	}
	for _, declaration := range tree.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name == nil || function.Name.Name != implementation.DeclarationName {
			continue
		}
		results := fieldNames(function.Type.Results)
		receiverType, receiverPointer, _ := receiverDescription(function)
		// nil fields (PIPE-151p): a stored implementation is re-parsed on its
		// own, without the struct declarations that say what a receiver field
		// holds, so this path cannot resolve a field to a capability type and
		// keeps the conservative reading -- a method call through the receiver
		// is a receiver write. That is the pre-PIPE-151p behaviour exactly,
		// which is what keeps the stored path's classification identical to
		// the live-source path's for everything the live path also cannot
		// resolve.
		receiverReads, receiverWrites, receiverWriteUnknown := observedReceiverAccess(function, nil)
		externalImpure := callsAnythingImpure(function)
		produced := producedFunction{
			Name: function.Name.Name, Parameters: fieldNames(function.Type.Params),
			Results: results, Exported: ast.IsExported(function.Name.Name),
			ReceiverType: receiverType, ReceiverPointer: receiverPointer,
			ReceiverReads: receiverReads, ReceiverWrites: receiverWrites,
			ReceiverWriteUnknown: receiverWriteUnknown,
			Pure:                 !externalImpure && !receiverWrites && !receiverWriteUnknown,
			ControlDepth:         controlDepthOf(function),
			DispatchCases:        largestDispatchCaseCount(function),
			ExecutableLines: files.Position(function.End()).Line -
				files.Position(function.Pos()).Line + 1,
		}
		produced.Calls, produced.Branches, produced.LoopDepth = describeBody(
			function, map[string]bool{function.Name.Name: true}, nil)
		for _, result := range results {
			produced.ReturnsError = produced.ReturnsError || result == "error"
		}
		if externalImpure {
			produced.Effects = append(produced.Effects, "unclassified_external_call")
		}
		if receiverWrites || receiverWriteUnknown {
			kind := "write"
			if !receiverWrites {
				kind = "write-possible"
			}
			produced.Effects = append(produced.Effects,
				"receiver."+receiverType+"."+kind)
		}
		return produced, nil
	}
	return producedFunction{}, fmt.Errorf("stored declaration %s was not found", implementation.DeclarationName)
}

// registerVerifiedMolecules is StageMoleculeRegistration's performer
// (PIPE-049): atom-registration's own admission pipeline, run over every
// produced function that composes at least one other produced function
// (producedFunction.Calls is non-empty), "on the same terms" as an atom.
//
// The one addition PIPE-049 asks for is recorded here rather than in
// admitProducedDeclaration: dependencyBindingsForMolecule turns the
// composed function names into atomdoc.DependencyBinding entries, so the
// persisted revision names the atoms it composes as its parts, not merely
// that it composes something.
func (execution *AgentExecution) registerVerifiedMolecules(
	ctx context.Context,
	scope agentScope,
	worktree string,
	molecules map[string]producedFunction,
	registry map[atomdoc.ContractHash]storage.AtomDocumentationRevision,
	verified map[string]bool,
) []registrationRecord {
	names := sortedFunctionNames(molecules)
	candidates := make([]registrationCandidate, 0, len(names))
	var refused []registrationRecord
	for _, name := range names {
		function := molecules[name]
		// main is never asked to document itself, so it is not counted as
		// having failed to.
		//
		// atomsWithoutRegistrableDocumentation skips it outright, and rightly:
		// an entry point is not a thing a later task reuses, and Go allows
		// exactly one of it per program. Counting it here made every run report
		// a molecule that never reached the registry, for a declaration nothing
		// had ever asked about — "0 of 1 produced molecule(s) reached the
		// registry" on ladder rung 4, where the one molecule was main.
		// Same reasoning as registerVerifiedAtoms: an in-scope declaration the
		// registry declines leaves a record saying which rule declined it.
		if role := classifyDeclaration(function); !role.Registrable {
			if !role.InScope() {
				continue
			}
			refused = append(refused, registrationRecord{
				Name:       name,
				SkipReason: "this composition is not a registry candidate: " + role.Refusal,
			})
			continue
		}
		// PIPE-151bg: molecules had NO verification gate at all — rung 156
		// registered a molecule that molecule-verification never proved.
		// Same rule as atoms, same fail-closed nil behavior.
		if !verified[name] {
			refused = append(refused, registrationRecord{
				Name:       name,
				SkipReason: "this exact molecule has no successful direct verification in this run's newest verification evidence",
			})
			continue
		}
		candidates = append(candidates, registrationCandidate{
			function:     function,
			dependencies: dependencyBindingsForMolecule(function, scope),
		})
	}
	registered := execution.prepareAndPersistRegistrations(
		ctx, scope, worktree, candidates, registry)
	return append(refused, registered...)
}

// dependencyBindingsForMolecule renders a molecule's composed atoms as
// dependency bindings, deduplicated and sorted for a deterministic
// registered row. atomdoc.DependencyBinding requires a non-empty Version, so
// each binding is stamped with the repository revision this run built
// against -- the same value SourceRepositoryRevision carries -- rather than
// a meaningless placeholder.
func dependencyBindingsForMolecule(
	function producedFunction, scope agentScope,
) []atomdoc.DependencyBinding {
	version := scope.revision
	if version == "" {
		version = "unknown-revision"
	}
	calls := append([]string(nil), function.Calls...)
	sort.Strings(calls)
	bindings := make([]atomdoc.DependencyBinding, 0, len(calls))
	seen := map[string]bool{}
	for _, call := range calls {
		if call == "" || seen[call] {
			continue
		}
		seen[call] = true
		bindings = append(bindings, atomdoc.DependencyBinding{Name: call, Version: version})
	}
	return bindings
}

// prepareProducedDeclaration runs one produced function through
// internal/atomdoc's real admission pipeline and, on success, persists the
// result through storage.CreateAtomDocumentationRevision. It is the shared
// core registerVerifiedAtoms and registerVerifiedMolecules both call.
//
// Registration never invents an atom identity across runs by minting a
// fresh one every time: registry, read once by loadRegisteredContractIndex
// before this run registers anything, is consulted first. When the same
// exact contract hash is already registered, this declaration is admitted
// as a new revision of that SAME atom identity and version, so a rename or
// a re-verification of unchanged behaviour does not fork the registry's
// identity for something recall would otherwise recognise as the same
// contract. Only a genuinely new contract mints a fresh domain.AtomID.
// Resolving a stable identity by declared *name* (surviving a change of
// contract, the inverse case) is the separate atom-naming milestone
// (AGENTS.md "Atom Naming Style", M21-153..168) and is deliberately not
// reimplemented here.
//
// Every branch that does not register something sets SkipReason and returns
// rather than panicking or erroring the caller: a registration stage that
// cannot register one declaration must not stop the run, the same posture
// recallKnownAtoms's own storage reads already take.
func prepareProducedDeclaration(
	ctx context.Context,
	execution *AgentExecution,
	scope agentScope,
	worktree string,
	function producedFunction,
	dependencies []atomdoc.DependencyBinding,
	registry map[atomdoc.ContractHash]storage.AtomDocumentationRevision,
) preparedRegistration {
	record := registrationRecord{Name: function.Name}
	result := func() preparedRegistration {
		return preparedRegistration{record: record, function: function, worktree: worktree}
	}

	if execution == nil || execution.repositories == nil {
		record.SkipReason = "no repository is attached to this run, so nothing could be persisted"
		return result()
	}
	if execution.redactor == nil {
		record.SkipReason = "no redaction pipeline is attached to this run, so admission was refused rather than persisting unscrubbed content"
		return result()
	}
	if function.File == "" {
		record.SkipReason = "the produced declaration carries no source file"
		return result()
	}

	fileSet := token.NewFileSet()
	tree, err := parser.ParseFile(
		fileSet, filepath.Join(worktree, function.File), nil, parser.ParseComments)
	if err != nil {
		record.SkipReason = "the produced source could not be parsed: " + err.Error()
		return result()
	}
	candidates, err := atomdoc.LocateAtomDeclarationCandidates(fileSet, tree)
	if err != nil {
		record.SkipReason = "the file's atom directive could not be located: " + err.Error()
		return result()
	}
	var candidate *atomdoc.SourceCandidate
	for index := range candidates {
		if candidates[index].Identifier == function.Name {
			candidate = &candidates[index]
			break
		}
	}
	if candidate == nil {
		record.SkipReason = "no //codeflux:atom schema-v1 documentation comment is attached to this declaration"
		return result()
	}

	contract := normalizeWantedContract(function)
	contractHash := recallkey.ComputeContractHash(contract)

	atomID, atomVersionNumber := resolveRegistrationIdentity(registry, contractHash)
	if atomID.IsZero() {
		minted, mintErr := domain.NewAtomID()
		if mintErr != nil {
			record.SkipReason = "an atom identity could not be minted: " + mintErr.Error()
			return result()
		}
		atomID = minted
		atomVersionNumber = 1
	}
	atomVersion, err := atomdoc.NewAtomVersionID(atomID, atomVersionNumber)
	if err != nil {
		record.SkipReason = "an atom-version identity could not be constructed: " + err.Error()
		return result()
	}

	admission, err := atomdoc.AdmitSourceAtomDocumentation(ctx, atomdoc.SourceAdmissionInput{
		Candidate:                *candidate,
		AtomID:                   atomID,
		AtomVersion:              atomVersion,
		SourceRepositoryRevision: scope.revision,
		ContractHash:             contractHash,
		DependencyBindings:       dependencies,
		RedactionPipeline:        execution.redactor,
	})
	if err != nil {
		record.SkipReason = "admission could not run: " + err.Error()
		return result()
	}
	if admission.Status != atomdoc.AdmissionStatusAdmitted || admission.Revision == nil {
		record.SkipReason = fmt.Sprintf(
			"documentation was rejected (%s): %s",
			admission.RejectionReason, admission.RejectionDetail)
		return result()
	}
	return preparedRegistration{record: record, function: function, worktree: worktree, revision: admission.Revision}
}

func (execution *AgentExecution) persistPreparedRegistration(
	ctx context.Context,
	scope agentScope,
	prepared preparedRegistration,
) registrationRecord {
	record := prepared.record
	if prepared.revision == nil {
		return record
	}
	implementation, err := execution.registrationImplementation(
		ctx, scope, prepared.worktree, prepared.function)
	if err != nil {
		record.SkipReason = "the exact sanitized implementation could not be bound to the registry: " + err.Error()
		return record
	}
	persisted, err := execution.repositories.CreateAtomDocumentationRevision(ctx,
		storage.CreateAtomDocumentationRevision{
			ProjectID: scope.projectID,
			Revision:  *prepared.revision,
		})
	if err != nil {
		record.SkipReason = "the registry row could not be persisted: " + err.Error()
		return record
	}
	implementation.DocumentationRevisionID = persisted.RevisionID
	record.File = prepared.function.File
	implementationRecord, err := execution.repositories.RecordAtomImplementation(ctx, implementation)
	if err != nil {
		_ = execution.repositories.InvalidateAtomDocumentationRevision(ctx,
			storage.InvalidateAtomDocumentationRevision{
				RevisionID: persisted.RevisionID,
				Reason:     "the admitted documentation could not be bound to its exact sanitized implementation: " + err.Error(),
			})
		record.SkipReason = "the implementation registry row could not be persisted: " + err.Error()
		return record
	}
	record.ImplementationHash = implementationRecord.ImplementationHash
	// CreateAtomDocumentationRevision may return an idempotent row projection
	// without rehydrating its separately stored fields. The just-admitted
	// revision is the authoritative complete document for this write.
	semanticFacts := semanticFactsForFunction(prepared.function, prepared.revision.Document)
	if _, err := execution.repositories.RecordAtomSemanticContract(ctx,
		storage.RecordAtomSemanticContract{
			DocumentationRevisionID: persisted.RevisionID,
			ProjectID:               scope.projectID,
			SourceArtifactID:        implementationRecord.SourceArtifactID,
			ImplementationHash:      implementationRecord.ImplementationHash,
			Facts:                   semanticFacts,
		}); err != nil {
		_ = execution.repositories.InvalidateAtomDocumentationRevision(ctx,
			storage.InvalidateAtomDocumentationRevision{
				RevisionID: persisted.RevisionID,
				Reason:     "the admitted documentation could not produce a valid semantic contract: " + err.Error(),
			})
		record.SkipReason = "the semantic contract could not be persisted: " + err.Error()
		return record
	}
	execution.ensureAtomSourceName(ctx, scope, persisted, prepared.function)
	// PIPE-056: mirror this admission into the memory-artifact substrate
	// retrieval.Service.RunPreWorkGate actually searches, so a later run's
	// recall stage can record an honest, gate-evaluated accept/reject through
	// the existing retrieval.RecordInfluence path. See
	// pipe056_atom_memory_bridge.go for why this is needed and what it does
	// and does not claim.
	execution.mirrorRegisteredAtomAsMemoryReference(ctx, scope, persisted, prepared.function.Name)

	record.Registered = true
	record.RevisionID = persisted.RevisionID.String()
	record.AtomID = persisted.AtomID.String()
	record.ContractHash = prepared.revision.ContractHash.String()
	return record
}

// registrationImplementation resolves the exact declaration from the
// sanitized source artifact already stored for this task. If an older focused
// caller reached registration without the ordinary tool-artifact path, the
// same redaction boundary records the source first. The registry never reads
// unredacted worktree bytes into atom_implementations.
func (execution *AgentExecution) registrationImplementation(
	ctx context.Context,
	scope agentScope,
	worktree string,
	function producedFunction,
) (storage.RecordAtomImplementation, error) {
	var artifacts []storage.Artifact
	if !scope.taskID.IsZero() {
		listed, err := execution.repositories.ListTaskArtifacts(ctx, scope.taskID)
		if err == nil {
			artifacts = listed
		}
	}
	for _, artifact := range artifacts {
		if filepath.ToSlash(artifact.Path) != filepath.ToSlash(function.File) ||
			artifact.MediaType != "text/x-go" {
			continue
		}
		implementation, err := declarationImplementation(artifact.Content, function.Name)
		if err == nil {
			return storage.RecordAtomImplementation{
				ProjectID: scope.projectID, SourceArtifactID: artifact.ID,
				DeclarationName: function.Name, Language: "go",
				Implementation: implementation,
			}, nil
		}
	}

	content, err := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(function.File)))
	if err != nil {
		return storage.RecordAtomImplementation{}, fmt.Errorf("read source file: %w", err)
	}
	sanitized := execution.redactForStorage(content)
	if len(sanitized) == 0 {
		return storage.RecordAtomImplementation{}, fmt.Errorf("redaction produced no persistable source")
	}
	implementation, err := declarationImplementation(sanitized, function.Name)
	if err != nil {
		return storage.RecordAtomImplementation{}, err
	}
	artifactInput := storage.RecordArtifact{
		ProjectID: scope.projectID, Type: "generated-source", Path: function.File, Content: sanitized,
		MediaType: "text/x-go", StorageClass: storage.ArtifactPermanentSemantic,
	}
	artifact, err := execution.repositories.RecordProducedArtifact(ctx, artifactInput)
	if err != nil {
		return storage.RecordAtomImplementation{}, fmt.Errorf("store source artifact: %w", err)
	}
	return storage.RecordAtomImplementation{
		ProjectID: scope.projectID, SourceArtifactID: artifact.ID,
		DeclarationName: function.Name, Language: "go",
		Implementation: implementation,
	}, nil
}

func declarationImplementation(content []byte, name string) (string, error) {
	files := token.NewFileSet()
	tree, err := parser.ParseFile(files, "", content, parser.SkipObjectResolution)
	if err != nil {
		return "", fmt.Errorf("parse sanitized source: %w", err)
	}
	for _, declaration := range tree.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name == nil || function.Name.Name != name {
			continue
		}
		start := files.Position(function.Type.Func).Offset
		end := files.Position(function.End()).Offset
		if start < 0 || end <= start || end > len(content) {
			return "", fmt.Errorf("implementation offsets are outside the stored source")
		}
		return string(content[start:end]), nil
	}
	return "", fmt.Errorf("declaration %s is absent from the stored source", name)
}

// ensureAtomSourceName records the declaration's stable readable identifier in
// the existing naming lane. Naming is best-effort and does not replace the
// implementation row: even a declaration whose name violates naming policy
// still has code and a documented purpose in the registry.
func (execution *AgentExecution) ensureAtomSourceName(
	ctx context.Context,
	scope agentScope,
	documentation storage.AtomDocumentationRevision,
	function producedFunction,
) {
	if _, err := execution.repositories.GetCurrentAtomName(ctx, documentation.AtomVersion); err == nil {
		return
	}
	runes := []rune(strings.TrimSpace(function.Name))
	if len(runes) == 0 {
		return
	}
	runes[0] = unicode.ToUpper(runes[0])
	canonical, err := atomname.NewCanonicalName(string(runes))
	if err != nil {
		return
	}
	semanticScope := filepath.ToSlash(filepath.Dir(function.File))
	if semanticScope == "." || semanticScope == "" {
		semanticScope = "repository-root"
	}
	namingScope, err := atomname.NewNamingScope(scope.projectID, semanticScope)
	if err != nil {
		return
	}
	rationale, err := atomname.NewNamingRationale(
		"An unrelated declaration with the same short source identifier",
		"This canonical name is bound to the admitted atom contract and semantic scope")
	if err != nil {
		return
	}
	record, err := atomname.NewAtomNameRecord(
		documentation.AtomID, documentation.AtomVersion, namingScope,
		canonical, rationale, 1, atomname.AtomNameRevisionID{},
		documentation.CreatedAt)
	if err != nil {
		return
	}
	_, _ = execution.repositories.CreateAtomNameRevision(ctx, record)
}

// prepareAndPersistRegistrations overlaps only the read/CPU-bound part of
// admission. SQLite persistence remains sorted and serial: concurrent writers
// cannot commit concurrently and would trade useful work for lock contention.
func (execution *AgentExecution) prepareAndPersistRegistrations(
	ctx context.Context,
	scope agentScope,
	worktree string,
	candidates []registrationCandidate,
	registry map[atomdoc.ContractHash]storage.AtomDocumentationRevision,
) []registrationRecord {
	prepared := prepareRegistrationsConcurrently(ctx, candidates,
		func(runCtx context.Context, candidate registrationCandidate) preparedRegistration {
			return prepareProducedDeclaration(runCtx, execution, scope, worktree,
				candidate.function, candidate.dependencies, registry)
		})
	records := make([]registrationRecord, len(prepared))
	for index := range prepared {
		records[index] = execution.persistPreparedRegistration(ctx, scope, prepared[index])
	}
	return records
}

func prepareRegistrationsConcurrently(
	ctx context.Context,
	candidates []registrationCandidate,
	prepare func(context.Context, registrationCandidate) preparedRegistration,
) []preparedRegistration {
	results := make([]preparedRegistration, len(candidates))
	workers := len(candidates)
	if workers > maximumRegistrationPreparationWorkers {
		workers = maximumRegistrationPreparationWorkers
	}
	if workers == 0 {
		return results
	}
	jobs := make(chan int)
	var wait sync.WaitGroup
	wait.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer wait.Done()
			for index := range jobs {
				results[index] = prepare(ctx, candidates[index])
			}
		}()
	}
	for index := range candidates {
		jobs <- index
	}
	close(jobs)
	wait.Wait()
	return results
}

// resolveRegistrationIdentity looks for an already-registered atom sharing
// contractHash exactly, so registering an unchanged contract again -- a
// rename, or a plain re-verification -- extends that atom's identity rather
// than forking a new one. A zero domain.AtomID return means none was found
// and the caller must mint a fresh one.
func resolveRegistrationIdentity(
	registry map[atomdoc.ContractHash]storage.AtomDocumentationRevision,
	hash atomdoc.ContractHash,
) (domain.AtomID, uint32) {
	if existing, found := registry[hash]; found {
		return existing.AtomID, existing.AtomVersion.Number()
	}
	return domain.AtomID{}, 0
}

// sortedFunctionNames returns a map's keys in a deterministic order, used
// throughout this file so two runs over identical input register in
// identical order and produce identical evidence ordering.
func sortedFunctionNames(functions map[string]producedFunction) []string {
	names := make([]string, 0, len(functions))
	for name := range functions {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// loadRegisteredContractIndex reads the atom registry "as it now stands"
// (PIPE-054's phrase): every currently admitted revision in this project,
// indexed by contract hash, first-admitted-wins. It is read once per
// recallKnownAtoms call, before this run registers anything of its own, so
// both the reuse-regret classification (PIPE-054/PIPE-055) and the
// cross-run atom-identity resolution (resolveRegistrationIdentity) see the
// registry as prior work left it -- not a registry this run's own writes
// have already started changing underneath it.
//
// A read failure or an unattached repository returns an empty index rather
// than propagating an error: a registry read that cannot run must not stop
// recall, matching every other storage read in this file's posture.
func loadRegisteredContractIndex(
	ctx context.Context, execution *AgentExecution, scope agentScope,
) map[atomdoc.ContractHash]storage.AtomDocumentationRevision {
	index := map[atomdoc.ContractHash]storage.AtomDocumentationRevision{}
	if execution == nil || execution.repositories == nil || scope.projectID.IsZero() {
		return index
	}
	revisions, err := execution.repositories.ListAtomDocumentationRevisionsByProject(
		ctx, scope.projectID, 500)
	if err != nil {
		return index
	}
	for _, revision := range revisions {
		if _, exists := index[revision.ContractHash]; !exists {
			index[revision.ContractHash] = revision
		}
	}
	return index
}

// currentAttemptBestEffort returns the pipeline attempt number this run's
// own ledger is, in practice, already writing under.
//
// recallKnownAtoms runs late in AgentExecution.Run (agent_execution.go),
// after many earlier stages of the same attempt have already been recorded
// through the pipelineLedger type there. storage.NextPipelineAttempt reads
// MAX(attempt)+1 for the task, so by the time this function is called it
// reads one past the attempt actually in progress -- subtracting one
// recovers it without needing the pipelineLedger value itself, which
// recallKnownAtoms's call site (agent_execution.go) does not pass in.
//
// This is a best-effort read, not a substitute for holding the ledger's own
// attempt number: a task with no rows recorded yet (a fixture calling
// recallKnownAtoms directly, never through Run) reads attempt one, which is
// also the correct default for that case. The narrow risk this cannot rule
// out -- a second run for the same task starting concurrently between the
// read this depends on and the write it makes -- is the same bounded risk
// storage.NextPipelineAttempt's own doc comment already accepts.
func currentAttemptBestEffort(
	ctx context.Context, repositories *storage.Repositories, taskID domain.TaskID,
) uint64 {
	if repositories == nil || taskID.IsZero() {
		return 1
	}
	next, err := repositories.NextPipelineAttempt(ctx, taskID)
	if err != nil || next <= 1 {
		return 1
	}
	return next - 1
}

// recordRegistrationStageResult writes StageAtomRegistration's or
// StageMoleculeRegistration's own pipeline_stage_records row directly
// through storage.RecordPipelineStageResult, rather than through the
// pipelineLedger type recallKnownAtoms's caller (agent_execution.go, not
// owned by this change) constructs and holds.
//
// This is a deliberate, narrow exception to this package's usual "the
// ledger is the only writer" shape, made because the alternative is that a
// registration stage which genuinely runs and genuinely writes registry
// rows would leave no ledger row of its own at all, reading identically to
// a stage nothing performs -- which AGENTS.md's own distinction between
// skipped and not-implemented says two different things must never read
// the same way. RecordPipelineStageResult's own INSERT is idempotent
// (`ON CONFLICT (task_id, attempt, stage_number) DO NOTHING`), so calling
// it here even if agent_execution.go is later restructured to also call it
// through the ledger is safe: whichever write happens first wins, and the
// second is a no-op rather than a conflicting second answer.
func recordRegistrationStageResult(
	ctx context.Context,
	execution *AgentExecution,
	scope agentScope,
	stage pipeline.Number,
	kind string,
	records []registrationRecord,
) {
	if execution == nil || execution.repositories == nil || scope.taskID.IsZero() {
		return
	}
	attempt := currentAttemptBestEffort(ctx, execution.repositories, scope.taskID)

	registered := 0
	var names []string
	skipReasons := map[string]int{}
	for _, record := range records {
		if record.Registered {
			registered++
			names = append(names, record.Name)
			continue
		}
		if record.SkipReason != "" {
			skipReasons[record.SkipReason]++
		}
	}
	sort.Strings(names)

	state := pipeline.StateSkipped
	var detail string
	switch {
	case len(records) == 0:
		detail = fmt.Sprintf("this run produced no candidate %s", kind)
	case registered > 0:
		state = pipeline.StateSatisfied
		detail = fmt.Sprintf("%d of %d produced %s(s) registered with schema-v1 documentation",
			registered, len(records), kind)
	default:
		detail = registrationSkipDetail(kind, len(records), skipReasons)
	}

	evidence := map[string]any{
		"candidates":   len(records),
		"registered":   names,
		"skip_reasons": skipReasons,
	}
	// A RUN THAT PRODUCED NO CANDIDATE HAS AN EXAMINED-EMPTY POPULATION, and
	// a run whose candidates were all refused established nothing. Both
	// record StateSkipped, and until now both reached the skip audit carrying
	// no authority at all -- so the audit could not tell "there was nothing
	// here" from "three atoms were refused for reasons the evidence names"
	// (PIPE-163g's Authorized predicate judges exactly this shape). Only the
	// first is a mechanically established empty population; the refusals keep
	// their reasons and stay unauthorized, which is the honest reading.
	if len(records) == 0 {
		evidence["skip_authority"] = "mechanically-established-empty-population"
		evidence["population"] = "produced " + kind + " declarations eligible for registration"
		evidence["established_by"] = "atom/molecule classification of this run's own parsed produced source"
	}
	// Evidence is passed through storage.RecordPipelineStage as map[string]any
	// and marshalled there; json.Marshal is called here only to fail fast
	// (and skip the write) if this evidence ever stopped being JSON-safe,
	// rather than let a malformed row reach the ledger's own storage layer.
	if _, marshalErr := json.Marshal(evidence); marshalErr != nil {
		return
	}

	_, _ = execution.repositories.RecordPipelineStageResult(ctx, storage.RecordPipelineStage{
		TaskID:         scope.taskID,
		Attempt:        attempt,
		Stage:          stage,
		State:          state,
		DetailRedacted: detail,
		Evidence:       evidence,
		StartedAt:      time.Now(),
		Decision:       stageDecisionTelemetry(stage, state, detail, evidence, ""),
	})
}

// registrationSkipDetail names the actual refusals when nothing registered.
//
// PIPE-151cn: rung 6's ledger said "0 of 3 carried schema-v1 documentation"
// while every atom carried valid docs — the real reasons (a sanitizer parse
// failure, the error-only effect policy, attempt-scoped verification) sat
// only in the evidence JSON, and the audit chased documentation shape for a
// defect that had nothing to do with documentation. The detail line is what
// the skip-audit and the run report surface, so it must carry the reasons
// themselves, deterministically ordered.
// Interface (PIPE-163l), stages 40 and 41.
//
// Population: this run's own produced declarations, split by the flow's own
// atom/molecule rule, each carried through the eligibility chain --
// classifyDeclaration for the role, the sanitizer bind for the documentation
// the registry can admit, and the verified map for whether this attempt's own
// verification held (registration is fail-closed, PIPE-151bg: an unverified
// atom is not admitted on a documentation match alone).
//
// Outputs: satisfied when anything registered; skipped otherwise, and the two
// skip shapes are deliberately distinguishable. A run that produced no
// candidate records typed empty-population authority, because the population
// was examined and was empty. A run whose candidates were refused records the
// refusals themselves and NO authority, because it established nothing --
// which is what stage 39's Authorized predicate reads (PIPE-163g/163h).
//
// The detail line carries the refusals, deterministically ordered, because it
// is what the skip audit and the run report surface: rung 6 read "0 of 3
// carried schema-v1 documentation" while every atom carried valid docs, and
// the real reasons sat only in the evidence JSON (PIPE-151cn).
func registrationSkipDetail(kind string, candidates int, skipReasons map[string]int) string {
	reasons := make([]string, 0, len(skipReasons))
	for reason := range skipReasons {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	parts := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		if count := skipReasons[reason]; count > 1 {
			parts = append(parts, fmt.Sprintf("%s (x%d)", reason, count))
		} else {
			parts = append(parts, reason)
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("0 of %d produced %s(s) registered, and no skip reason was recorded", candidates, kind)
	}
	return fmt.Sprintf("0 of %d produced %s(s) registered: %s",
		candidates, kind, strings.Join(parts, "; "))
}

// registerAndRecordProducedDeclarations is recallKnownAtoms's single call
// into this file's machinery (PIPE-048, PIPE-049): it splits this run's own
// produced functions into atoms and molecules using the flow's own
// definition -- producedFunction.Calls empty is an atom, non-empty composes
// -- registers each set, and writes each stage's own best-effort ledger row.
func (execution *AgentExecution) registerAndRecordProducedDeclarations(
	ctx context.Context,
	scope agentScope,
	worktree string,
	wanted map[string]producedFunction,
	registry map[atomdoc.ContractHash]storage.AtomDocumentationRevision,
	verifiedAtoms map[string]bool,
	verifiedMolecules map[string]bool,
) (atomRecords, moleculeRecords []registrationRecord) {
	atoms := map[string]producedFunction{}
	molecules := map[string]producedFunction{}
	for name, function := range wanted {
		if len(function.Calls) == 0 {
			atoms[name] = function
		} else {
			molecules[name] = function
		}
	}

	atomRecords = execution.registerVerifiedAtoms(ctx, scope, worktree, atoms, registry, verifiedAtoms)
	recordRegistrationStageResult(ctx, execution, scope, pipeline.StageAtomRegistration, "atom", atomRecords)

	moleculeRecords = execution.registerVerifiedMolecules(ctx, scope, worktree, molecules, registry, verifiedMolecules)
	recordRegistrationStageResult(ctx, execution, scope, pipeline.StageMoleculeRegistration, "molecule", moleculeRecords)

	return atomRecords, moleculeRecords
}
