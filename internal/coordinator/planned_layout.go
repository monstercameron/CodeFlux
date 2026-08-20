package coordinator

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

// plannedLayout is the deterministic filesystem contract between planning and
// synthesis. The model chooses the architecture through the approved plan;
// this projection decides no behavior. It makes package ownership, source/test
// colocation, and every writable path concrete before generation begins.
type plannedLayout struct {
	Files []plannedLayoutFile
}

type plannedLayoutFile struct {
	Path     string
	Package  string
	Test     bool
	Guidance string
}

// unmaterializedPrerequisite returns the source scaffold which must be filled
// before target can be written. Tests depend on planned production source in
// their package. Production consumers depend only on earlier planned packages
// they actually import, so independent source atoms can still fan out.
func (layout plannedLayout) unmaterializedPrerequisite(
	worktree, target, proposed string,
) string {
	if strings.TrimSpace(proposed) == "" {
		return ""
	}
	target = filepath.ToSlash(filepath.Clean(filepath.FromSlash(target)))
	targetIndex := -1
	for index, file := range layout.Files {
		if file.Path == target {
			targetIndex = index
			break
		}
	}
	if targetIndex < 0 {
		return ""
	}
	targetFile := layout.Files[targetIndex]
	targetDirectory := filepath.ToSlash(filepath.Dir(targetFile.Path))
	imports := goImports(proposed)
	module := modulePathOf(worktree)
	for index, candidate := range layout.Files {
		if index >= targetIndex || candidate.Test || candidate.Path == target {
			continue
		}
		candidateDirectory := filepath.ToSlash(filepath.Dir(candidate.Path))
		depends := targetFile.Test && candidateDirectory == targetDirectory
		if !depends && module != "" && candidateDirectory != "." {
			_, depends = imports[module+"/"+candidateDirectory]
		}
		if depends && goFileIsPackageScaffold(filepath.Join(
			worktree, filepath.FromSlash(candidate.Path))) {
			return candidate.Path
		}
	}
	return ""
}

func goImports(source string) map[string]struct{} {
	imports := map[string]struct{}{}
	tree, err := parser.ParseFile(token.NewFileSet(), "proposed.go", source,
		parser.ImportsOnly)
	if err != nil {
		return imports
	}
	for _, declaration := range tree.Imports {
		path, err := strconv.Unquote(declaration.Path.Value)
		if err == nil {
			imports[path] = struct{}{}
		}
	}
	return imports
}

func modulePathOf(worktree string) string {
	contents, err := os.ReadFile(filepath.Join(worktree, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(contents), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" {
			return fields[1]
		}
	}
	return ""
}

func goFileIsPackageScaffold(path string) bool {
	// PackageClauseOnly deliberately leaves Decls empty for every file, so its
	// tree is discarded: it is a cheap proof that the package clause parses and
	// nothing more. The full parse below is what Decls is read from.
	if _, err := parser.ParseFile(
		token.NewFileSet(), path, nil, parser.PackageClauseOnly,
	); err != nil {
		return false
	}
	tree, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	return err == nil && len(tree.Decls) == 0
}

const fileResponsibilityMarker = "File responsibility: "

// materializePlannedLayout validates the planner's file map and creates every
// missing Go file with the correct package clause. All paths and package names
// are determined before the first write; a write failure removes only files
// this call created, so a partial scaffold never survives.
func materializePlannedLayout(
	worktree string, steps []agentloop.PlanStep,
) (plannedLayout, error) {
	guidance := map[string]string{}
	var paths []string
	for _, step := range steps {
		if step.Kind != agentloop.StepKindEdit && step.Kind != agentloop.StepKindPatch {
			continue
		}
		for _, raw := range step.ExpectedFiles {
			path, ok := agentloop.CanonicalPlanPath(raw)
			if !ok || !strings.HasSuffix(path, ".go") {
				return plannedLayout{}, fmt.Errorf("planned layout path %q is not canonical Go source", raw)
			}
			if _, duplicate := guidance[path]; duplicate {
				return plannedLayout{}, fmt.Errorf("planned layout path %q is owned by more than one step", path)
			}
			guidance[path] = plannedFileResponsibility(step.SummaryRedacted)
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return plannedLayout{}, fmt.Errorf("planned layout contains no writable Go file")
	}
	// Preserve the planner's validated dependency order. Alphabetically sorting
	// this list put cmd/ consumers ahead of reusable packages even when the
	// plan correctly ordered those packages first; Rung 18 then followed the
	// contradictory layout context, wrote the command first, and hallucinated
	// patches against dependency scaffolds that had not been implemented.

	packages := map[string]string{}
	for _, path := range paths {
		directory := filepath.ToSlash(filepath.Dir(path))
		if directory == "." {
			directory = ""
		}
		if _, known := packages[directory]; known {
			continue
		}
		name, err := packageForPlannedDirectory(worktree, directory, paths)
		if err != nil {
			return plannedLayout{}, err
		}
		packages[directory] = name
	}

	layout := plannedLayout{Files: make([]plannedLayoutFile, 0, len(paths))}
	var creates []plannedLayoutFile
	for _, path := range paths {
		directory := filepath.ToSlash(filepath.Dir(path))
		if directory == "." {
			directory = ""
		}
		file := plannedLayoutFile{
			Path: path, Package: packages[directory],
			Test: strings.HasSuffix(path, "_test.go"), Guidance: guidance[path],
		}
		layout.Files = append(layout.Files, file)
		if _, err := os.Stat(filepath.Join(worktree, filepath.FromSlash(path))); os.IsNotExist(err) {
			creates = append(creates, file)
		} else if err != nil {
			return plannedLayout{}, fmt.Errorf("inspect planned file %s: %w", path, err)
		}
	}

	created := make([]string, 0, len(creates))
	for _, file := range creates {
		absolute := filepath.Join(worktree, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
			removeCreatedLayoutFiles(created)
			return plannedLayout{}, fmt.Errorf("create planned directory for %s: %w", file.Path, err)
		}
		if err := os.WriteFile(absolute, []byte("package "+file.Package+"\n"), 0o644); err != nil {
			removeCreatedLayoutFiles(created)
			return plannedLayout{}, fmt.Errorf("create planned file %s: %w", file.Path, err)
		}
		created = append(created, absolute)
	}
	return layout, nil
}

func plannedFileResponsibility(summary string) string {
	if _, responsibility, found := strings.Cut(summary, fileResponsibilityMarker); found {
		return boundedPlanResponsibility(responsibility)
	}
	first, _, _ := strings.Cut(strings.TrimSpace(summary), "\n")
	return boundedPlanResponsibility(first)
}

func boundedPlanResponsibility(value string) string {
	const maximumResponsibilityBytes = 4096
	value = strings.TrimSpace(value)
	if len(value) > maximumResponsibilityBytes {
		value = value[:maximumResponsibilityBytes]
	}
	return value
}

func removeCreatedLayoutFiles(paths []string) {
	for index := len(paths) - 1; index >= 0; index-- {
		_ = os.Remove(paths[index])
	}
}

func packageForPlannedDirectory(
	worktree, directory string, planned []string,
) (string, error) {
	absolute := worktree
	if directory != "" {
		absolute = filepath.Join(worktree, filepath.FromSlash(directory))
	}
	if entries, err := os.ReadDir(absolute); err == nil {
		var testPackage string
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			path := filepath.Join(absolute, entry.Name())
			tree, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, parser.PackageClauseOnly)
			if parseErr != nil {
				return "", fmt.Errorf("read existing package for %s: %w", path, parseErr)
			}
			if strings.HasSuffix(entry.Name(), "_test.go") {
				if testPackage == "" {
					testPackage = strings.TrimSuffix(tree.Name.Name, "_test")
				}
				continue
			}
			return tree.Name.Name, nil
		}
		if testPackage != "" {
			return testPackage, nil
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("read planned directory %s: %w", absolute, err)
	}
	for _, path := range planned {
		plannedDirectory := filepath.ToSlash(filepath.Dir(path))
		if plannedDirectory == "." {
			plannedDirectory = ""
		}
		if plannedDirectory == directory && isCommandPath(path) {
			return "main", nil
		}
	}
	base := filepath.Base(filepath.FromSlash(directory))
	if directory == "" || base == "." {
		return "main", nil
	}
	return goPackageIdentifier(base), nil
}

func goPackageIdentifier(value string) string {
	var name strings.Builder
	for _, character := range value {
		if unicode.IsLetter(character) || character == '_' ||
			(name.Len() > 0 && unicode.IsDigit(character)) {
			name.WriteRune(character)
		}
	}
	if name.Len() == 0 || token.Lookup(name.String()).IsKeyword() {
		return "generated"
	}
	return name.String()
}

func (layout plannedLayout) contextItem() agentloop.RepositoryContextItem {
	var text strings.Builder
	text.WriteString("This is the deterministic file-layout contract derived from the approved plan. ")
	text.WriteString("Write each behavior only in these paths. Source and tests in one directory use the same package. The list is in dependency order: implement earlier reusable source before later consumers and tests. Every listed file must contain a complete, compiling contribution before validation.\n")
	for _, file := range layout.Files {
		kind := "source"
		if file.Test {
			kind = "test"
		}
		fmt.Fprintf(&text, "- %s: package %s, %s; %s\n",
			file.Path, file.Package, kind, file.Guidance)
	}
	return agentContextItem("deterministic-file-layout", strings.TrimSpace(text.String()))
}

// readyScaffoldContext names the dependency-ready initial writes explicitly.
// Merely saying that a longer list is in dependency order proved too weak:
// models repeatedly selected a command or test from the middle, correctly got
// refused by the write boundary, and exhausted a whole attempt before returning
// to the source the plan already put first. Independent reusable sources remain
// available together so this hint does not serialize atom construction.
func (layout plannedLayout) readyScaffoldContext(worktree string) agentloop.RepositoryContextItem {
	var reusable, commands, tests []string
	for _, file := range layout.Files {
		absolute := filepath.Join(worktree, filepath.FromSlash(file.Path))
		if !goFileIsPackageScaffold(absolute) {
			continue
		}
		switch {
		case file.Test:
			tests = append(tests, file.Path)
		case isCommandPath(file.Path):
			commands = append(commands, file.Path)
		default:
			reusable = append(reusable, file.Path)
		}
	}
	ready := reusable
	if len(ready) == 0 {
		ready = commands
	}
	if len(ready) == 0 {
		ready = tests
	}
	if len(ready) == 0 {
		return agentloop.RepositoryContextItem{}
	}
	return agentContextItem("dependency-ready-files",
		"The dependency-ready scaffold file(s) for the next whole-file write are: "+
			strings.Join(ready, ", ")+". Start with one of these exact paths. Do not write a later command or test scaffold first; the write boundary will refuse it until these sources are implemented.")
}

func (layout plannedLayout) evidence() []map[string]any {
	evidence := make([]map[string]any, 0, len(layout.Files))
	for _, file := range layout.Files {
		kind := "source"
		if file.Test {
			kind = "test"
		}
		evidence = append(evidence, map[string]any{
			"path": file.Path, "package": file.Package,
			"kind":           kind,
			"responsibility": file.Guidance,
		})
	}
	return evidence
}
