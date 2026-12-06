package main

import (
	"crypto/sha256"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/deroproject/graviton"
)

func TestReadOnlySnapshot(t *testing.T) {
	f := createCLIStore(t)
	before := map[string][32]byte{}
	err := filepath.WalkDir(f.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		before[path] = sha256.Sum256(b)
		t.Cleanup(func() { _ = os.Chmod(path, 0600) })
		return os.Chmod(path, 0400)
	})
	if err != nil {
		t.Fatal(err)
	}
	cli(t, cliArgs("pin", f, nil), nil, true)
	cli(t, cliArgs("prove", f, f.keys[:2]), nil, true)
	s, err := graviton.OpenReadOnlyDiskStore(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ss, err := s.LoadSnapshot(f.version)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := ss.GetTree(string(f.scid[:]))
	if err != nil {
		t.Fatal(err)
	}
	if err := tree.Put([]byte("new"), []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := tree.Commit(); err == nil {
		t.Fatal("commit succeeded on read-only store")
	}
	for path, hash := range before {
		b, err := os.ReadFile(path)
		if err != nil || sha256.Sum256(b) != hash {
			t.Fatalf("snapshot file changed: %s (%v)", path, err)
		}
	}
}

func TestReadOnlyOpenRequiresCommittedStore(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	if _, err := graviton.OpenReadOnlyDiskStore(missing); err == nil {
		t.Fatal("opened nonexistent store")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("read-only open created a directory: %v", err)
	}
	if _, err := graviton.OpenReadOnlyDiskStore(dir); err == nil {
		t.Fatal("opened empty directory")
	}
	index := filepath.Join(dir, "version_root.bin")
	if _, err := os.Stat(index); !os.IsNotExist(err) {
		t.Fatalf("read-only open created an index: %v", err)
	}
	for _, n := range []int{0, 7, 8} {
		if err := os.WriteFile(index, make([]byte, n), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := graviton.OpenReadOnlyDiskStore(dir); err == nil {
			t.Fatal("opened incomplete store")
		}
	}
}
