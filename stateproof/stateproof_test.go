package stateproof

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/deroproject/derohe/config"
	"github.com/deroproject/derohe/dvm"
	"github.com/deroproject/graviton"
)

func TestProofPrecancelledBeforeSnapshotIO(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Prove(ctx, nil, [32]byte{}, [32]byte{}, [][]byte{[]byte("present")})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation before opening a tree, got %v", err)
	}
}

// Exercise inputs a snapshot can contain before a valid post-HF2 data root is
// committed, and prevent a pin for one SCID from verifying another SCID's reads.
func TestMetadataBindsDataTreeAndContract(t *testing.T) {
	store, err := graviton.NewMemStore()
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ss, err := store.LoadSnapshot(0)
	if err != nil {
		t.Fatal(err)
	}
	scid := [32]byte{1}
	meta, err := ss.GetTree(config.SC_META)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := ss.GetTree(string(scid[:]))
	if err != nil {
		t.Fatal(err)
	}
	keys := [][]byte{[]byte("k")}
	if err := tree.Put(keys[0], []byte("value")); err != nil {
		t.Fatal(err)
	}
	dataHash, err := tree.Hash()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		raw  []byte
		ok   bool
	}{
		{"short", []byte{0}, false},
		{"uncommitted", make([]byte, 33), false},
		{"other-tree", append([]byte{0}, bytes.Repeat([]byte{7}, 32)...), false},
		{"committed", (dvm.SC_META_DATA{DataHash: dataHash}).MarshalBinaryGood(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := meta.Put(scid[:], tc.raw); err != nil {
				t.Fatal(err)
			}
			version, err := graviton.Commit(meta, tree)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := store.LoadSnapshot(version)
			if err != nil {
				t.Fatal(err)
			}
			root, err := meta.Hash()
			if err != nil {
				t.Fatal(err)
			}
			b, err := Prove(context.Background(), snapshot, root, scid, keys)
			if !tc.ok {
				if err == nil {
					t.Fatal("accepted unbound contract metadata")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			values, err := Verify(root, scid, keys, b)
			if err != nil || len(values) != 1 || string(values[0]) != "value" {
				t.Fatalf("verify: values=%x err=%v", values, err)
			}
			if _, err := Verify(root, [32]byte{2}, keys, b); err == nil {
				t.Fatal("accepted another SCID")
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := Prove(ctx, snapshot, root, scid, keys); err == nil {
				t.Fatal("accepted cancelled request")
			}
		})
	}
}
