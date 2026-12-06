package graviton

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
)

// ErrValueTooLarge signals that a membership read exceeded its value budget.
var ErrValueTooLarge = errors.New("leaf value exceeds membership read limit")

// GetTreeForProof opens the named tree without eagerly hashing its children.
// GenerateBoundedMembership authenticates the path against the caller's root.
func (s *Snapshot) GetTreeForProof(name string) (*Tree, error) {
	version, err := s.GetTreeHighestVersion(name)
	if err != nil {
		return nil, err
	}
	tree, err := s.openTreeVersion(name, version, false)
	if err == nil && (tree == nil || tree.root == nil) {
		return nil, ErrCorruption
	}
	return tree, err
}

// MarshalMembershipBounded emits the standard native membership encoding.
// It checks both remaining budgets before allocating the output buffer.
func (p *Proof) MarshalMembershipBounded(maxValueBytes, maxBytes int) ([]byte, error) {
	if p.ptype != member || len(p.trace) < 1 || len(p.trace) > HASHSIZE_BITS {
		return nil, errors.New("expected a native membership proof")
	}
	if len(p.value) > maxValueBytes || len(p.value) > maxBytes {
		return nil, ErrValueTooLarge
	}
	var tmp [binary.MaxVarintLen64]byte
	header := 2 + HASHSIZE + binary.PutUvarint(tmp[:], uint64(len(p.trace))) + binary.PutUvarint(tmp[:], uint64(len(p.value)))
	for _, hash := range p.trace {
		if !bytes.Equal(hash, zerosHash[:]) {
			header += HASHSIZE
		}
	}
	if header > maxBytes-len(p.value) {
		return nil, errors.New("native membership exceeds byte budget")
	}
	buf := bytes.NewBuffer(make([]byte, 0, header+len(p.value)))
	p.MarshalTo(buf)
	return buf.Bytes(), nil
}

// GenerateBoundedMembership authenticates one read from a committed tree.
// It reads sibling commitments from their parent records and checks the whole
// path against root. The target leaf's length is checked before reading its
// payload into memory. Callers should use a separate snapshot for each reader.
func (t *Tree) GenerateBoundedMembership(ctx context.Context, root [HASHSIZE]byte, key []byte, maxValueBytes int) (*Proof, error) {
	if maxValueBytes < 0 || maxValueBytes > MAX_VALUE_SIZE {
		return nil, errors.New("invalid membership value limit")
	}
	keyHash := sum(key)
	p := &Proof{version: 1}
	var next node = t.root
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		switch n := next.(type) {
		case nil:
			return nil, ErrNotFound
		case *inner:
			if len(p.trace) >= HASHSIZE_BITS || int(n.bit) != len(p.trace) {
				return nil, ErrCorruption
			}
			if err := n.load_partial(t.store); err != nil {
				return nil, err
			}
			var sibling node
			next, sibling = n.left, n.right
			if isBitSet(keyHash[:], uint(n.bit)) {
				next, sibling = n.right, n.left
			}
			var hash []byte
			switch s := sibling.(type) {
			case nil:
				hash = zerosHash[:]
			case *leaf:
				hash = s.hash[:]
			case *inner:
				hash = s.hash
			}
			if len(hash) != HASHSIZE {
				return nil, errors.New("sibling has no committed hash")
			}
			p.addTrace(hash)
		case *leaf:
			if n.loaded_partial {
				if err := n.loadLeafWithLimit(t.store, uint64(maxValueBytes)); err != nil {
					return nil, err
				}
			}
			if n.keyhash != keyHash {
				return nil, ErrNotFound
			}
			if len(n.value) > maxValueBytes {
				return nil, ErrValueTooLarge
			}
			p.addValue(n.value)
			if len(p.trace) == 0 || !p.verifyMembershipRaw(root, keyHash) {
				return nil, errors.New("membership does not match the expected root")
			}
			return p, nil
		default:
			return nil, ErrCorruption
		}
	}
}
