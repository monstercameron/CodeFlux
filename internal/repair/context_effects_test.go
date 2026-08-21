package repair

import (
	"errors"
	"slices"
	"testing"
)

func TestContextSliceSeparatesPromptAndHostGOODSets(t *testing.T) {
	pkg := Surface{Kind: SurfacePackage, Name: "p"}
	file := Surface{Kind: SurfaceFile, Name: "p/a.go", Parent: pkg.Key()}
	symbol := Surface{Kind: SurfaceSymbol, Name: "A", Parent: file.Key()}
	other := Surface{Kind: SurfaceFile, Name: "q/x.go"}
	affected, _ := NewSurfaceSet(pkg, file, symbol)
	unrelated, _ := NewSurfaceSet(other)
	finding := Finding{ID: "BAD-1", AffectedSurfaces: []Surface{symbol, file, pkg}}
	input := ContextInput{Findings: []Finding{finding}, BaseHash: hashA, Allowed: affected, Authority: []ContextAuthority{
		{ID: "M1", Kind: LedgerMUST, Hash: hashA, Surfaces: affected}, {ID: "G-relevant", Kind: LedgerGOOD, Hash: hashA, Surfaces: affected, Committed: true}, {ID: "G-unrelated", Kind: LedgerGOOD, Hash: hashB, Surfaces: unrelated, Committed: true}, {ID: "G-provisional", Kind: LedgerGOOD, Hash: hashA, Surfaces: affected, Committed: false},
	}, Code: []CodeSlice{{ID: "slice-a", Hash: hashA, Surfaces: affected}, {ID: "slice-x", Hash: hashB, Surfaces: unrelated}}, RequiredTests: []string{"go test ./p"}}
	projection, err := SlicePatchContext(input)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(projection.Prompt.MUSTRelevant, []string{"M1"}) || !slices.Equal(projection.Prompt.GOODRelevant, []string{"G-relevant"}) || !slices.Equal(projection.Prompt.CodeSliceIDs, []string{"slice-a"}) {
		t.Fatalf("prompt slice=%+v", projection.Prompt)
	}
	if projection.PromptGOOD.Contains("G-unrelated") || !projection.HostGOOD.Contains("G-unrelated") || !projection.HostGOOD.Contains("G-relevant") || projection.HostGOOD.Contains("G-provisional") {
		t.Fatalf("prompt=%+v host=%+v", projection.PromptGOOD, projection.HostGOOD)
	}
	if projection.PromptGOOD.Hash == projection.HostGOOD.Hash || projection.Prompt.Hash == "" {
		t.Fatal("independent projections were not separately hashed")
	}
}

func TestContextSliceWidensUncertainDependency(t *testing.T) {
	a := Surface{Kind: SurfaceSymbol, Name: "A"}
	b := Surface{Kind: SurfaceSymbol, Name: "B"}
	aSet, _ := NewSurfaceSet(a)
	bSet, _ := NewSurfaceSet(b)
	input := ContextInput{Findings: []Finding{{ID: "BAD", AffectedSurfaces: []Surface{a}}}, BaseHash: hashA, Authority: []ContextAuthority{{ID: "G-B", Kind: LedgerGOOD, Hash: hashA, Surfaces: bSet, Committed: true}}, Code: []CodeSlice{{ID: "slice-b", Hash: hashB, Surfaces: bSet}}, Allowed: func() SurfaceSet { s, _ := NewSurfaceSet(a, b); return s }(), Dependencies: []DependencyFact{{From: a.Key(), To: b.Key(), Uncertain: true}, {From: "symbol:unrelated-1", To: "symbol:unrelated-2"}, {From: "file:far.go", To: "symbol:far"}}}
	projection, err := SlicePatchContext(input)
	if err != nil {
		t.Fatal(err)
	}
	if !projection.PromptGOOD.Contains("G-B") || !slices.Contains(projection.Prompt.CodeSliceIDs, "slice-b") {
		t.Fatalf("uncertain edge narrowed context: %+v", projection)
	}
	if len(projection.Prompt.DependencyFacts) != 1 || projection.Prompt.DependencyFacts[0] != "symbol:A->symbol:B?true" {
		t.Fatalf("unrelated dependency graph leaked into prompt: %v", projection.Prompt.DependencyFacts)
	}
	input.Findings = append(input.Findings, input.Findings[0])
	if _, err := SlicePatchContext(input); err != nil {
		t.Fatalf("overlapping findings should converge: %v", err)
	}
	_ = aSet
}

func TestContextSliceKeepsEligibleMemoryAdvisoryAndProjectScoped(t *testing.T) {
	surface := Surface{Kind: SurfaceFile, Name: "a.go"}
	set, _ := NewSurfaceSet(surface)
	input := ContextInput{
		ProjectID: "project-1", BaseHash: hashA,
		Findings: []Finding{{ID: "BAD-1", AffectedSurfaces: []Surface{surface}}},
		Allowed:  set,
		Memory:   []MemoryContext{{ID: "memory-1", RevisionID: "revision-1", ExposureID: "exposure-1", ProjectID: "project-1", Hash: hashB, Surfaces: set, Eligible: true, AdvisoryOnly: true}},
	}
	projection, err := SlicePatchContext(input)
	if err != nil || !slices.Equal(projection.Prompt.MEMORYRelevant, []string{"memory-1@revision-1"}) || !slices.Equal(projection.Prompt.MemoryExposureIDs, []string{"exposure-1"}) {
		t.Fatalf("projection=%+v err=%v", projection.Prompt, err)
	}
	input.Memory[0].ProjectID = "foreign"
	if _, err := SlicePatchContext(input); !errors.Is(err, ErrInvalid) {
		t.Fatalf("foreign memory=%v", err)
	}
	input.Memory[0].ProjectID = "project-1"
	input.Memory[0].AdvisoryOnly = false
	if _, err := SlicePatchContext(input); !errors.Is(err, ErrInvalid) {
		t.Fatalf("authority-bearing memory=%v", err)
	}
}

func TestDeriveObservedEffectsFindsGoAPISchemaConfigAndDependencies(t *testing.T) {
	patch := `diff --git a/p/a.go b/p/a.go
--- a/p/a.go
+++ b/p/a.go
@@ -1,2 +1,3 @@
 package p
-func old() {}
+import "fmt"
+func Exported(v int) string { return fmt.Sprint(v) }
diff --git a/schema.sql b/schema.sql
--- a/schema.sql
+++ b/schema.sql
@@ -1 +1 @@
-create table a(id int);
+create table a(id text);
diff --git a/app.yaml b/app.yaml
--- a/app.yaml
+++ b/app.yaml
@@ -1 +1 @@
-port: 1
+port: 2`
	input := EffectsInput{Patch: patch, Before: map[string]FileState{"p/a.go": {Content: []byte("package p\nfunc old() {}\n")}, "schema.sql": {Content: []byte("create table a(id int);\n")}, "app.yaml": {Content: []byte("port: 1\n")}}, After: map[string]FileState{"p/a.go": {Content: []byte("package p\nimport \"fmt\"\nfunc Exported(v int) string { return fmt.Sprint(v) }\n")}, "schema.sql": {Content: []byte("create table a(id text);\n")}, "app.yaml": {Content: []byte("port: 2\n")}}}
	effects, err := DeriveObservedEffects(input)
	if err != nil {
		t.Fatal(err)
	}
	if !effects.PublicAPIChanged || !effects.SchemaChanged || !effects.DependencyChanged || !slices.Contains(effects.ChangedAPIs, "Exported") || effects.ChangedLines != 7 {
		t.Fatalf("effects=%+v", effects)
	}
	kinds := map[SurfaceKind]bool{}
	for _, surface := range effects.Writes.Items() {
		kinds[surface.Kind] = true
	}
	for _, kind := range []SurfaceKind{SurfaceFile, SurfacePackage, SurfaceSymbol, SurfaceAPI, SurfaceSchema, SurfaceConfigKey} {
		if !kinds[kind] {
			t.Errorf("missing surface kind %s", kind)
		}
	}
}

func TestDeriveObservedEffectsRejectsEscapeSymlinkNoopAndMalformedGo(t *testing.T) {
	cases := []EffectsInput{
		{Patch: "--- a/../secret\n+++ b/../secret\n@@ -1 +1 @@\n-a\n+b", Before: map[string]FileState{"../secret": {Content: []byte("a")}}, After: map[string]FileState{"../secret": {Content: []byte("b")}}},
		{Patch: "--- a/link.go\n+++ b/link.go\n@@ -1 +1 @@\n-a\n+b", Before: map[string]FileState{"link.go": {Content: []byte("a"), Symlink: true}}, After: map[string]FileState{"link.go": {Content: []byte("b")}}},
		{Patch: "narrative only", Before: map[string]FileState{}, After: map[string]FileState{}},
		{Patch: "--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-package x\n+package", Before: map[string]FileState{"x.go": {Content: []byte("package x")}}, After: map[string]FileState{"x.go": {Content: []byte("package")}}},
	}
	for i, input := range cases {
		if _, err := DeriveObservedEffects(input); !errors.Is(err, ErrInvalid) {
			t.Fatalf("case %d error=%v", i, err)
		}
	}
}
