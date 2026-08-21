package repair

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path"
	"slices"
	"strings"
)

type FileState struct {
	Content []byte
	Symlink bool
}
type EffectsInput struct {
	Patch         string
	Before, After map[string]FileState
}
type ObservedEffects struct {
	Writes                                             SurfaceSet
	ChangedLines                                       int
	PublicAPIChanged, SchemaChanged, DependencyChanged bool
	ChangedFiles, ChangedSymbols, ChangedAPIs          []string
}

func DeriveObservedEffects(input EffectsInput) (ObservedEffects, error) {
	paths, lines, err := diffPaths(input.Patch)
	if err != nil {
		return ObservedEffects{}, err
	}
	surfaces := []Surface{}
	result := ObservedEffects{ChangedLines: lines}
	seen := map[string]bool{}
	for _, raw := range paths {
		clean, err := safePatchPath(raw)
		if err != nil {
			return ObservedEffects{}, err
		}
		if seen[clean] {
			continue
		}
		seen[clean] = true
		before, beforeOK := input.Before[clean]
		after, afterOK := input.After[clean]
		if !beforeOK && !afterOK {
			return ObservedEffects{}, fmt.Errorf("%w: diff path %s has no mechanical file state", ErrInvalid, clean)
		}
		if before.Symlink || after.Symlink {
			return ObservedEffects{}, fmt.Errorf("%w: patch path %s is a symlink", ErrInvalid, clean)
		}
		if beforeOK && afterOK && string(before.Content) == string(after.Content) {
			return ObservedEffects{}, fmt.Errorf("%w: diff path %s is unchanged", ErrInvalid, clean)
		}
		pkg := packageFor(clean, after.Content)
		if pkg == "" {
			pkg = packageFor(clean, before.Content)
		}
		pkgSurface := Surface{Kind: SurfacePackage, Name: pkg}
		if pkg != "" {
			surfaces = append(surfaces, pkgSurface)
		}
		fileSurface := Surface{Kind: SurfaceFile, Name: clean}
		if pkg != "" {
			fileSurface.Parent = pkgSurface.Key()
		}
		surfaces = append(surfaces, fileSurface)
		result.ChangedFiles = append(result.ChangedFiles, clean)
		if strings.HasSuffix(clean, ".go") {
			symbols, apis, dependency, parseErr := goChanges(clean, before.Content, after.Content, fileSurface)
			if parseErr != nil {
				return ObservedEffects{}, parseErr
			}
			surfaces = append(surfaces, symbols...)
			surfaces = append(surfaces, apis...)
			for _, value := range symbols {
				result.ChangedSymbols = append(result.ChangedSymbols, value.Name)
			}
			for _, value := range apis {
				result.ChangedAPIs = append(result.ChangedAPIs, value.Name)
			}
			result.PublicAPIChanged = result.PublicAPIChanged || len(apis) > 0
			result.DependencyChanged = result.DependencyChanged || dependency
		}
		ext := strings.ToLower(path.Ext(clean))
		if ext == ".sql" {
			surfaces = append(surfaces, Surface{Kind: SurfaceSchema, Name: clean, Parent: fileSurface.Key()})
			result.SchemaChanged = true
		}
		if slices.Contains([]string{".json", ".yaml", ".yml", ".toml", ".ini"}, ext) {
			surfaces = append(surfaces, Surface{Kind: SurfaceConfigKey, Name: clean, Parent: fileSurface.Key()})
		}
		if path.Base(clean) == "go.mod" || path.Base(clean) == "go.sum" {
			result.DependencyChanged = true
		}
	}
	if len(seen) == 0 {
		return ObservedEffects{}, fmt.Errorf("%w: pathless or no-op diff", ErrInvalid)
	}
	result.Writes, err = NewSurfaceSet(uniqueSurfaces(surfaces)...)
	if err != nil {
		return ObservedEffects{}, err
	}
	result.ChangedFiles, _ = canonicalStrings(result.ChangedFiles)
	result.ChangedSymbols = uniqueSorted(result.ChangedSymbols)
	result.ChangedAPIs = uniqueSorted(result.ChangedAPIs)
	return result, nil
}

func diffPaths(patchText string) ([]string, int, error) {
	scanner := bufio.NewScanner(strings.NewReader(patchText))
	paths := []string{}
	changed := 0
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "+++ "):
			value := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
			if value != "/dev/null" {
				paths = append(paths, value)
			}
		case strings.HasPrefix(line, "--- "):
			value := strings.TrimSpace(strings.TrimPrefix(line, "--- "))
			if value != "/dev/null" {
				paths = append(paths, value)
			}
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			changed++
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			changed++
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, 0, err
	}
	if changed == 0 {
		return nil, 0, fmt.Errorf("%w: diff contains no changed lines", ErrInvalid)
	}
	return paths, changed, nil
}
func safePatchPath(value string) (string, error) {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return "", fmt.Errorf("%w: empty patch path", ErrInvalid)
	}
	value = fields[0]
	value = strings.ReplaceAll(value, "\\", "/")
	if strings.HasPrefix(value, "a/") || strings.HasPrefix(value, "b/") {
		value = value[2:]
	}
	clean := path.Clean(value)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) || strings.Contains(clean, "\x00") {
		return "", fmt.Errorf("%w: unsafe patch path %q", ErrInvalid, value)
	}
	return clean, nil
}
func packageFor(name string, content []byte) string {
	if !strings.HasSuffix(name, ".go") || len(content) == 0 {
		return path.Dir(name)
	}
	file, err := parser.ParseFile(token.NewFileSet(), name, content, parser.PackageClauseOnly)
	if err != nil {
		return path.Dir(name)
	}
	dir := path.Dir(name)
	if dir == "." {
		return file.Name.Name
	}
	return dir
}
func goChanges(name string, before, after []byte, file Surface) ([]Surface, []Surface, bool, error) {
	old, oldImports, err := goDeclarations(name, before)
	if err != nil && len(before) > 0 {
		return nil, nil, false, err
	}
	next, nextImports, err := goDeclarations(name, after)
	if err != nil && len(after) > 0 {
		return nil, nil, false, err
	}
	changed := map[string]bool{}
	for id, value := range old {
		if next[id] != value {
			changed[id] = true
		}
	}
	for id, value := range next {
		if old[id] != value {
			changed[id] = true
		}
	}
	symbols, apis := []Surface{}, []Surface{}
	for id := range changed {
		symbol := Surface{Kind: SurfaceSymbol, Name: id, Parent: file.Key()}
		symbols = append(symbols, symbol)
		if ast.IsExported(strings.TrimPrefix(id, "method:")) {
			apis = append(apis, Surface{Kind: SurfaceAPI, Name: id, Parent: symbol.Key()})
		}
	}
	return symbols, apis, !slices.Equal(oldImports, nextImports), nil
}
func goDeclarations(name string, content []byte) (map[string]string, []string, error) {
	result := map[string]string{}
	if len(content) == 0 {
		return result, nil, nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), name, content, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: parse changed Go file %s: %v", ErrInvalid, name, err)
	}
	for _, decl := range file.Decls {
		switch value := decl.(type) {
		case *ast.FuncDecl:
			id := value.Name.Name
			if value.Recv != nil {
				id = "method:" + id
			}
			result[id] = renderNode(value.Type)
		case *ast.GenDecl:
			for _, spec := range value.Specs {
				switch typed := spec.(type) {
				case *ast.TypeSpec:
					result[typed.Name.Name] = renderNode(typed.Type)
				case *ast.ValueSpec:
					for _, n := range typed.Names {
						result[n.Name] = renderNode(typed.Type)
					}
				}
			}
		}
	}
	imports := []string{}
	for _, item := range file.Imports {
		imports = append(imports, item.Path.Value)
	}
	slices.Sort(imports)
	return result, imports, nil
}
func renderNode(node ast.Node) string {
	var out bytes.Buffer
	_ = printer.Fprint(&out, token.NewFileSet(), node)
	return out.String()
}
func uniqueSurfaces(values []Surface) []Surface {
	seen := map[string]Surface{}
	for _, value := range values {
		seen[value.Key()] = value
	}
	out := make([]Surface, 0, len(seen))
	for _, value := range seen {
		out = append(out, value)
	}
	return out
}
func uniqueSorted(values []string) []string {
	set := map[string]bool{}
	for _, value := range values {
		set[value] = true
	}
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	slices.Sort(out)
	return out
}
