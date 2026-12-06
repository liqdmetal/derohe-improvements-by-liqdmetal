package graviton

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestBoundedMembershipLeavesStayLazy(t *testing.T) {
	store, err := NewDiskStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	snapshot, err := store.LoadSnapshot(0)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := snapshot.GetTree("bounded")
	if err != nil {
		t.Fatal(err)
	}
	// Arrange two direct leaves with the first path bit selecting the branch.
	var keys [2][]byte
	for i := 0; keys[0] == nil || keys[1] == nil; i++ {
		key := []byte{byte(i)}
		h := sum(key)
		keys[h[0]>>7] = key
	}
	if err := tree.Put(keys[0], []byte("small")); err != nil {
		t.Fatal(err)
	}
	if err := tree.Put(keys[1], make([]byte, 256<<10)); err != nil {
		t.Fatal(err)
	}
	root, err := tree.Hash()
	if err != nil {
		t.Fatal(err)
	}
	native, err := tree.GenerateProof(keys[0])
	if err != nil {
		t.Fatal(err)
	}
	v, err := Commit(tree)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err = store.LoadSnapshot(v)
	if err != nil {
		t.Fatal(err)
	}
	view, err := snapshot.GetTreeForProof("bounded")
	if err != nil {
		t.Fatal(err)
	}
	large := view.root.right.(*leaf)
	assertUnloaded := func() {
		t.Helper()
		if !large.loaded_partial || cap(large.value) != 0 {
			t.Fatal("large leaf was materialized")
		}
	}
	assertUnloaded()
	ctx := context.Background()
	p, err := view.GenerateBoundedMembership(ctx, root, keys[0], len("small"))
	if err != nil || !bytes.Equal(p.Marshal(), native.Marshal()) {
		t.Fatalf("proof differs from native membership: %v", err)
	}
	assertUnloaded()
	if _, err := view.GenerateBoundedMembership(ctx, root, keys[1], (256<<10)-1); !errors.Is(err, ErrValueTooLarge) {
		t.Fatalf("oversize read: %v", err)
	}
	assertUnloaded()
	p, err = view.GenerateBoundedMembership(ctx, root, keys[1], 256<<10)
	if err != nil || !p.VerifyMembership(root, keys[1]) {
		t.Fatalf("exact boundary read: %v", err)
	}
	if _, err := view.GenerateBoundedMembership(ctx, root, keys[1], 0); !errors.Is(err, ErrValueTooLarge) {
		t.Fatalf("oversize cached read: %v", err)
	}
}
