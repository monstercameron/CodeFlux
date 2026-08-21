package repair

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"path"
	"slices"
	"strings"
)

type ShapeFile struct {
	Path    string `json:"path"`
	Package string `json:"package"`
	Source  []byte `json:"-"`
}

type ShapeDependency struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

type ShapeInput struct {
	StagedHash    string
	Files         []ShapeFile
	BaselineFiles []ShapeFile
	Dependencies  []ShapeDependency
}

type ShapeFileProjection struct {
	Path         string   `json:"path"`
	Package      string   `json:"package"`
	SourceHash   string   `json:"source_hash"`
	ExportedAPIs []string `json:"exported_apis"`
	Symbols      []string `json:"symbols"`
}

type Shape struct {
	StagedHash     string                `json:"staged_hash"`
	Packages       []string              `json:"packages"`
	Files          []ShapeFileProjection `json:"files"`
	ChangedSymbols []string              `json:"changed_symbols"`
	Dependencies   []ShapeDependency     `json:"dependencies"`
	Hash           string                `json:"hash"`
}

func ProjectShape(input ShapeInput) (Shape, error) {
	if err := validateHash("staged hash", input.StagedHash); err != nil {
		return Shape{}, err
	}
	shape := Shape{StagedHash: input.StagedHash}
	packages := map[string]struct{}{}
	seenPaths := map[string]struct{}{}
	baseline := map[string]map[string]string{}
	for _, file := range input.BaselineFiles {
		clean := path.Clean(strings.ReplaceAll(file.Path, "\\", "/"))
		declarations, _, err := goDeclarations(clean, file.Source)
		if err != nil {
			return Shape{}, err
		}
		baseline[clean] = declarations
	}
	changedSymbols := map[string]bool{}
	for _, file := range input.Files {
		cleanPath := path.Clean(strings.ReplaceAll(file.Path, "\\", "/"))
		if cleanPath == "." || cleanPath == ".." || strings.HasPrefix(cleanPath, "../") || path.IsAbs(cleanPath) {
			return Shape{}, fmt.Errorf("%w: unsafe shape path %q", ErrInvalid, file.Path)
		}
		if _, exists := seenPaths[cleanPath]; exists {
			return Shape{}, fmt.Errorf("%w: duplicate shape path %q", ErrInvalid, cleanPath)
		}
		if err := validateID("package", file.Package); err != nil {
			return Shape{}, err
		}
		apis, symbols := []string{}, []string{}
		if strings.HasSuffix(cleanPath, ".go") {
			declarations, imports, parseErr := goDeclarations(cleanPath, file.Source)
			if parseErr != nil {
				return Shape{}, parseErr
			}
			for name, value := range declarations {
				qualified := cleanPath + "#" + name
				symbols = append(symbols, qualified)
				if ast.IsExported(strings.TrimPrefix(name, "method:")) {
					apis = append(apis, file.Package+"."+name)
				}
				if old, exists := baseline[cleanPath][name]; len(input.BaselineFiles) > 0 && (!exists || old != value) {
					changedSymbols[qualified] = true
				}
			}
			if len(input.BaselineFiles) > 0 {
				for name := range baseline[cleanPath] {
					if _, exists := declarations[name]; !exists {
						changedSymbols[cleanPath+"#"+name] = true
					}
				}
			}
			for _, dependency := range imports {
				shape.Dependencies = append(shape.Dependencies, ShapeDependency{From: file.Package, To: strings.Trim(dependency, "\""), Kind: "imports"})
			}
			slices.Sort(apis)
			slices.Sort(symbols)
		}
		normalized := strings.ReplaceAll(strings.ReplaceAll(string(file.Source), "\r\n", "\n"), "\r", "\n")
		digest := sha256.Sum256([]byte(normalized))
		shape.Files = append(shape.Files, ShapeFileProjection{cleanPath, file.Package, hex.EncodeToString(digest[:]), apis, symbols})
		seenPaths[cleanPath], packages[file.Package] = struct{}{}, struct{}{}
	}
	slices.SortFunc(shape.Files, func(a, b ShapeFileProjection) int { return strings.Compare(a.Path, b.Path) })
	for pkg := range packages {
		shape.Packages = append(shape.Packages, pkg)
	}
	slices.Sort(shape.Packages)
	var err error
	for symbol := range changedSymbols {
		shape.ChangedSymbols = append(shape.ChangedSymbols, symbol)
	}
	slices.Sort(shape.ChangedSymbols)
	shape.Dependencies = append(shape.Dependencies, input.Dependencies...)
	for _, edge := range shape.Dependencies {
		if validateID("dependency from", edge.From) != nil || validateID("dependency to", edge.To) != nil || validateID("dependency kind", edge.Kind) != nil || edge.From == edge.To {
			return Shape{}, fmt.Errorf("%w: malformed shape dependency", ErrInvalid)
		}
	}
	slices.SortFunc(shape.Dependencies, func(a, b ShapeDependency) int {
		return strings.Compare(a.From+"\x00"+a.To+"\x00"+a.Kind, b.From+"\x00"+b.To+"\x00"+b.Kind)
	})
	for i := 1; i < len(shape.Dependencies); i++ {
		if shape.Dependencies[i] == shape.Dependencies[i-1] {
			return Shape{}, fmt.Errorf("%w: duplicate dependency", ErrInvalid)
		}
	}
	withoutHash := shape
	withoutHash.Hash = ""
	shape.Hash, err = canonicalHash(withoutHash)
	return shape, err
}
