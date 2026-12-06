// Package stateproof authenticates ordered smart-contract reads under a pinned
// HF4 SC_META component root. The snapshot producer and verifier share no cache.
package stateproof

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/deroproject/derohe/config"
	"github.com/deroproject/derohe/dvm"
	"github.com/deroproject/derohe/stateproof/compact"
	"github.com/deroproject/graviton"
)

const MaxKeys = 64

// Bundle is a compact membership proof for the SCID in SC_META, followed by
// compact membership proofs for the requested keys in its committed data tree.
type Bundle struct {
	Meta []byte `json:"meta"`
	Data []byte `json:"data"`
}

// ParseHash parses one full root or SCID without padding or truncation.
func ParseHash(s string) (hash [32]byte, err error) {
	if len(s) != hex.EncodedLen(len(hash)) {
		return hash, errors.New("expected 64 hexadecimal characters")
	}
	_, err = hex.Decode(hash[:], []byte(s))
	return hash, err
}

// ParseKeys parses ordered raw Graviton keys, including their DVM type tags.
func ParseKeys(encoded []string) ([][]byte, error) {
	if len(encoded) == 0 || len(encoded) > MaxKeys {
		return nil, fmt.Errorf("supply 1 to %d keys", MaxKeys)
	}
	keys := make([][]byte, len(encoded))
	for i, s := range encoded {
		if len(s) == 0 || len(s) > compact.MaxKeyBytes*2 {
			return nil, fmt.Errorf("key %d has invalid length", i)
		}
		key, err := hex.DecodeString(s)
		if err != nil {
			return nil, fmt.Errorf("key %d: %w", i, err)
		}
		keys[i] = key
	}
	return keys, nil
}

func checkKeys(keys [][]byte) error {
	if len(keys) == 0 || len(keys) > MaxKeys {
		return fmt.Errorf("expected 1 to %d keys", MaxKeys)
	}
	for i, key := range keys {
		if len(key) == 0 || len(key) > compact.MaxKeyBytes {
			return fmt.Errorf("key %d has invalid length", i)
		}
	}
	return nil
}

func dataRoot(raw []byte) ([32]byte, error) {
	var meta dvm.SC_META_DATA
	if err := meta.UnmarshalBinaryGood(raw); err != nil {
		return [32]byte{}, err
	}
	if meta.DataHash == ([32]byte{}) {
		return [32]byte{}, errors.New("SC metadata has no committed data root")
	}
	return meta.DataHash, nil
}

// Prove reads a single immutable store version. A missing key fails the whole
// request. No response field is used as a substitute for the caller's root.
func Prove(ctx context.Context, snapshot *graviton.Snapshot, root, scid [32]byte, keys [][]byte) (Bundle, error) {
	if err := ctx.Err(); err != nil {
		return Bundle{}, err
	}
	if err := checkKeys(keys); err != nil {
		return Bundle{}, err
	}
	metaTree, err := snapshot.GetTreeForProof(config.SC_META)
	if err != nil {
		return Bundle{}, err
	}
	metaKey := dvm.SC_Meta_Key(scid)
	metaProof, err := metaTree.GenerateBoundedMembership(ctx, root, metaKey, 33)
	if err != nil {
		return Bundle{}, fmt.Errorf("contract metadata: %w", err)
	}
	want, err := dataRoot(metaProof.Value())
	if err != nil {
		return Bundle{}, err
	}
	tree, err := snapshot.GetTreeForProof(string(scid[:]))
	if err != nil {
		return Bundle{}, err
	}
	anchor, err := compact.Encode([][]byte{metaProof.Marshal()})
	if err != nil {
		return Bundle{}, err
	}
	data, err := compact.EncodeGenerated(ctx, len(keys), func(i, remaining int) (*graviton.Proof, error) {
		if remaining > compact.MaxValueBytes {
			remaining = compact.MaxValueBytes
		}
		p, err := tree.GenerateBoundedMembership(ctx, want, keys[i], remaining)
		if err != nil {
			return nil, fmt.Errorf("contract key %d: %w", i, err)
		}
		return p, nil
	})
	if err != nil {
		return Bundle{}, err
	}
	return Bundle{Meta: anchor, Data: data}, nil
}

// Verify returns values in the caller's key order after verifying both levels.
func Verify(root, scid [32]byte, keys [][]byte, b Bundle) ([][]byte, error) {
	if err := checkKeys(keys); err != nil {
		return nil, err
	}
	// 256 native sibling hashes plus the bitmap, 33-byte metadata and framing.
	if len(b.Meta) > 9<<10 {
		return nil, errors.New("metadata proof exceeds maximum size")
	}
	rows, err := compact.Verify(b.Meta, root, [][]byte{dvm.SC_Meta_Key(scid)})
	if err != nil {
		return nil, fmt.Errorf("contract metadata: %w", err)
	}
	trusted, err := dataRoot(rows[0])
	if err != nil {
		return nil, err
	}
	return compact.Verify(b.Data, trusted, keys)
}
