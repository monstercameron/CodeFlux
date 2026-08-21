package repair

import (
	"errors"
	"testing"
)

const hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func TestProjectShapeIsCanonicalAndLineEndingInsensitive(t *testing.T) {
	first, err := ProjectShape(ShapeInput{StagedHash: hashA, Files: []ShapeFile{
		{Path: `z\\b.go`, Package: "z", Source: []byte("package z\r\nfunc B() {}\r\n")},
		{Path: "a/a.go", Package: "a", Source: []byte("package a\n")},
	}, BaselineFiles: []ShapeFile{{Path: "z/b.go", Package: "z", Source: []byte("package z\nfunc A() {}\n")}}, Dependencies: []ShapeDependency{{From: "z.B", To: "a.A", Kind: "calls"}}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := ProjectShape(ShapeInput{StagedHash: hashA, Files: []ShapeFile{
		{Path: "a/a.go", Package: "a", Source: []byte("package a\r\n")},
		{Path: "z/b.go", Package: "z", Source: []byte("package z\nfunc B() {}\n")},
	}, BaselineFiles: []ShapeFile{{Path: "z/b.go", Package: "z", Source: []byte("package z\r\nfunc A() {}\r\n")}}, Dependencies: []ShapeDependency{{From: "z.B", To: "a.A", Kind: "calls"}}})
	if err != nil {
		t.Fatal(err)
	}
	if first.Hash != second.Hash {
		t.Fatalf("ordering/line endings changed shape: %s != %s", first.Hash, second.Hash)
	}
	changed, _ := ProjectShape(ShapeInput{StagedHash: hashA, Files: []ShapeFile{{Path: "a/a.go", Package: "a", Source: []byte("package a\nvar X=1\n")}}})
	if changed.Hash == first.Hash {
		t.Fatal("semantic/file change did not change shape")
	}
}

func TestProjectShapeRejectsUnsafeAndDuplicateInputs(t *testing.T) {
	for name, input := range map[string]ShapeInput{
		"bad hash":                  {StagedHash: "bad"},
		"escape":                    {StagedHash: hashA, Files: []ShapeFile{{Path: "../x.go", Package: "x"}}},
		"duplicate normalized path": {StagedHash: hashA, Files: []ShapeFile{{Path: "a\\x.go", Package: "a"}, {Path: "a/x.go", Package: "a"}}},
		"malformed go":              {StagedHash: hashA, Files: []ShapeFile{{Path: "a.go", Package: "a", Source: []byte("package")}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ProjectShape(input); !errors.Is(err, ErrInvalid) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestSurfaceSetCanonicalHierarchyAndAlgebra(t *testing.T) {
	pkg := Surface{Kind: SurfacePackage, Name: "internal/repair"}
	file := Surface{Kind: SurfaceFile, Name: "internal/repair/a.go", Parent: pkg.Key()}
	symbol := Surface{Kind: SurfaceSymbol, Name: "Do", Parent: file.Key()}
	all, err := NewSurfaceSet(symbol, pkg, file)
	if err != nil {
		t.Fatal(err)
	}
	if got := all.Items(); got[0].Kind != SurfaceFile || got[1].Kind != SurfacePackage || got[2].Kind != SurfaceSymbol {
		t.Fatalf("noncanonical items: %+v", got)
	}
	child, _ := NewSurfaceSet(symbol, file)
	parent, _ := NewSurfaceSet(pkg)
	ok, err := child.SubsetOf(parent)
	if err != nil || !ok {
		t.Fatalf("child subset parent = %v, %v", ok, err)
	}
	overlap, err := parent.Intersects(child)
	if err != nil || !overlap {
		t.Fatalf("intersection = %v, %v", overlap, err)
	}
	empty, _ := NewSurfaceSet()
	ok, err = empty.SubsetOf(parent)
	if err != nil || !ok {
		t.Fatalf("empty subset=%v %v", ok, err)
	}
	intersection, err := child.Intersection(parent)
	if err != nil || intersection.Len() != 2 {
		t.Fatalf("intersection=%+v %v", intersection.Items(), err)
	}
}

func TestSurfaceSetFailsSafelyOnAmbiguousContainment(t *testing.T) {
	child, _ := NewSurfaceSet(Surface{Kind: SurfaceSymbol, Name: "Do", Parent: "file:missing.go"})
	other, _ := NewSurfaceSet(Surface{Kind: SurfacePackage, Name: "p"})
	if _, err := child.SubsetOf(other); !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v", err)
	}
	_, err := NewSurfaceSet(Surface{Kind: SurfaceFile, Name: "x", Parent: "symbol:X"}, Surface{Kind: SurfaceSymbol, Name: "X", Parent: "file:x"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("cycle error=%v", err)
	}
	if _, err := NewSurfaceSet(Surface{Kind: SurfaceFile, Name: " x "}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("untrimmed error=%v", err)
	}
}

func TestReviewerSurfaceProposalsRequireHostCanonicalIdentity(t *testing.T) {
	pkg := Surface{Kind: SurfacePackage, Name: "internal/repair"}
	file := Surface{Kind: SurfaceFile, Name: "internal/repair/surface.go", Parent: pkg.Key()}
	catalog, _ := NewSurfaceSet(pkg, file)
	resolved, err := ResolveSurfaceProposals([]SurfaceProposal{{Kind: SurfaceFile, Name: file.Name, Parent: pkg.Key()}}, catalog)
	if err != nil || resolved.Len() != 1 || resolved.Items()[0] != file {
		t.Fatalf("resolved=%+v err=%v", resolved.Items(), err)
	}
	for _, proposal := range []SurfaceProposal{
		{Kind: SurfaceFile, Name: "invented.go"},
		{Kind: SurfaceFile, Name: file.Name, Parent: "package:foreign"},
		{Kind: SurfaceKind("reviewer-invented"), Name: "x"},
	} {
		var unresolved UnresolvedSurfaceError
		if _, err := ResolveSurfaceProposals([]SurfaceProposal{proposal}, catalog); !errors.As(err, &unresolved) {
			t.Fatalf("proposal %+v error=%v", proposal, err)
		}
	}
}

func TestResolvedSurfaceSetsUseCatalogAncestryWithoutBroadeningSelection(t *testing.T) {
	program := Surface{Kind: SurfaceAPI, Name: "program"}
	stderr := Surface{Kind: SurfaceAPI, Name: "program-stderr", Parent: program.Key()}
	http := Surface{Kind: SurfaceAPI, Name: "http-account-service"}
	request := Surface{Kind: SurfaceAPI, Name: "signup-address", Parent: http.Key()}
	catalog, err := NewSurfaceSet(program, stderr, http, request)
	if err != nil {
		t.Fatal(err)
	}
	left, err := ResolveSurfaceProposals([]SurfaceProposal{{Kind: stderr.Kind, Name: stderr.Name}}, catalog)
	if err != nil {
		t.Fatal(err)
	}
	right, err := ResolveSurfaceProposals([]SurfaceProposal{{Kind: request.Kind, Name: request.Name}}, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if left.Len() != 1 || left.Items()[0] != stderr || right.Len() != 1 || right.Items()[0] != request {
		t.Fatalf("catalog ancestry broadened selections: left=%+v right=%+v", left.Items(), right.Items())
	}
	overlap, err := left.Intersects(right)
	if err != nil || overlap {
		t.Fatalf("disjoint canonical roots overlap=%v err=%v", overlap, err)
	}
	owner, err := ResolveSurfaceProposals([]SurfaceProposal{{Kind: http.Kind, Name: http.Name}}, catalog)
	if err != nil {
		t.Fatal(err)
	}
	overlap, err = owner.Intersects(right)
	if err != nil || !overlap {
		t.Fatalf("canonical owner/child overlap=%v err=%v", overlap, err)
	}
}
