package main

import (
	"sort"
	"strconv"
	"strings"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/web/frontend/atomcollection"
)

// atomCollectionAnswer is one coordinator answer about a repository's atoms.
type atomCollectionAnswer struct {
	Rows     []atomcollection.AtomRow
	Packages []string
	Revision string
	Dirty    bool
	Warnings []string
	Admitted uint32
	Refused  uint32
	// Collection is how many atoms the repository holds, whatever this answer
	// matched, so a searched answer can still say what it is a part of.
	Collection uint32
	// SearchQuery is the SQL this answer's search performed.
	SearchQuery string
	Truncated   bool
	// MappedAtoms is how many rows came from the CHECKOUT rather than from the
	// registry. It gates the revision line: a repository revision is a true
	// statement about declarations that revision contains, and says nothing
	// about an atom documented in SQLite whose declaration was never committed.
	MappedAtoms uint32
}

// projectAtomSymbols turns a symbol listing into atom rows.
//
// The listing is asked for with atoms_only, which returns both admitted atoms
// and declarations that carry the directive without admitting. Both are kept:
// a refused directive is the most useful thing this surface can show an
// author, and dropping it would leave them wondering why their atom never
// appeared.
func projectAtomSymbols(response *codefluxv1.ListCodeSymbolsResponse) atomCollectionAnswer {
	answer := atomCollectionAnswer{}
	revision := response.GetRevision()
	answer.Revision = revision.GetRevision()
	answer.Dirty = revision.GetDirty()
	for _, warning := range revision.GetWarnings() {
		if value := warning.GetValue(); value != "" {
			answer.Warnings = append(answer.Warnings, value)
		}
	}
	packages := map[string]struct{}{}
	for _, symbol := range response.GetSymbols() {
		row := atomcollection.AtomRow{
			Key:            symbol.GetKey(),
			Name:           symbol.GetName(),
			Kind:           symbol.GetKind(),
			Receiver:       symbol.GetReceiver(),
			ImportPath:     symbol.GetImportPath(),
			Path:           symbol.GetWorkspaceRelativePath(),
			Line:           symbol.GetLine(),
			Admitted:       symbol.GetAtom(),
			Problem:        symbol.GetAtomProblem(),
			MatchedName:    symbol.GetMatchedName(),
			MatchedPromise: symbol.GetMatchedPromise().GetValue(),
		}
		if row.Key == "" || row.Name == "" {
			// A row the inspector cannot ask about again is not drawn: every
			// action on this surface is keyed by that identity.
			continue
		}
		if !row.Admitted && strings.TrimSpace(row.Problem) == "" {
			// An ordinary declaration that never asked to be an atom belongs to
			// the code collection, not here. Only admitted atoms and directives
			// that failed to admit are this surface's subject.
			continue
		}
		if row.Admitted {
			answer.Admitted++
		} else {
			answer.Refused++
		}
		if row.ImportPath != "" {
			packages[row.ImportPath] = struct{}{}
		}
		answer.Rows = append(answer.Rows, row)
	}
	answer.Packages = make([]string, 0, len(packages))
	for importPath := range packages {
		answer.Packages = append(answer.Packages, importPath)
	}
	sort.Strings(answer.Packages)
	// Admitted atoms first, then by package and name, so the collection reads
	// the same way twice and the refused directives gather at the end where
	// they can be worked through.
	sort.SliceStable(answer.Rows, func(first, second int) bool {
		left, right := answer.Rows[first], answer.Rows[second]
		if left.Admitted != right.Admitted {
			return left.Admitted
		}
		if left.ImportPath != right.ImportPath {
			return left.ImportPath < right.ImportPath
		}
		return left.Name < right.Name
	})
	answer.Collection = response.GetTotalAtoms()
	answer.SearchQuery = response.GetSearchQuery()
	answer.Truncated = response.GetPage().GetHasMore()
	// Every row so far came from the checkout, which is what makes the
	// repository revision a true statement about them.
	answer.MappedAtoms = uint32(len(answer.Rows))
	return answer
}

// registeredAtomKeyPrefix marks a row that came from the project's registered
// catalog rather than from a declaration in the open checkout.
//
// The prefix is what keeps the two collections apart everywhere a key is used.
// A registered atom has no declaration to inspect, so the inspector must be
// able to tell before it asks: a key it forwarded to InspectCodeSymbol would
// come back not-found, and the surface would report a missing symbol for an
// atom that is present and correct.
const registeredAtomKeyPrefix = "registered:"

// isRegisteredAtomKey reports whether a selection names a registered atom.
func isRegisteredAtomKey(key string) bool {
	return strings.HasPrefix(key, registeredAtomKeyPrefix)
}

// appendRegisteredAtoms adds the project's registered atoms to a source
// listing.
//
// They are merged into one list rather than given a tab of their own because
// the question the page answers is "what atoms does this project have", and an
// answer split across two places is one a person has to assemble. What they
// are is carried on the row: the kind chip says the entry is registered, and
// the promise line is the documented purpose, which is the only thing a
// catalog entry has to show — it has no file and no line, because no file
// declares it.
func appendRegisteredAtoms(
	answer atomCollectionAnswer,
	response *codefluxv1.ListRegisteredAtomsResponse,
) atomCollectionAnswer {
	// One row per identity. A duplicate would render as a second row that
	// SELECTS AS THE FIRST -- the key is the identity, and the detail lookup
	// takes the first match -- so a person clicking the second row is shown the
	// first row's documentation and has no way to tell. The server collapses
	// its own duplicates now; this refuses to render one regardless, because a
	// list must not contain two controls that do the same thing while
	// promising different things.
	seen := make(map[string]bool, len(response.GetAtoms()))
	for _, atom := range response.GetAtoms() {
		identity := atom.GetAtomId()
		if identity == "" || seen[identity] {
			continue
		}
		seen[identity] = true
		row := atomcollection.AtomRow{
			Key:            registeredAtomKeyPrefix + identity,
			Name:           atom.GetName(),
			Identity:       identity,
			Kind:           "registered",
			Admitted:       true,
			MatchedPromise: atom.GetPurpose(),
			RevisionCount:  atom.GetRevisionCount(),
		}
		// An atom documented but never named is titled by what it was DECLARED
		// as, and still said to be unnamed. Those are different states and only
		// one of them is a naming, so the row carries the difference rather
		// than letting either sit silently where the other belongs.
		//
		// Falling back to the identity is the last resort and not the first.
		// The naming lane does not run, so every registered atom is unnamed,
		// and titling them all by identity turned the page into a wall of
		// UUIDs describing functions that have perfectly good names in the
		// source they were extracted from.
		if row.Name == "" {
			row.Name = atom.GetDeclarationName()
			row.Unnamed = true
		}
		if row.Name == "" {
			row.Name = identity
		}
		answer.Rows = append(answer.Rows, row)
		answer.Admitted++
	}
	answer.Collection += response.GetTotalRegistered()
	if response.GetPage().GetHasMore() {
		answer.Truncated = true
	}
	return answer
}

// registeredAtomDetail builds what is known about a registered atom from the
// listing already in hand.
//
// The catalog's documented purpose is the one field this surface can honestly
// show: the rest of the schema is persisted and is not carried on the listing,
// and inventing empty sections would make a documented atom look undocumented.
func registeredAtomDetail(answer atomCollectionAnswer, key string) atomcollection.AtomDetail {
	for _, row := range answer.Rows {
		if row.Key != key {
			continue
		}
		detail := atomcollection.AtomDetail{Row: row, OpeningSentence: row.MatchedPromise}
		if promise := strings.TrimSpace(row.MatchedPromise); promise != "" {
			detail.Fields = []atomcollection.AtomField{{Label: "Purpose", Text: promise}}
		}
		return detail
	}
	return atomcollection.AtomDetail{Row: atomcollection.AtomRow{Key: key, Admitted: true}}
}

// filterAtomRows applies the search, the package filter, and the refused
// toggle in the browser.
//
// The coordinator's own search matches declaration names; this one also
// matches the package and the receiver, because "every atom on this type" and
// "every atom in this package" are the two questions people actually arrive
// with.
func filterAtomRows(
	rows []atomcollection.AtomRow,
	search, importPath string,
	showRefused bool,
) []atomcollection.AtomRow {
	needle := strings.ToLower(strings.TrimSpace(search))
	result := make([]atomcollection.AtomRow, 0, len(rows))
	for _, row := range rows {
		if !row.Admitted && !showRefused {
			continue
		}
		if importPath != "" && row.ImportPath != importPath {
			continue
		}
		if needle != "" && !matchesAtomSearch(row, needle) {
			continue
		}
		result = append(result, row)
	}
	return result
}

func matchesAtomSearch(row atomcollection.AtomRow, needle string) bool {
	for _, field := range []string{row.Name, row.Receiver, row.ImportPath, row.Path} {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	return false
}

// projectAtomDetail reads one declaration into the inspector's shape.
func projectAtomDetail(response *codefluxv1.InspectCodeSymbolResponse) atomcollection.AtomDetail {
	symbol := response.GetSymbol()
	detail := atomcollection.AtomDetail{
		Row: atomcollection.AtomRow{
			Key:        symbol.GetKey(),
			Name:       symbol.GetName(),
			Kind:       symbol.GetKind(),
			Receiver:   symbol.GetReceiver(),
			ImportPath: symbol.GetImportPath(),
			Path:       symbol.GetWorkspaceRelativePath(),
			Line:       symbol.GetLine(),
			Admitted:   symbol.GetAtom(),
			Problem:    symbol.GetAtomProblem(),
		},
		Signature:        response.GetSignature().GetValue(),
		OpeningSentence:  response.GetAtomOpeningSentence(),
		SchemaVersion:    response.GetAtomSchemaVersion(),
		Implements:       response.GetImplements(),
		ImplementedBy:    response.GetImplementedBy(),
		Source:           response.GetSource().GetValue(),
		SourceStartLine:  response.GetSourceStartLine(),
		SourceTruncated:  response.GetSourceTruncated(),
		NamingChecked:    response.GetNamingChecked(),
		NamingFinding:    response.GetNamingFinding().GetValue(),
		DocumentedFields: response.GetDocumentedFields(),
		MissingFields:    response.GetMissingFields(),
		AccessQuery:      response.GetAccessQuery(),
		IndexSchema:      response.GetIndexSchema(),
	}
	if structure := response.GetStructure(); structure.GetMeasured() {
		detail.Structure = atomcollection.Structure{
			Measured:   true,
			TimeBound:  structure.GetTimeBound(),
			SpaceClaim: structure.GetSpaceClaim(),
			LoopDepth:  structure.GetLoopDepth(),
			Branches:   structure.GetBranches(),
			Pure:       structure.GetPure(),
		}
	}
	for _, line := range response.GetDocumentation() {
		detail.Documentation = append(detail.Documentation, line.GetValue())
	}
	for _, field := range response.GetAtomFields() {
		entry := atomcollection.AtomField{
			Label: field.GetLabel(), Text: unwrapDocumentationProse(field.GetText().GetValue()),
		}
		for _, item := range field.GetItems() {
			entry.Items = append(entry.Items, item.GetValue())
		}
		detail.Fields = append(detail.Fields, entry)
	}
	detail.Callers = projectAtomReferences(response.GetCallers())
	detail.Callees = projectAtomReferences(response.GetCallees())
	detail.Tests = projectAtomReferences(response.GetTests())
	return detail
}

func projectAtomReferences(references []*codefluxv1.CodeSymbolReferenceView) []atomcollection.Reference {
	if len(references) == 0 {
		return nil
	}
	result := make([]atomcollection.Reference, 0, len(references))
	for _, reference := range references {
		result = append(result, atomcollection.Reference{
			Name: reference.GetName(),
			Path: reference.GetWorkspaceRelativePath(),
			Line: reference.GetLine(),
		})
	}
	return result
}

// unwrapDocumentationProse rejoins lines the author wrapped in the source.
//
// Atom documentation is written inside a Go comment wrapped near column 72, so
// rendering it with the source line breaks intact produced a ragged column
// that broke mid-sentence at whatever width the author's editor used. A blank
// line is a paragraph the author meant; a single line break is not.
func unwrapDocumentationProse(text string) string {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	paragraphs := strings.Split(normalized, "\n\n")
	rejoined := make([]string, 0, len(paragraphs))
	for _, paragraph := range paragraphs {
		fields := strings.Fields(paragraph)
		if len(fields) == 0 {
			continue
		}
		rejoined = append(rejoined, strings.Join(fields, " "))
	}
	return strings.Join(rejoined, "\n\n")
}

// registeredAtomIdentity recovers the atom identity from a selection key.
func registeredAtomIdentity(key string) string {
	return strings.TrimPrefix(key, registeredAtomKeyPrefix)
}

// inspectedRegisteredAtomDetail is a registered atom read whole.
//
// It replaces a detail pane that showed one documented field of nineteen and
// three empty labels under "Where it lives" -- for an atom that has no file,
// no package and no declaration to name. The other eighteen fields were
// persisted the whole time and no surface could reach them.
//
// The row is still the source of the heading, the kind and the unnamed state,
// because those are what the list already established and re-deriving them
// from a second answer is how two surfaces come to disagree about one atom.
func inspectedRegisteredAtomDetail(
	answer atomCollectionAnswer,
	key string,
	response *codefluxv1.InspectRegisteredAtomResponse,
) atomcollection.AtomDetail {
	detail := registeredAtomDetail(answer, key)
	if response == nil {
		return detail
	}
	if name := response.GetAtom().GetName(); name != "" {
		detail.Row.Name = name
		detail.Row.Unnamed = false
	}
	detail.SchemaVersion = response.GetAtom().GetSchemaVersion()
	if purpose := response.GetAtom().GetPurpose(); purpose != "" {
		detail.OpeningSentence = purpose
		detail.Row.MatchedPromise = purpose
	}
	// The whole document, in canonical order, replacing the single Purpose the
	// listing carried.
	fields := response.GetFields()
	if len(fields) > 0 {
		detail.Fields = make([]atomcollection.AtomField, 0, len(fields))
		for _, field := range fields {
			detail.Fields = append(detail.Fields, atomcollection.AtomField{
				Label: field.GetLabel(),
				// A field the author declared inapplicable keeps its stated
				// reason. "Effects: none, this atom is pure" is a claim, and
				// rendering it as blank would turn it into silence.
				Text:  registeredFieldText(field),
				Items: field.GetItems(),
			})
		}
	}
	detail.Provenance = registeredAtomProvenanceFields(response.GetDocumentation())
	if implementation := response.GetImplementation(); implementation != nil {
		detail.Source = implementation.GetSource().GetValue()
		detail.SourceStartLine = 1
		if detail.Row.Name == "" || detail.Row.Unnamed {
			detail.Row.Name = implementation.GetDeclarationName()
			detail.Row.Unnamed = detail.Row.Name == ""
		}
	}
	return detail
}

// registeredFieldText renders one field's prose, or the reason it has none.
func registeredFieldText(field *codefluxv1.AtomDocumentationFieldView) string {
	if field.GetNone() {
		if reason := strings.TrimSpace(field.GetReason()); reason != "" {
			return "None: " + reason
		}
		return "None."
	}
	return field.GetText()
}

// registeredAtomProvenanceFields is where the documentation came from.
//
// A registered atom has no file and no line, so this is the location it
// actually has: the repository revision its comment was read at, how it was
// authored, and the hashes that make it addressable. Every one of these was
// already in the database and shown nowhere.
func registeredAtomProvenanceFields(
	provenance *codefluxv1.AtomDocumentationProvenance,
) []atomcollection.AtomField {
	if provenance == nil {
		return nil
	}
	fields := make([]atomcollection.AtomField, 0, 8)
	add := func(label, value string) {
		if strings.TrimSpace(value) != "" {
			fields = append(fields, atomcollection.AtomField{Label: label, Text: value})
		}
	}
	add("Authoring", provenance.GetAuthoring())
	add("Schema version", schemaVersionText(provenance.GetSchemaVersion()))
	add("Read at repository revision", provenance.GetSourceRepositoryRevision())
	add("Atom version", provenance.GetAtomVersion())
	add("Documentation revision", provenance.GetRevisionId())
	add("Source comment hash", provenance.GetSourceCommentHash())
	add("Contract hash", provenance.GetContractHash())
	add("Validation status", provenance.GetValidationStatus())
	if created := provenance.GetCreatedAt(); created != nil {
		add("Documented at", created.AsTime().UTC().Format(time.RFC3339))
	}
	if count := provenance.GetRevisionCount(); count > 1 {
		add("Revisions", strconv.FormatUint(uint64(count), 10)+
			" admitted, of which this is the current one")
	}
	return fields
}

func schemaVersionText(version uint32) string {
	if version == 0 {
		return ""
	}
	return "v" + strconv.FormatUint(uint64(version), 10)
}
