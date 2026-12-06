// Package compact encodes batches of Graviton v1 membership proofs for one trusted tree root.
package compact

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/deroproject/graviton"
)

const (
	single = 0xa0
	batch  = 0xa1

	MaxProofs     = 128
	MaxKeyBytes   = 448
	MaxValueBytes = 1 << 20
	MaxBytes      = 8 << 20
	maxDepth      = 256
)

type reader []byte

func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || len(*r) < n {
		return nil, errors.New("truncated proof")
	}
	part := (*r)[:n]
	*r = (*r)[n:]
	return part, nil
}

func (r *reader) number(limit int) (int, error) {
	n, size := binary.Uvarint(*r)
	if size < 1 || n > uint64(limit) || (size > 1 && (*r)[size-1] == 0) {
		return 0, errors.New("invalid, nonminimal, or oversized unsigned integer")
	}
	*r = (*r)[size:]
	return int(n), nil
}

func number(dst []byte, n int) []byte {
	var buf [binary.MaxVarintLen64]byte
	size := binary.PutUvarint(buf[:], uint64(n))
	return append(dst, buf[:size]...)
}

type path struct {
	depth    int
	bitmap   []byte
	siblings [maxDepth][]byte // nil identifies an implicit native empty sibling.
	value    []byte
}

func (p *path) present(i int) bool {
	return p.bitmap[i/8]&(0x80>>uint(i%8)) != 0
}

func commonDepth(a, b *path) int {
	i := 0
	for i < a.depth && i < b.depth && bytes.Equal(a.siblings[i], b.siblings[i]) {
		i++
	}
	return i
}

// Native v1 always writes a 32-byte bitmap. Compact v1 omits the unused tail.
// A reference to the previous path can only cover matching sibling presence bits.
func readPath(r *reader, previous *path, native bool) (*path, error) {
	depth, err := r.number(maxDepth)
	if err != nil || depth == 0 {
		return nil, errors.New("invalid proof depth")
	}
	width := (depth + 7) / 8
	bitmapBytes := width
	if native {
		bitmapBytes = 32
	}
	bits, err := r.take(bitmapBytes)
	if err != nil {
		return nil, err
	}
	for _, tail := range bits[width:] {
		if tail != 0 {
			return nil, errors.New("nonzero native bitmap tail")
		}
	}
	if rem := depth % 8; rem != 0 && bits[width-1]&(0xff>>uint(rem)) != 0 {
		return nil, errors.New("nonzero bitmap padding")
	}
	p := &path{depth: depth, bitmap: bits[:width]}
	shared := 0
	if previous != nil {
		shared, err = r.number(depth)
		if err != nil || shared > previous.depth {
			return nil, errors.New("invalid shared depth")
		}
	}
	for i := 0; i < depth; i++ {
		if i < shared {
			if p.present(i) != previous.present(i) {
				return nil, errors.New("shared bitmap prefix mismatch")
			}
			p.siblings[i] = previous.siblings[i]
		} else if p.present(i) {
			p.siblings[i], err = r.take(32)
			if err != nil {
				return nil, err
			}
		}
	}
	if previous != nil && commonDepth(previous, p) != shared {
		return nil, errors.New("nonmaximal shared depth")
	}
	size, err := r.number(MaxValueBytes)
	if err != nil {
		return nil, err
	}
	p.value, err = r.take(size)
	return p, err
}

func (p *path) appendTo(out []byte, previous *path, native bool) []byte {
	if native {
		out = append(out, 1, 1) // version 1, membership.
	}
	out = number(out, p.depth)
	out = append(out, p.bitmap...)
	shared := 0
	if native {
		var zeros [32]byte
		out = append(out, zeros[:32-len(p.bitmap)]...)
	} else if previous != nil {
		shared = commonDepth(previous, p)
		out = number(out, shared)
	}
	for _, sibling := range p.siblings[shared:p.depth] {
		out = append(out, sibling...)
	}
	out = number(out, len(p.value))
	return append(out, p.value...)
}

// Call only after readPath has validated every boundary and the full native shape.
// Round-tripping also rejects explicitly encoded empty siblings.
func canonicalNative(raw []byte) (*graviton.Proof, error) {
	proof := graviton.NewProof()
	if err := proof.Unmarshal(raw); err != nil {
		return nil, err
	}
	if !bytes.Equal(raw, proof.Marshal()) {
		return nil, errors.New("noncanonical native membership proof")
	}
	return proof, nil
}

// Encode packs canonical native membership proofs, preserving their input order.
// The caller must use Verify with an independently trusted root to authenticate them.
func Encode(nativeMemberships [][]byte) ([]byte, error) {
	count := len(nativeMemberships)
	if count == 0 || count > MaxProofs {
		return nil, errors.New("invalid membership count")
	}
	total := 0
	for _, raw := range nativeMemberships {
		if len(raw) > MaxBytes-total {
			return nil, errors.New("native membership batch exceeds size limit")
		}
		total += len(raw)
	}
	return encodePaths(context.Background(), count, total, func(i, remaining int) ([]byte, error) {
		return nativeMemberships[i], nil
	}, true)
}

// EncodeGenerated writes one native membership at a time. The callback
// receives the remaining native-byte budget. Only the previous path is
// retained to encode shared siblings; bytes emitted match Encode.
func EncodeGenerated(ctx context.Context, count int, generate func(i, remaining int) (*graviton.Proof, error)) ([]byte, error) {
	if count < 1 || count > MaxProofs {
		return nil, errors.New("invalid membership count")
	}
	return encodePaths(ctx, count, 0, func(i, remaining int) ([]byte, error) {
		p, err := generate(i, remaining)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return nil, errors.New("missing generated proof")
		}
		return p.MarshalMembershipBounded(MaxValueBytes, remaining)
	}, false)
}

func encodePaths(ctx context.Context, count, capacity int, source func(i, remaining int) ([]byte, error), checkCanonical bool) ([]byte, error) {
	out := make([]byte, 0, capacity)
	if count == 1 {
		out = append(out, single)
	} else {
		out = number(append(out, batch), count)
	}
	var previous *path
	remaining := MaxBytes
	for i := 0; i < count; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raw, err := source(i, remaining)
		if err != nil {
			return nil, err
		}
		if len(raw) > remaining {
			return nil, errors.New("native membership batch exceeds size limit")
		}
		remaining -= len(raw)
		if len(raw) < 2 || raw[0] != 1 || raw[1] != 1 {
			return nil, errors.New("expected Graviton v1 membership")
		}
		r := reader(raw[2:])
		p, err := readPath(&r, nil, true)
		if err != nil {
			return nil, err
		}
		if len(r) != 0 {
			return nil, errors.New("trailing native proof bytes")
		}
		if checkCanonical {
			if _, err := canonicalNative(raw); err != nil {
				return nil, err
			}
		}
		out = p.appendTo(out, previous, false)
		previous = p
	}
	if len(out) > MaxBytes {
		return nil, errors.New("compact batch exceeds size limit")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *path) nativeSize() int {
	var buf [binary.MaxVarintLen64]byte
	size := 2 + binary.PutUvarint(buf[:], uint64(p.depth)) + 32
	for _, sibling := range p.siblings[:p.depth] {
		size += len(sibling)
	}
	return size + binary.PutUvarint(buf[:], uint64(len(p.value))) + len(p.value)
}

// Verify returns values in requested key order only after every membership
// verifies against trustedRoot. No prior message is needed to decode a batch.
func Verify(wire []byte, trustedRoot [32]byte, orderedKeys [][]byte) ([][]byte, error) {
	if len(wire) == 0 || len(wire) > MaxBytes || len(orderedKeys) == 0 || len(orderedKeys) > MaxProofs {
		return nil, errors.New("invalid wire size or expected key count")
	}
	r := reader(wire[1:])
	switch wire[0] {
	case single:
		if len(orderedKeys) != 1 {
			return nil, errors.New("singleton key count mismatch")
		}
	case batch:
		count, err := r.number(MaxProofs)
		if err != nil || count < 2 || count != len(orderedKeys) {
			return nil, errors.New("batch key count mismatch")
		}
	default:
		return nil, errors.New("unknown compact proof version")
	}
	for _, key := range orderedKeys {
		if len(key) > MaxKeyBytes {
			return nil, errors.New("query key too large")
		}
	}
	values := make([][]byte, len(orderedKeys))
	var previous *path
	expanded := 0
	for i, key := range orderedKeys {
		p, err := readPath(&r, previous, false)
		if err != nil {
			return nil, err
		}
		size := p.nativeSize()
		if size > MaxBytes-expanded {
			return nil, errors.New("expanded native batch exceeds size limit")
		}
		expanded += size
		raw := p.appendTo(make([]byte, 0, size), nil, true)
		proof, err := canonicalNative(raw)
		if err != nil {
			return nil, err
		}
		if !proof.VerifyMembership(trustedRoot, key) {
			return nil, fmt.Errorf("membership does not verify for key %d", i)
		}
		values[i] = proof.Value()
		previous = p
	}
	if len(r) != 0 {
		return nil, errors.New("trailing compact proof bytes")
	}
	return values, nil
}
