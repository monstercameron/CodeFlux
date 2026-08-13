package workspace

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ProducedTreeSHA256 returns a stable identity for the complete produced tree,
// including untracked source. Git's ordinary diff output omits untracked
// files, so it cannot bind reports for newly generated programs.
func ProducedTreeSHA256(root string) (string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if skipProducedIdentityPath(relative) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("produced tree contains symbolic link %s", filepath.ToSlash(relative))
		}
		if entry.Type().IsRegular() {
			paths = append(paths, relative)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	hash := sha256.New()
	hash.Write([]byte("codeflux-produced-tree-v1"))
	_ = binary.Write(hash, binary.BigEndian, uint64(len(paths)))
	for _, relative := range paths {
		body, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			return "", err
		}
		canonical := []byte(filepath.ToSlash(relative))
		_ = binary.Write(hash, binary.BigEndian, uint64(len(canonical)))
		hash.Write(canonical)
		_ = binary.Write(hash, binary.BigEndian, uint64(len(body)))
		hash.Write(body)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func skipProducedIdentityPath(relative string) bool {
	if relative == "." || relative == "" {
		return false
	}
	first := strings.Split(filepath.ToSlash(relative), "/")[0]
	switch first {
	case ".git", ".verified", ".discarded":
		return true
	}
	switch strings.ToLower(filepath.Ext(relative)) {
	case ".exe", ".out", ".test":
		return true
	}
	return false
}
