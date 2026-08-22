package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strings"
	"sync"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// producedCodeSet is every file ONE PROJECT has produced, one entry per path.
//
// /code used to render the canonical checkout at git HEAD. For a project whose
// code is written by agents that is the seed fixture and nothing else: carryOut
// starts a task and returns a worktree without ever calling AcceptTaskChange,
// so every task branch stays on the seed revision and the generated program is
// untracked working-tree state in a directory that is deleted afterwards. The
// page therefore showed two fixture files while the project had produced
// thousands, which is not a small inaccuracy -- it is the wrong subject.
//
// This is the right subject: the artifacts, scoped to the project that produced
// them, which docs/plan.md makes the authoritative record.
type producedCodeSet struct {
	files      []transport.CodeFileRecord
	fileByPath map[string]producedCodeFile
	totalAtoms uint32
	// revision is the produced set's own content identity: a digest over each
	// path's recorded content hash, in path order. These files were never
	// committed at a git revision, so naming HEAD here would attach a git
	// identity to content git has never seen; leaving the revision empty made
	// the listing describe nothing in particular. A digest over the set is
	// the honest middle: it moves exactly when the produced content moves and
	// claims nothing about git.
	revision string
}

// producedCodeFile is one produced path at its newest recorded content.
type producedCodeFile struct {
	record  transport.CodeFileRecord
	content []byte
}

// producedCodeCache memoises one project's produced set.
//
// Rebuilt when the project's artifact count moves, which is the cheapest signal
// that new files exist. Parsing two thousand files costs seconds, and a page
// that re-parsed them on every keystroke of the filter box would be unusable.
type producedCodeCache struct {
	mutex   sync.Mutex
	project domain.ProjectID
	count   int
	set     *producedCodeSet
}

func (cache *producedCodeCache) lookup(project domain.ProjectID, count int) *producedCodeSet {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if cache.set == nil || cache.project != project || cache.count != count {
		return nil
	}
	return cache.set
}

func (cache *producedCodeCache) store(
	project domain.ProjectID,
	count int,
	set *producedCodeSet,
) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	cache.project, cache.count, cache.set = project, count, set
}

// producedCode returns the project's produced files, built once and reused.
func (application *codeCollectionApplication) producedCode(
	ctx context.Context,
	repositoryID domain.RepositoryID,
) (*producedCodeSet, error) {
	if repositoryID.IsZero() {
		return nil, transport.ErrWorkspaceTargetNotFound
	}
	repository, err := application.repositories.GetRepository(ctx, repositoryID)
	if err != nil {
		return nil, translateWorkspaceError(err)
	}
	artifacts, err := application.repositories.ListProducedFiles(ctx, repository.ProjectID, 0)
	if err != nil {
		return nil, err
	}
	if set := application.producedCodeCache.lookup(repository.ProjectID, len(artifacts)); set != nil {
		return set, nil
	}
	set := buildProducedCodeSet(artifacts)
	application.producedCodeCache.store(repository.ProjectID, len(artifacts), set)
	return set, nil
}

// buildProducedCodeSet collapses a project's artifacts to one entry per path.
//
// Artifacts arrive newest first and a path is produced again on every revision
// of the file, so the first sighting of a path is its current content. Keeping
// every revision here would list the same file forty times, which is what the
// produced-work panel is for; this is the tree.
func buildProducedCodeSet(artifacts []storage.Artifact) *producedCodeSet {
	set := &producedCodeSet{fileByPath: make(map[string]producedCodeFile)}
	for _, artifact := range artifacts {
		// Artifact paths are recorded by whichever writer had them, so on
		// Windows they can carry backslashes. The listing and the reader must
		// agree on one form: a reader asks with forward slashes, so that is
		// what the map is keyed on. Without this the listing showed
		// reserve/funds.go while ReadCodeFile refused it.
		relative := strings.TrimSpace(strings.ReplaceAll(artifact.Path, "\\", "/"))
		if relative == "" {
			continue
		}
		if _, seen := set.fileByPath[relative]; seen {
			continue
		}
		record := transport.CodeFileRecord{
			Path: relative, Kind: producedFileKind(relative),
			// Every file here was written by a run rather than by a person,
			// which is exactly what this flag has always meant.
			Generated:  true,
			ImportPath: producedImportPath(relative),
		}
		symbols, atoms := countProducedDeclarations(relative, artifact.Content)
		record.SymbolCount, record.AtomCount = symbols, atoms
		set.totalAtoms += atoms
		set.fileByPath[relative] = producedCodeFile{record: record, content: artifact.Content}
	}
	set.files = make([]transport.CodeFileRecord, 0, len(set.fileByPath))
	for _, file := range set.fileByPath {
		set.files = append(set.files, file.record)
	}
	// Path order, so the tree a reader builds from it is stable between reads
	// rather than following the order files happened to be produced in.
	sort.Slice(set.files, func(first, second int) bool {
		return set.files[first].Path < set.files[second].Path
	})
	set.revision = producedSetRevision(artifacts)
	return set
}

// producedSetRevision digests the set's content identity from the artifacts'
// own recorded hashes, newest-wins per path matching how the set collapsed
// them. Sorted by path so the same tree always digests the same way.
func producedSetRevision(artifacts []storage.Artifact) string {
	newest := map[string]string{}
	for _, artifact := range artifacts {
		relative := strings.TrimSpace(artifact.Path)
		if relative == "" {
			continue
		}
		if _, seen := newest[relative]; seen {
			continue
		}
		newest[relative] = artifact.ContentHash
	}
	paths := make([]string, 0, len(newest))
	for relative := range newest {
		paths = append(paths, relative)
	}
	sort.Strings(paths)
	digest := sha256.New()
	for _, relative := range paths {
		digest.Write([]byte(relative))
		digest.Write([]byte{0})
		digest.Write([]byte(newest[relative]))
		digest.Write([]byte{0})
	}
	return "produced-" + hex.EncodeToString(digest.Sum(nil))
}

// producedFileKind names what a produced file is, in the mapper's vocabulary.
func producedFileKind(relative string) string {
	switch {
	case strings.HasSuffix(relative, "_test.go"):
		return "go_test"
	case strings.HasSuffix(relative, ".go"):
		return "go"
	case relative == "go.mod" || relative == "go.sum":
		return "module"
	default:
		extension := strings.TrimPrefix(path.Ext(relative), ".")
		if extension == "" {
			return "file"
		}
		return extension
	}
}

// producedImportPath is the directory a produced Go file sits in.
//
// It is the directory and not a resolved module path: nothing here has a module
// to resolve against, because the files were never assembled into a checkout,
// and inventing an import path would be inventing a fact.
func producedImportPath(relative string) string {
	if !strings.HasSuffix(relative, ".go") {
		return ""
	}
	directory := path.Dir(relative)
	if directory == "." {
		return ""
	}
	return directory
}

// countProducedDeclarations counts what one produced file declares.
func countProducedDeclarations(relative string, content []byte) (uint32, uint32) {
	file, fileSet := parseProducedGoFile(relative, content)
	if file == nil {
		return 0, 0
	}
	var symbols uint32
	for _, declaration := range file.Decls {
		switch typed := declaration.(type) {
		case *ast.FuncDecl:
			symbols++
		case *ast.GenDecl:
			symbols += uint32(len(typed.Specs))
		}
	}
	var atoms uint32
	if candidates, err := atomdoc.LocateAtomDeclarationCandidates(fileSet, file); err == nil {
		atoms = uint32(len(candidates))
	}
	return symbols, atoms
}

// parseProducedGoFile parses a produced file, or reports that it is not Go.
//
// A produced file that does not parse is common and is not an error: the ladder
// writes plenty that never compiled, and they are still what the run produced.
// They are listed, and they simply declare nothing.
func parseProducedGoFile(relative string, content []byte) (*ast.File, *token.FileSet) {
	if !strings.HasSuffix(relative, ".go") || len(content) == 0 {
		return nil, nil
	}
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, relative, content, parser.ParseComments)
	if err != nil {
		return nil, nil
	}
	return file, fileSet
}

// producedDeclarations lists what one produced file declares, in source order.
func producedDeclarations(relative string, content []byte) []transport.CodeSymbolRecord {
	file, fileSet := parseProducedGoFile(relative, content)
	if file == nil {
		return nil
	}
	atoms := map[string]bool{}
	if candidates, err := atomdoc.LocateAtomDeclarationCandidates(fileSet, file); err == nil {
		for _, candidate := range candidates {
			atoms[candidate.Identifier] = true
		}
	}
	importPath := producedImportPath(relative)
	var declared []transport.CodeSymbolRecord
	for _, declaration := range file.Decls {
		switch typed := declaration.(type) {
		case *ast.FuncDecl:
			declared = append(declared, producedSymbol(
				fileSet, relative, importPath, typed.Name.Name, "func",
				producedReceiver(typed), typed.Pos(), typed.Doc, atoms))
		case *ast.GenDecl:
			for _, spec := range typed.Specs {
				typeSpec, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				documentation := typeSpec.Doc
				if documentation == nil {
					documentation = typed.Doc
				}
				declared = append(declared, producedSymbol(
					fileSet, relative, importPath, typeSpec.Name.Name, "type",
					"", typeSpec.Pos(), documentation, atoms))
			}
		}
	}
	sort.SliceStable(declared, func(first, second int) bool {
		return declared[first].Line < declared[second].Line
	})
	return declared
}

// producedSymbol builds one declaration record.
func producedSymbol(
	fileSet *token.FileSet,
	relative string,
	importPath string,
	name string,
	kind string,
	receiver string,
	position token.Pos,
	documentation *ast.CommentGroup,
	atoms map[string]bool,
) transport.CodeSymbolRecord {
	return transport.CodeSymbolRecord{
		Key:        relative + ":" + name,
		Name:       name,
		Kind:       kind,
		Receiver:   receiver,
		ImportPath: importPath,
		Path:       relative,
		Line:       uint32(fileSet.Position(position).Line),
		Exported:   ast.IsExported(name),
		Atom:       atoms[name],
		Summary:    firstDocumentationSentence(documentation),
	}
}

// producedReceiver names what a method is declared on, and nothing for a
// plain function.
func producedReceiver(declaration *ast.FuncDecl) string {
	if declaration.Recv == nil || len(declaration.Recv.List) == 0 {
		return ""
	}
	var builder strings.Builder
	writeReceiverType(&builder, declaration.Recv.List[0].Type)
	return builder.String()
}

func writeReceiverType(builder *strings.Builder, expression ast.Expr) {
	switch typed := expression.(type) {
	case *ast.StarExpr:
		builder.WriteByte('*')
		writeReceiverType(builder, typed.X)
	case *ast.Ident:
		builder.WriteString(typed.Name)
	case *ast.IndexExpr:
		writeReceiverType(builder, typed.X)
	case *ast.IndexListExpr:
		writeReceiverType(builder, typed.X)
	}
}

// firstDocumentationSentence is the declaration's own first line, never
// generated. A declaration with no comment has no summary, which is a fact
// about the code rather than something to fill in.
func firstDocumentationSentence(documentation *ast.CommentGroup) string {
	if documentation == nil {
		return ""
	}
	for _, comment := range documentation.List {
		text := strings.TrimSpace(strings.TrimPrefix(
			strings.TrimPrefix(comment.Text, "//"), "/*"))
		text = strings.TrimSpace(strings.TrimSuffix(text, "*/"))
		if text == "" || strings.HasPrefix(text, "codeflux:") {
			continue
		}
		if sentence := strings.SplitN(text, ". ", 2); len(sentence) > 1 {
			return sentence[0] + "."
		}
		return text
	}
	return ""
}
