package coordinator

// Stage 64's real derivation (2026-08-24): rung 5 is the first rung whose
// produced tree declares serialization-tagged fields, which turned the
// stage's "not derived yet" skip unauthorized and blocked the evidence
// bundle — the same forcing function stage 44 met earlier today. Unlike the
// data model, the wire contract needs no model judgment at all: the
// produced structs' tags ARE the current surface, the worktree's HEAD
// version of each file is the previous one, and the diff is the
// declaration. For name-keyed formats (json/xml/yaml) the tag name is the
// wire identity — a field present under the same name in both versions is
// the same wire slot, an addition is purely additive, and a removal or
// rename is exactly the break ValidateCompatibility exists to refuse. A
// protobuf tag carries its own number and keeps it.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
)

// wireField is one serialization-tagged struct field: the struct it lives
// in, its wire name, and its wire number (protobuf) or zero (name-keyed).
type wireField struct {
	Message string
	Name    string
	Number  int
}

// wireNameFromTag reads one struct-tag literal and reports the field's wire
// identity, or ok=false when the field carries no serialization tag or is
// explicitly excluded (`json:"-"`).
func wireNameFromTag(tag, fallback string) (name string, number int, ok bool) {
	tag = strings.Trim(tag, "`")
	structTag := parseStructTag(tag)
	for _, key := range []string{"json", "xml", "yaml"} {
		value, present := structTag[key]
		if !present {
			continue
		}
		first := strings.Split(value, ",")[0]
		switch first {
		case "-":
			return "", 0, false
		case "":
			return fallback, 0, true
		default:
			return first, 0, true
		}
	}
	if value, present := structTag["protobuf"]; present {
		number := 0
		for _, part := range strings.Split(value, ",") {
			if parsed, err := strconv.Atoi(part); err == nil && parsed > 0 {
				number = parsed
				break
			}
		}
		if number > 0 {
			return fallback, number, true
		}
	}
	return "", 0, false
}

// parseStructTag splits a raw struct tag into key/value pairs, the same
// grammar reflect.StructTag reads.
func parseStructTag(tag string) map[string]string {
	values := map[string]string{}
	for tag != "" {
		tag = strings.TrimLeft(tag, " ")
		colon := strings.Index(tag, ":")
		if colon < 0 {
			break
		}
		key := tag[:colon]
		rest := tag[colon+1:]
		if !strings.HasPrefix(rest, `"`) {
			break
		}
		end := strings.Index(rest[1:], `"`)
		if end < 0 {
			break
		}
		values[key] = rest[1 : 1+end]
		tag = rest[end+2:]
	}
	return values
}

// wireFieldsInSource parses one Go file's source and collects every
// serialization-tagged field of every named struct.
func wireFieldsInSource(source []byte) ([]wireField, error) {
	parsed, err := parser.ParseFile(token.NewFileSet(), "wire.go", source, 0)
	if err != nil {
		return nil, err
	}
	var fields []wireField
	for _, declaration := range parsed.Decls {
		generic, isGeneric := declaration.(*ast.GenDecl)
		if !isGeneric || generic.Tok != token.TYPE {
			continue
		}
		for _, spec := range generic.Specs {
			typeSpec, isTypeSpec := spec.(*ast.TypeSpec)
			if !isTypeSpec {
				continue
			}
			structType, isStruct := typeSpec.Type.(*ast.StructType)
			if !isStruct {
				continue
			}
			for _, field := range structType.Fields.List {
				if field.Tag == nil || len(field.Names) == 0 {
					continue
				}
				for _, fieldName := range field.Names {
					name, number, ok := wireNameFromTag(
						field.Tag.Value, fieldName.Name)
					if !ok {
						continue
					}
					fields = append(fields, wireField{
						Message: typeSpec.Name.Name,
						Name:    name,
						Number:  number,
					})
				}
			}
		}
	}
	return fields, nil
}

// compatibilityFileSet is every produced Go file whose wire surface this run
// may have changed: the diff against the base revision when one is supplied,
// and `git status`' uncommitted view when the comparison is against HEAD.
func compatibilityFileSet(worktree, baseRevision string) ([]string, error) {
	if baseRevision == "HEAD" {
		return producedGoFiles(worktree)
	}
	changed := exec.Command("git", "diff", "--name-only", baseRevision)
	changed.Dir = worktree
	output, err := changed.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("the changed files could not be listed: %s",
			strings.TrimSpace(string(output)))
	}
	var files []string
	for _, line := range strings.Split(string(output), "\n") {
		path := strings.TrimSpace(line)
		if strings.HasSuffix(path, ".go") && !strings.HasPrefix(path, ".codeflux") {
			files = append(files, filepath.ToSlash(path))
		}
	}
	sort.Strings(files)
	return files, nil
}

// deriveCompatibilityDeclaration diffs the produced tree's wire contract
// against the base revision's version of each produced file. ok is false when
// the derivation could not be established (unreadable tree), never merely
// because the diff found a break — a found break is exactly what the
// declaration must carry.
//
// baseRevision is the revision each produced file's PREVIOUS wire surface is
// read from. Empty means HEAD, which is correct only while the run has
// committed nothing: the moment it commits to its own worktree HEAD becomes
// the run's own work, so the comparison is the new surface against itself and
// a committed rename reads as a purely additive change with no removal to
// report (PIPE-163j). The caller passes the task's own base revision, which
// is the same reference point change attribution uses.
func deriveCompatibilityDeclaration(
	worktree, baseRevision string,
) (pipeline.CompatibilityDeclaration, bool) {
	if strings.TrimSpace(baseRevision) == "" {
		baseRevision = "HEAD"
	}
	// The file set has the same blindness the revision did. producedGoFiles
	// reads `git status`, which sees uncommitted edits only, so a run that
	// committed to its own worktree enumerates NOTHING and derives an empty
	// surface -- the wire break disappears twice over. Against a real base
	// revision the changed set is the diff against it (PIPE-163j).
	files, err := compatibilityFileSet(worktree, baseRevision)
	if err != nil {
		return pipeline.CompatibilityDeclaration{}, false
	}
	entryKey := func(field wireField) string {
		return field.Message + "\x00" + field.Name
	}
	current := map[string]wireField{}
	previous := map[string]wireField{}
	for _, relative := range files {
		if strings.HasSuffix(relative, "_test.go") {
			continue
		}
		currentSource, readErr := os.ReadFile(
			filepath.Join(worktree, filepath.FromSlash(relative)))
		if readErr != nil {
			return pipeline.CompatibilityDeclaration{}, false
		}
		currentFields, parseErr := wireFieldsInSource(currentSource)
		if parseErr != nil {
			return pipeline.CompatibilityDeclaration{}, false
		}
		for _, field := range currentFields {
			current[entryKey(field)] = field
		}
		// The base version: absent from HEAD is a wholly new file, whose
		// fields are all purely additive.
		show := exec.Command("git", "show", baseRevision+":"+relative)
		show.Dir = worktree
		baseSource, showErr := show.Output()
		if showErr != nil {
			continue
		}
		baseFields, baseParseErr := wireFieldsInSource(baseSource)
		if baseParseErr != nil {
			// The base version existed but is not parseable Go; refusing
			// the whole derivation keeps the stricter unauthorized skip.
			return pipeline.CompatibilityDeclaration{}, false
		}
		for _, field := range baseFields {
			previous[entryKey(field)] = field
		}
	}
	// A name-keyed field present in both versions occupies one stable wire
	// slot; the constant 1 encodes "same slot" for formats without numbers,
	// while protobuf fields keep their real numbers on both sides.
	slotNumber := func(field wireField) int {
		if field.Number > 0 {
			return field.Number
		}
		return 1
	}
	var declaration pipeline.CompatibilityDeclaration
	keys := make([]string, 0, len(current))
	for key := range current {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		field := current[key]
		entry := pipeline.FieldSurfaceEntry{
			Message: field.Message, Field: field.Name,
			CurrentNumber: slotNumber(field),
		}
		if base, existed := previous[key]; existed {
			entry.PreviousNumber = slotNumber(base)
		}
		declaration.FieldSurface = append(declaration.FieldSurface, entry)
	}
	removed := make([]string, 0)
	for key := range previous {
		if _, still := current[key]; !still {
			removed = append(removed, key)
		}
	}
	sort.Strings(removed)
	for _, key := range removed {
		base := previous[key]
		declaration.FieldSurface = append(declaration.FieldSurface,
			pipeline.FieldSurfaceEntry{
				Message: base.Message, Field: base.Name,
				PreviousNumber: slotNumber(base), CurrentNumber: 0,
			})
	}
	return declaration, true
}
