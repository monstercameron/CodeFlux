package transport

import (
	"context"
	"errors"
	"strings"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/atomcatalog"
	"codeflux.dev/codeflux/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// CodeCollectionService serves the directory of a repository's code.
//
// It is read-only by construction: the application behind it has no writing
// method to call. No response carries a declaration's body, because this is a
// directory of what the collection offers rather than an editor.
type CodeCollectionService struct {
	codefluxv1.UnimplementedCodeCollectionServiceServer
	application CodeCollectionApplication
}

// NewCodeCollectionService builds the service.
func NewCodeCollectionService(
	application CodeCollectionApplication,
) (*CodeCollectionService, error) {
	if application == nil {
		return nil, errors.New("code collection application is required")
	}
	return &CodeCollectionService{application: application}, nil
}

// ListCodePackages returns the packages the repository contains.
func (service *CodeCollectionService) ListCodePackages(
	ctx context.Context,
	request *codefluxv1.ListCodePackagesRequest,
) (*codefluxv1.ListCodePackagesResponse, error) {
	repositoryID, err := RepositoryIDFromProto(request.GetRepositoryId())
	if err != nil {
		return nil, &RequestValidationError{
			Field: "repository_id", Reason: "must be a repository identity",
		}
	}
	page, err := service.application.ListCodePackages(ctx, CodeCollectionQuery{
		RepositoryID: repositoryID,
		Search:       request.GetSearch(),
		Limit:        int(request.GetPage().GetLimit()),
	})
	if err != nil {
		return nil, mapCodeCollectionError(err, "the code collection could not be read")
	}
	views := make([]*codefluxv1.CodePackageView, 0, len(page.Packages))
	for _, record := range page.Packages {
		views = append(views, &codefluxv1.CodePackageView{
			ImportPath:    record.ImportPath,
			Name:          record.Name,
			ModulePath:    record.ModulePath,
			FileCount:     record.FileCount,
			TestFileCount: record.TestCount,
			SymbolCount:   record.SymbolCount,
			AtomCount:     record.AtomCount,
		})
	}
	return &codefluxv1.ListCodePackagesResponse{
		Revision:      codeCollectionRevisionToProto(page.Revision),
		Packages:      views,
		Page:          &codefluxv1.PageInfo{HasMore: page.Truncated},
		TotalPackages: page.TotalPackages,
		TotalSymbols:  page.TotalSymbols,
		TotalAtoms:    page.TotalAtoms,
	}, nil
}

// ListCodeSymbols returns the declarations matching a query.
func (service *CodeCollectionService) ListCodeSymbols(
	ctx context.Context,
	request *codefluxv1.ListCodeSymbolsRequest,
) (*codefluxv1.ListCodeSymbolsResponse, error) {
	repositoryID, err := RepositoryIDFromProto(request.GetRepositoryId())
	if err != nil {
		return nil, &RequestValidationError{
			Field: "repository_id", Reason: "must be a repository identity",
		}
	}
	page, err := service.application.ListCodeSymbols(ctx, CodeSymbolQuery{
		RepositoryID: repositoryID,
		ImportPath:   request.GetImportPath(),
		Search:       request.GetSearch(),
		ExportedOnly: request.GetExportedOnly(),
		AtomsOnly:    request.GetAtomsOnly(),
		Limit:        int(request.GetPage().GetLimit()),
	})
	if err != nil {
		return nil, mapCodeCollectionError(err, "the code collection could not be read")
	}
	views := make([]*codefluxv1.CodeSymbolView, 0, len(page.Symbols))
	for _, symbol := range page.Symbols {
		views = append(views, codeSymbolToProto(symbol))
	}
	return &codefluxv1.ListCodeSymbolsResponse{
		Revision:     codeCollectionRevisionToProto(page.Revision),
		Symbols:      views,
		Page:         &codefluxv1.PageInfo{HasMore: page.Truncated},
		TotalMatched: page.TotalMatched,
		TotalAtoms:   page.TotalAtoms,
		SearchQuery:  page.SearchQuery,
	}, nil
}

// InspectCodeSymbol returns one declaration read closely.
func (service *CodeCollectionService) InspectCodeSymbol(
	ctx context.Context,
	request *codefluxv1.InspectCodeSymbolRequest,
) (*codefluxv1.InspectCodeSymbolResponse, error) {
	repositoryID, err := RepositoryIDFromProto(request.GetRepositoryId())
	if err != nil {
		return nil, &RequestValidationError{
			Field: "repository_id", Reason: "must be a repository identity",
		}
	}
	if request.GetKey() == "" {
		return nil, &RequestValidationError{Field: "key", Reason: "must not be empty"}
	}
	detail, err := service.application.InspectCodeSymbol(ctx, CodeSymbolInspection{
		RepositoryID: repositoryID, Key: request.GetKey(),
	})
	if err != nil {
		return nil, mapCodeCollectionError(err, "the declaration could not be read")
	}
	fields := make([]*codefluxv1.CodeAtomFieldView, 0, len(detail.AtomFields))
	for _, field := range detail.AtomFields {
		fields = append(fields, &codefluxv1.CodeAtomFieldView{
			Label: field.Label,
			Text:  codeCollectionText(field.Text),
			Items: codeCollectionTexts(field.Items),
		})
	}
	return &codefluxv1.InspectCodeSymbolResponse{
		Revision:            codeCollectionRevisionToProto(detail.Revision),
		Symbol:              codeSymbolToProto(detail.Symbol),
		Signature:           codeCollectionText(detail.Signature),
		Documentation:       codeCollectionTexts(detail.Documentation),
		AtomOpeningSentence: detail.AtomOpeningSentence,
		AtomSchemaVersion:   detail.AtomSchemaVersion,
		AtomFields:          fields,
		Callers:             codeReferencesToProto(detail.Callers),
		Callees:             codeReferencesToProto(detail.Callees),
		Tests:               codeReferencesToProto(detail.Tests),
		Implements:          detail.Implements,
		ImplementedBy:       detail.ImplementedBy,
		Source:              codeCollectionText(detail.Source),
		SourceStartLine:     detail.SourceStartLine,
		SourceTruncated:     detail.SourceTruncated,
		NamingChecked:       detail.NamingChecked,
		NamingFinding:       codeCollectionText(detail.NamingFinding),
		DocumentedFields:    detail.DocumentedFields,
		MissingFields:       detail.MissingFields,
		AccessQuery:         detail.AccessQuery,
		IndexSchema:         detail.IndexSchema,
		Structure: &codefluxv1.CodeSymbolStructureView{
			Measured:   detail.Structure.Measured,
			TimeBound:  detail.Structure.TimeBound,
			SpaceClaim: detail.Structure.SpaceClaim,
			LoopDepth:  detail.Structure.LoopDepth,
			Branches:   detail.Structure.Branches,
			Pure:       detail.Structure.Pure,
		},
	}, nil
}

// codeSymbolToProto converts one declaration.
func codeSymbolToProto(symbol CodeSymbolRecord) *codefluxv1.CodeSymbolView {
	return &codefluxv1.CodeSymbolView{
		Key:                   symbol.Key,
		Name:                  symbol.Name,
		Kind:                  symbol.Kind,
		Receiver:              symbol.Receiver,
		ImportPath:            symbol.ImportPath,
		WorkspaceRelativePath: symbol.Path,
		Line:                  symbol.Line,
		Exported:              symbol.Exported,
		Atom:                  symbol.Atom,
		AtomProblem:           symbol.AtomProblem,
		MatchedName:           symbol.MatchedName,
		MatchedPromise:        codeCollectionText(symbol.MatchedPromise),
	}
}

// codeReferencesToProto converts a bounded call list.
func codeReferencesToProto(
	references []CodeSymbolReference,
) []*codefluxv1.CodeSymbolReferenceView {
	views := make([]*codefluxv1.CodeSymbolReferenceView, 0, len(references))
	for _, reference := range references {
		views = append(views, &codefluxv1.CodeSymbolReferenceView{
			Name:                  reference.Name,
			WorkspaceRelativePath: reference.Path,
			Line:                  reference.Line,
		})
	}
	return views
}

// codeCollectionRevisionToProto states which revision an answer describes.
func codeCollectionRevisionToProto(
	revision CodeCollectionRevision,
) *codefluxv1.CodeCollectionRevisionView {
	return &codefluxv1.CodeCollectionRevisionView{
		Revision: revision.Revision,
		Dirty:    revision.Dirty,
		Warnings: codeCollectionTexts(revision.Warnings),
	}
}

// codeCollectionText wraps one piece of display text.
func codeCollectionText(value string) *codefluxv1.RedactedText {
	if value == "" {
		return nil
	}
	return &codefluxv1.RedactedText{
		Value: value, OriginalBytes: uint64(len(value)),
	}
}

// codeCollectionTexts wraps a list of display text, preserving empty lines.
func codeCollectionTexts(values []string) []*codefluxv1.RedactedText {
	texts := make([]*codefluxv1.RedactedText, 0, len(values))
	for _, value := range values {
		texts = append(texts, &codefluxv1.RedactedText{
			Value: value, OriginalBytes: uint64(len(value)),
		})
	}
	return texts
}

// mapCodeCollectionError maps the application's failures onto safe transport
// errors.
func mapCodeCollectionError(err error, safe string) error {
	var validation *RequestValidationError
	switch {
	case errors.Is(err, ErrCodeSymbolNotFound):
		return status.Error(codes.NotFound, "that declaration is not in this collection")
	case errors.Is(err, ErrWorkspaceTargetNotFound):
		return status.Error(codes.NotFound, "that repository is not open")
	case errors.As(err, &validation):
		return status.Error(codes.InvalidArgument, validation.Error())
	default:
		return status.Error(codes.Internal, safe)
	}
}

var _ codefluxv1.CodeCollectionServiceServer = (*CodeCollectionService)(nil)

// ListCodeFiles returns the collection as the files it is on disk.
func (service *CodeCollectionService) ListCodeFiles(
	ctx context.Context,
	request *codefluxv1.ListCodeFilesRequest,
) (*codefluxv1.ListCodeFilesResponse, error) {
	repositoryID, err := RepositoryIDFromProto(request.GetRepositoryId())
	if err != nil {
		return nil, &RequestValidationError{
			Field: "repository_id", Reason: "must be a repository identity",
		}
	}
	page, err := service.application.ListCodeFiles(ctx, CodeCollectionQuery{
		RepositoryID: repositoryID,
		Search:       request.GetSearch(),
		Limit:        int(request.GetPage().GetLimit()),
	})
	if err != nil {
		return nil, mapCodeCollectionError(err, "the files could not be listed")
	}
	views := make([]*codefluxv1.CodeFileView, 0, len(page.Files))
	for _, file := range page.Files {
		views = append(views, codeFileToProto(file))
	}
	return &codefluxv1.ListCodeFilesResponse{
		Revision:   codeCollectionRevisionToProto(page.Revision),
		Files:      views,
		Page:       &codefluxv1.PageInfo{HasMore: page.Truncated},
		TotalFiles: page.TotalFiles,
	}, nil
}

// ReadCodeFile returns one file's text and what it declares.
func (service *CodeCollectionService) ReadCodeFile(
	ctx context.Context,
	request *codefluxv1.ReadCodeFileRequest,
) (*codefluxv1.ReadCodeFileResponse, error) {
	repositoryID, err := RepositoryIDFromProto(request.GetRepositoryId())
	if err != nil {
		return nil, &RequestValidationError{
			Field: "repository_id", Reason: "must be a repository identity",
		}
	}
	if strings.TrimSpace(request.GetWorkspaceRelativePath()) == "" {
		return nil, &RequestValidationError{
			Field: "workspace_relative_path", Reason: "must not be empty",
		}
	}
	content, err := service.application.ReadCodeFile(ctx, CodeFileRead{
		RepositoryID: repositoryID, Path: request.GetWorkspaceRelativePath(),
	})
	if err != nil {
		return nil, mapCodeCollectionError(err, "the file could not be read")
	}
	declarations := make([]*codefluxv1.CodeSymbolView, 0, len(content.Declarations))
	for _, symbol := range content.Declarations {
		declarations = append(declarations, codeSymbolToProto(symbol))
	}
	return &codefluxv1.ReadCodeFileResponse{
		Revision:     codeCollectionRevisionToProto(content.Revision),
		File:         codeFileToProto(content.File),
		Text:         codeCollectionText(content.Text),
		LineCount:    content.Lines,
		Truncated:    content.Truncated,
		Declarations: declarations,
	}, nil
}

// AtomProvenance labels where a registered-atom row actually originates, so a
// caller can tell a catalog-shipped example apart from an atom this project
// admitted on its own. See registeredAtomProvenance.
type AtomProvenance string

const (
	// AtomProvenanceCatalogSeeded marks a row atomcatalog seeds into every
	// project (internal/atomcatalog/seed.go). Its identity is derived from the
	// catalog entry's own content and a fixed epoch, never from this project's
	// work.
	AtomProvenanceCatalogSeeded AtomProvenance = "catalog-seeded"
	// AtomProvenanceProjectAdmitted marks a row this project's own admission
	// pipeline accepted, whose identity domain.NewAtomID minted at admission
	// time.
	AtomProvenanceProjectAdmitted AtomProvenance = "project-admitted"
)

// registeredAtomProvenance reports whether atomID belongs to the fixed set of
// identities atomcatalog seeds into every project, or was minted by this
// project's own admission pipeline.
//
// FE-012: nothing on ListRegisteredAtomsResponse today distinguishes the two
// (RegisteredAtomView carries atom_id, name, purpose, authoring, schema
// version, source repository revision, and revision id -- api/proto/codeflux
// /v1/product_api.proto:1209-1222 -- and none of those is project-origin), so
// every project's atoms page shows the same fifteen control-flow rows
// labelled as its own work. This function is the corrected answer at the
// layer this package owns: atomcatalog.IsSeededAtomID compares by identity,
// not by name or documentation text, so a project atom that duplicates a
// catalog entry's content byte for byte still reports
// AtomProvenanceProjectAdmitted here, because ordinary admission mints a
// random domain.NewAtomID rather than deriving an identity from content the
// way the catalog does.
//
// It is carried to the browser by RegisteredAtomView.provenance, populated
// from this function's result in ListRegisteredAtoms below.
//
// A malformed atomID -- which storage should never hand back, since every
// AtomID is validated at write time -- reports AtomProvenanceProjectAdmitted
// rather than a third state, because asserting "shipped by us" about an
// identity this function cannot even parse would be a worse false claim than
// the one FE-012 exists to fix.
func registeredAtomProvenance(atomID string) AtomProvenance {
	parsed, err := domain.ParseAtomID(atomID)
	if err != nil {
		return AtomProvenanceProjectAdmitted
	}
	if atomcatalog.IsSeededAtomID(parsed) {
		return AtomProvenanceCatalogSeeded
	}
	return AtomProvenanceProjectAdmitted
}

// ListRegisteredAtoms returns the atoms the project has registered.
//
// FE-012: every row says whether it describes a catalog-seeded example or the
// project's own admitted work. Without that, the fifteen control-flow entries
// the catalog seeds into every project are presented as that project's own,
// which is a claim the data does not support.
func (service *CodeCollectionService) ListRegisteredAtoms(
	ctx context.Context,
	request *codefluxv1.ListRegisteredAtomsRequest,
) (*codefluxv1.ListRegisteredAtomsResponse, error) {
	repositoryID, err := RepositoryIDFromProto(request.GetRepositoryId())
	if err != nil {
		return nil, &RequestValidationError{
			Field: "repository_id", Reason: "must be a repository identity",
		}
	}
	page, err := service.application.ListRegisteredAtoms(ctx, CodeCollectionQuery{
		RepositoryID: repositoryID,
		Search:       request.GetSearch(),
		Limit:        int(request.GetPage().GetLimit()),
	})
	if err != nil {
		return nil, mapCodeCollectionError(err, "the registered atoms could not be read")
	}
	views := make([]*codefluxv1.RegisteredAtomView, 0, len(page.Atoms))
	for _, record := range page.Atoms {
		views = append(views, &codefluxv1.RegisteredAtomView{
			Provenance:               string(registeredAtomProvenance(record.AtomID)),
			AtomId:                   record.AtomID,
			Name:                     record.Name,
			Purpose:                  record.Purpose,
			Authoring:                record.Authoring,
			SchemaVersion:            record.SchemaVersion,
			SourceRepositoryRevision: record.SourceRepositoryRevision,
			RevisionId:               record.RevisionID,
			RevisionCount:            record.RevisionCount,
			DeclarationName:          record.DeclarationName,
		})
	}
	return &codefluxv1.ListRegisteredAtomsResponse{
		Atoms:           views,
		Page:            &codefluxv1.PageInfo{HasMore: page.Truncated},
		TotalRegistered: page.TotalRegistered,
	}, nil
}

// codeFileToProto converts one file record.
func codeFileToProto(file CodeFileRecord) *codefluxv1.CodeFileView {
	return &codefluxv1.CodeFileView{
		WorkspaceRelativePath: file.Path,
		Kind:                  file.Kind,
		Generated:             file.Generated,
		ImportPath:            file.ImportPath,
		SymbolCount:           file.SymbolCount,
		AtomCount:             file.AtomCount,
	}
}

// InspectRegisteredAtom reads one registered atom's full documentation.
//
// The listing is deliberately thin -- one purpose per row -- so this is where
// the other eighteen schema fields and the revision's provenance become
// readable. Before it existed they were persisted and reachable from nowhere:
// the browser showed one field of nineteen and three empty labels where a file
// location would go, for an atom that has no file.
func (service *CodeCollectionService) InspectRegisteredAtom(
	ctx context.Context,
	request *codefluxv1.InspectRegisteredAtomRequest,
) (*codefluxv1.InspectRegisteredAtomResponse, error) {
	repositoryID, err := RepositoryIDFromProto(request.GetRepositoryId())
	if err != nil {
		return nil, &RequestValidationError{
			Field: "repository_id", Reason: "must be a repository identity",
		}
	}
	if strings.TrimSpace(request.GetAtomId()) == "" {
		return nil, &RequestValidationError{Field: "atom_id", Reason: "is required"}
	}
	inspection, err := service.application.InspectRegisteredAtom(ctx, RegisteredAtomQuery{
		RepositoryID: repositoryID, AtomID: request.GetAtomId(),
	})
	if err != nil {
		return nil, mapCodeCollectionError(err, "the registered atom could not be read")
	}
	fields := make([]*codefluxv1.AtomDocumentationFieldView, 0, len(inspection.Fields))
	for _, field := range inspection.Fields {
		fields = append(fields, &codefluxv1.AtomDocumentationFieldView{
			Label: field.Label, None: field.None, Reason: field.Reason,
			Text: field.Text, Items: field.Items,
		})
	}
	provenance := &codefluxv1.AtomDocumentationProvenance{
		RevisionId:               inspection.Provenance.RevisionID,
		AtomVersion:              inspection.Provenance.AtomVersion,
		SchemaVersion:            inspection.Provenance.SchemaVersion,
		Authoring:                inspection.Provenance.Authoring,
		SourceRepositoryRevision: inspection.Provenance.SourceRepositoryRevision,
		SourceCommentHash:        inspection.Provenance.SourceCommentHash,
		ContractHash:             inspection.Provenance.ContractHash,
		ValidationStatus:         inspection.Provenance.ValidationStatus,
		RevisionCount:            inspection.Provenance.RevisionCount,
	}
	if !inspection.Provenance.CreatedAt.IsZero() {
		provenance.CreatedAt = timestamppb.New(inspection.Provenance.CreatedAt.UTC())
	}
	response := &codefluxv1.InspectRegisteredAtomResponse{
		Atom: &codefluxv1.RegisteredAtomView{
			Provenance:               string(registeredAtomProvenance(inspection.Atom.AtomID)),
			AtomId:                   inspection.Atom.AtomID,
			Name:                     inspection.Atom.Name,
			Purpose:                  inspection.Atom.Purpose,
			Authoring:                inspection.Atom.Authoring,
			SchemaVersion:            inspection.Atom.SchemaVersion,
			SourceRepositoryRevision: inspection.Atom.SourceRepositoryRevision,
			RevisionId:               inspection.Atom.RevisionID,
			RevisionCount:            inspection.Atom.RevisionCount,
		},
		Fields:        fields,
		Documentation: provenance,
	}
	if implementation := inspection.Implementation; implementation != nil {
		response.Implementation = &codefluxv1.AtomImplementationView{
			ImplementationId:   implementation.ID,
			SourceArtifactId:   implementation.SourceArtifactID,
			DeclarationName:    implementation.DeclarationName,
			Language:           implementation.Language,
			ImplementationHash: implementation.ImplementationHash,
			Source:             &codefluxv1.RedactedText{Value: implementation.Source},
		}
	}
	if contract := inspection.SemanticContract; contract != nil {
		response.SemanticContract = &codefluxv1.AtomSemanticContractView{
			SchemaVersion:              contract.SchemaVersion,
			FactsHash:                  contract.FactsHash,
			DerivedPropertiesHash:      contract.DerivedPropertiesHash,
			DerivationAlgorithmVersion: contract.DerivationAlgorithmVersion,
			FactsJson:                  &codefluxv1.RedactedText{Value: contract.FactsJSON},
			DerivedPropertiesJson:      &codefluxv1.RedactedText{Value: contract.DerivedPropertiesJSON},
		}
	}
	return response, nil
}
