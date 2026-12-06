package compact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/deroproject/graviton"
	"golang.org/x/crypto/blake2s"
)

type fixture struct {
	root              [32]byte
	keys, values, raw [][]byte
	tree              *graviton.Tree
}

func makeFixture(t *testing.T, count, valueSize int) fixture {
	t.Helper()
	store, err := graviton.NewMemStore()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	snap, err := store.LoadSnapshot(0)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := snap.GetTree("hf4-read-test")
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{tree: tree}
	for i := 0; i < count; i++ {
		key := []byte(fmt.Sprintf("balance/%03d", i))
		hash := sha256.Sum256(key)
		value := bytes.Repeat(hash[:], (valueSize+31)/32)[:valueSize]
		if err := tree.Put(key, value); err != nil {
			t.Fatal(err)
		}
		f.keys = append(f.keys, key)
		f.values = append(f.values, value)
	}
	f.root, err = tree.Hash()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range f.keys {
		p, err := tree.GenerateProof(key)
		if err != nil {
			t.Fatal(err)
		}
		f.raw = append(f.raw, p.Marshal())
	}
	return f
}

func copyBytes(b []byte) []byte { return append([]byte(nil), b...) }

func TestGeneratedMembershipBudgetAndCancellation(t *testing.T) {
	f := makeFixture(t, 2, MaxValueBytes)
	want, err := Encode(f.raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := EncodeGenerated(context.Background(), 2, func(i, remaining int) (*graviton.Proof, error) {
		if i == 1 && remaining != MaxBytes-len(f.raw[0]) {
			t.Fatalf("second native budget = %d", remaining)
		}
		return f.tree.GenerateProof(f.keys[i])
	})
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("generated encoding differs: %v", err)
	}
	if out, err := EncodeGenerated(context.Background(), MaxBytes/MaxValueBytes, func(i, remaining int) (*graviton.Proof, error) {
		return f.tree.GenerateProof(f.keys[0])
	}); err == nil || out != nil {
		t.Fatal("native framing above the aggregate budget was accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	out, err := EncodeGenerated(ctx, 2, func(i, remaining int) (*graviton.Proof, error) {
		calls++
		cancel()
		return f.tree.GenerateProof(f.keys[i])
	})
	if calls != 1 || !errors.Is(err, context.Canceled) || out != nil {
		t.Fatalf("cancellation: generated=%d err=%v", calls, err)
	}
}

func TestNativeMembershipAndSizes(t *testing.T) {
	f := makeFixture(t, 256, 32)
	cases := []struct {
		ids            []int
		native, packed int
	}{
		{[]int{0}, 324, 293},
		{[]int{0, 1, 2, 3, 4, 5, 6, 7}, 2656, 2374},
		{[]int{4, 4, 4}, 876, 333},
		{[]int{63, 62, 61}, 1004, 782},
	}
	for _, tc := range cases {
		ids := tc.ids
		var native, keys [][]byte
		total := 0
		for _, i := range ids {
			native = append(native, f.raw[i])
			keys = append(keys, f.keys[i])
			total += len(f.raw[i])
		}
		wire, err := Encode(native)
		if err != nil {
			t.Fatal(err)
		}
		values, err := Verify(wire, f.root, keys)
		if err != nil {
			t.Fatal(err)
		}
		if total != tc.native || len(wire) != tc.packed {
			t.Fatalf("unexpected bytes for %v: native=%d compact=%d", ids, total, len(wire))
		}
		for j, i := range ids {
			if !bytes.Equal(values[j], f.values[i]) {
				t.Fatal("incorrect result order or value")
			}
		}
		t.Logf("keys=%v native=%d compact=%d", ids, total, len(wire))
	}
}

func TestMustUseRightRootKeysAndEntireMessage(t *testing.T) {
	f := makeFixture(t, 12, 13)
	wire, err := Encode(f.raw[:2])
	if err != nil {
		t.Fatal(err)
	}
	wrong := f.root
	wrong[0] ^= 1
	check := func(w []byte, root [32]byte, keys [][]byte) {
		t.Helper()
		if got, err := Verify(w, root, keys); err == nil || got != nil {
			t.Fatalf("accepted invalid input (len=%d)", len(w))
		}
	}
	check(wire, wrong, f.keys[:2])
	check(wire, f.root, [][]byte{f.keys[1], f.keys[0]})
	check(wire, f.root, [][]byte{f.keys[0], f.keys[2]})
	check(wire, f.root, f.keys[:1])
	check(wire, f.root, nil)
	check(wire, f.root, [][]byte{make([]byte, MaxKeyBytes+1), f.keys[1]})
	check(append(copyBytes(wire), 0), f.root, f.keys[:2])
	for i := range wire {
		check(wire[:i], f.root, f.keys[:2])
		changed := copyBytes(wire)
		changed[i] ^= 1
		check(changed, f.root, f.keys[:2])
	}
}

func nativeRecord(depth, valueSize int) []byte {
	out := number([]byte{1, 1}, depth)
	out = append(out, make([]byte, 32)...)
	out = number(out, valueSize)
	return append(out, make([]byte, valueSize)...)
}

func TestSingleIsStrictlySmallerAtAllDepths(t *testing.T) {
	// These are syntactically canonical, unverified paths covering every bit boundary.
	for depth := 1; depth <= maxDepth; depth++ {
		native := nativeRecord(depth, 0)
		wire, err := Encode([][]byte{native})
		if err != nil || len(native)-len(wire) != 33-(depth+7)/8 {
			t.Fatalf("depth=%d native=%d compact=%d err=%v", depth, len(native), len(wire), err)
		}
	}
	f := makeFixture(t, 1, 0)
	wire, err := Encode(f.raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(wire, f.root, f.keys)
	if err != nil || len(got) != 1 || len(got[0]) != 0 {
		t.Fatal("single-leaf empty-value verification failed", err)
	}
}

func TestRejectMalformedNativeBeforeUnmarshal(t *testing.T) {
	f := makeFixture(t, 8, 8)
	proof := f.raw[0]
	for i := 0; i < len(proof); i++ {
		if _, err := Encode([][]byte{proof[:i]}); err == nil {
			t.Fatalf("accepted truncated native proof at %d", i)
		}
	}
	absent, err := f.tree.GenerateProof([]byte("missing"))
	if err != nil {
		t.Fatal(err)
	}
	small := nativeRecord(1, 0)
	invalidTail := copyBytes(small)
	invalidTail[4] = 1
	lowBit := copyBytes(small)
	lowBit[3] = 1
	badType := copyBytes(small)
	badType[1] = 3
	// A set bit with the actual implicit empty-sibling hash is redundant.
	empty := blake2s.Sum256(append([]byte{2}, make([]byte, 32)...))
	explicit := append(copyBytes(small[:35]), empty[:]...)
	explicit[3] = 0x80
	explicit = append(explicit, 0)
	badValue := append(copyBytes(small[:35]), 0x80, 0)
	for _, input := range [][]byte{
		nil, {2, 1, 1}, {1, 1, 0}, {1, 1, 0x81, 0}, {1, 1, 0x81, 0x02},
		invalidTail, lowBit, badType, absent.Marshal(), explicit, badValue,
		append(copyBytes(small), 0), nativeRecord(1, MaxValueBytes+1),
	} {
		if _, err := Encode([][]byte{input}); err == nil {
			t.Fatalf("accepted invalid native proof (len=%d)", len(input))
		}
	}
}

func TestBoundedExpansionAndCount(t *testing.T) {
	f := makeFixture(t, 1, (MaxBytes/MaxProofs)-16)
	rd := reader(f.raw[0][2:])
	p, err := readPath(&rd, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	wire := number([]byte{batch}, MaxProofs)
	var last *path
	var native, keys [][]byte
	for i := 0; i < MaxProofs; i++ {
		native = append(native, f.raw[0])
		keys = append(keys, f.keys[0])
		wire = p.appendTo(wire, last, false)
		last = p
	}
	if len(wire) > MaxBytes {
		t.Fatal("invalid bounded expansion fixture")
	}
	if values, err := Verify(wire, f.root, keys); err == nil || !strings.Contains(err.Error(), "expanded") || values != nil {
		t.Fatalf("expected expanded-size rejection: %v", err)
	}
	for _, raw := range [][][]byte{nil, native, make([][]byte, MaxProofs+1)} {
		if _, err := Encode(raw); err == nil {
			t.Fatal("accepted oversized or empty native batch")
		}
	}
	if _, err := Verify(make([]byte, MaxBytes+1), f.root, keys); err == nil {
		t.Fatal("accepted oversized compact batch")
	}
}

func TestRejectNoncanonicalCompact(t *testing.T) {
	// The two paths both have one implicit sibling. The second must use prefix 1.
	one := []byte{1, 0, 0}
	for _, badSecond := range [][]byte{
		{1, 0, 0, 0}, {1, 0, 2, 0}, {1, 0x80, 1, 0}, {1, 0, 0x81, 0, 0},
		{1, 0, 1, 0x80, 0}, {1, 0x01, 1, 0}, {1, 0, 1, 0xff, 0xff, 0xff, 0x7f},
	} {
		r := reader(one)
		prev, err := readPath(&r, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		r = reader(badSecond)
		if _, err := readPath(&r, prev, false); err == nil {
			t.Fatal("accepted noncanonical compact row", badSecond)
		}
	}
	f := makeFixture(t, 2, 8)
	for _, bad := range [][]byte{{0xff}, {batch, 1}, {batch, 0}, {batch, 0x82, 0}, {batch, 0x81, 1}} {
		if result, err := Verify(bad, f.root, f.keys); err == nil || result != nil {
			t.Fatal("accepted invalid batch header")
		}
	}
}
