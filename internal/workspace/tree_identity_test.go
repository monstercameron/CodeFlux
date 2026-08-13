package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProducedTreeSHA256IncludesUntrackedSourceAndIgnoresBuildOutput(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\n")
	first, err := ProducedTreeSHA256(root)
	if err != nil {
		t.Fatal(err)
	}
	write("program.exe", "build output")
	second, err := ProducedTreeSHA256(root)
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatal("reproducible build output changed produced-tree identity")
	}
	write("main.go", "package main\n\nfunc main() {}\n")
	third, err := ProducedTreeSHA256(root)
	if err != nil {
		t.Fatal(err)
	}
	if third == first {
		t.Fatal("untracked source change did not change produced-tree identity")
	}
}

func TestProducedTreeSHA256LengthPrefixesPathsAndBodies(t *testing.T) {
	treeA := t.TempDir()
	treeB := t.TempDir()
	if err := os.WriteFile(filepath.Join(treeA, "a"), []byte("bc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(treeB, "ab"), []byte("c"), 0o600); err != nil {
		t.Fatal(err)
	}

	digestA, err := ProducedTreeSHA256(treeA)
	if err != nil {
		t.Fatal(err)
	}
	digestAReplay, err := ProducedTreeSHA256(treeA)
	if err != nil {
		t.Fatal(err)
	}
	digestB, err := ProducedTreeSHA256(treeB)
	if err != nil {
		t.Fatal(err)
	}
	if len(digestA) != 64 || len(digestB) != 64 {
		t.Fatalf("produced-tree identities must retain full SHA-256: %q %q", digestA, digestB)
	}
	if digestA != digestAReplay {
		t.Fatalf("same tree was not replay-stable: %q != %q", digestA, digestAReplay)
	}
	if digestA == digestB {
		t.Fatal("length-ambiguous path/body trees shared an identity")
	}
}
