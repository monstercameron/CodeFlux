package coordinator

import (
	"bufio"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const maximumRequiredPurePackages = 32

var (
	purePackagesBefore = regexp.MustCompile(`(?i)\b(?:at\s+least\s+|a\s+minimum\s+of\s+|minimum\s+of\s+)?(a|one|two|three|four|five|six|seven|eight|nine|ten|first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth|[0-9]{1,3})\s+(?:separate\s+|independent\s+)?pure\s+packages?\b`)
	packagesMustBePure = regexp.MustCompile(`(?i)\b(a|one|two|three|four|five|six|seven|eight|nine|ten|first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth|[0-9]{1,3})\s+(?:separate\s+|independent\s+)?packages?\s+must\s+be\s+pure\b`)
)

var requirementNumber = map[string]int{
	"a": 1, "one": 1, "first": 1,
	"two": 2, "second": 2, "three": 3, "third": 3,
	"four": 4, "fourth": 4, "five": 5, "fifth": 5,
	"six": 6, "sixth": 6, "seven": 7, "seventh": 7,
	"eight": 8, "eighth": 8, "nine": 9, "ninth": 9,
	"ten": 10, "tenth": 10,
}

func requiredPurePackageMinimum(requirement string) int {
	minimum := 0
	for _, expression := range []*regexp.Regexp{purePackagesBefore, packagesMustBePure} {
		for _, match := range expression.FindAllStringSubmatch(requirement, -1) {
			value := requirementNumber[strings.ToLower(match[1])]
			if value == 0 {
				value, _ = strconv.Atoi(match[1])
			}
			if value > maximumRequiredPurePackages {
				value = maximumRequiredPurePackages
			}
			if value > minimum {
				minimum = value
			}
		}
	}
	return minimum
}

type purePackageInspection struct {
	required int
	pure     []string
	impure   map[string][]string
}

func (inspection purePackageInspection) held() bool {
	return len(inspection.pure) >= inspection.required
}

func (inspection purePackageInspection) evidence() map[string]any {
	return map[string]any{
		"required_pure_packages": inspection.required,
		"pure_packages":          inspection.pure,
		"impure_packages":        inspection.impure,
	}
}

func (inspection purePackageInspection) failureDetail() string {
	var impure []string
	for name, reasons := range inspection.impure {
		impure = append(impure, fmt.Sprintf("%s (%s)", name, strings.Join(reasons, ", ")))
	}
	sort.Strings(impure)
	return fmt.Sprintf(
		"the requirement asks for at least %d pure non-command package(s), but only %d qualify (%s); packages that reach outward: %s",
		inspection.required, len(inspection.pure), strings.Join(inspection.pure, ", "),
		strings.Join(impure, "; "))
}

var impurePackageImports = map[string]bool{
	"fmt": true, "os": true, "os/exec": true, "bufio": true,
	"log": true, "log/slog": true, "net": true, "net/http": true,
	"database/sql": true, "math/rand": true,
}

type inspectedPackage struct {
	name       string
	importPath string
	imports    []string
	reasons    []string
}

func inspectRequiredPurePackages(worktree, requirement string) (purePackageInspection, error) {
	inspection := purePackageInspection{
		required: requiredPurePackageMinimum(requirement),
		impure:   map[string][]string{},
	}
	if inspection.required == 0 {
		return inspection, nil
	}
	files, err := producedGoFiles(worktree)
	if err != nil {
		return inspection, err
	}
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		return inspection, err
	}
	modulePath, err := readModulePath(filepath.Join(moduleRoot, "go.mod"))
	if err != nil {
		return inspection, err
	}
	packages := map[string]*inspectedPackage{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		full := filepath.Join(worktree, file)
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), full, nil, parser.ImportsOnly)
		if parseErr != nil {
			return inspection, parseErr
		}
		if parsed.Name.Name == "main" {
			continue
		}
		directory := filepath.ToSlash(filepath.Dir(file))
		entry := packages[directory]
		if entry == nil {
			relative, relErr := filepath.Rel(moduleRoot, filepath.Dir(full))
			if relErr != nil {
				return inspection, relErr
			}
			entry = &inspectedPackage{name: directory, importPath: modulePath}
			if relative != "." {
				entry.importPath += "/" + filepath.ToSlash(relative)
			}
			packages[directory] = entry
		}
		for _, imported := range parsed.Imports {
			path, quoteErr := strconv.Unquote(imported.Path.Value)
			if quoteErr == nil {
				entry.imports = append(entry.imports, path)
			}
		}
	}
	byImport := map[string]*inspectedPackage{}
	for _, entry := range packages {
		byImport[entry.importPath] = entry
		for _, imported := range entry.imports {
			switch {
			case impurePackageImports[imported]:
				entry.reasons = append(entry.reasons, "imports "+imported)
			case strings.HasPrefix(imported, modulePath+"/") || imported == modulePath:
				// Propagated below once every produced package is indexed.
			default:
				leading, _, _ := strings.Cut(imported, "/")
				if strings.Contains(leading, ".") {
					entry.reasons = append(entry.reasons, "imports third-party "+imported)
				}
			}
		}
	}
	changed := true
	for changed {
		changed = false
		for _, entry := range packages {
			if len(entry.reasons) > 0 {
				continue
			}
			for _, imported := range entry.imports {
				dependency := byImport[imported]
				if dependency != nil && len(dependency.reasons) > 0 {
					entry.reasons = append(entry.reasons,
						"imports outward-reaching "+dependency.name)
					changed = true
					break
				}
			}
		}
	}
	for name, entry := range packages {
		if len(entry.reasons) == 0 {
			inspection.pure = append(inspection.pure, name)
			continue
		}
		sort.Strings(entry.reasons)
		inspection.impure[name] = entry.reasons
	}
	sort.Strings(inspection.pure)
	return inspection, nil
}

func readModulePath(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "module ") {
			path := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			if path != "" {
				return path, nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("go.mod declares no module path")
}

func purePackageInstruction(inspection purePackageInspection) string {
	return inspection.failureDetail() +
		". Keep input/output, formatting, operating-system access, and third-party calls in the command or an adapter package. A pure package may import another pure package."
}
