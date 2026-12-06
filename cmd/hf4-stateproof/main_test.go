package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/deroproject/derohe/config"
	"github.com/deroproject/derohe/dvm"
	"github.com/deroproject/derohe/stateproof"
	"github.com/deroproject/graviton"
)

// A native baseline carries one metadata membership and one membership per raw
// data key. Each proof includes its value exactly once, as in stateproof.Bundle.
type nativeResponse struct {
	Meta []byte   `json:"meta"`
	Data [][]byte `json:"data"`
}

type cliFixture struct {
	dir          string
	scid         [32]byte
	root         [32]byte
	version      uint64
	keys, values [][]byte
	native       nativeResponse
}

func stringVar(s string) []byte {
	return (dvm.Variable{Type: dvm.String, ValueString: s}).MarshalBinaryPanic()
}

func createCLIStore(t *testing.T) cliFixture {
	t.Helper()
	f := cliFixture{dir: t.TempDir(), scid: sha256.Sum256([]byte("hf4-stateproof-cli-contract"))}
	store, err := graviton.NewDiskStore(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	snapshot, err := store.LoadSnapshot(0)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := snapshot.GetTree(config.SC_META)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := snapshot.GetTree(string(f.scid[:]))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 256; i++ {
		key := stringVar(fmt.Sprintf("balance/%03d", i))
		digest := sha256.Sum256(key)
		value := stringVar(string(digest[:]))
		if err := tree.Put(key, value); err != nil {
			t.Fatal(err)
		}
		f.keys = append(f.keys, key)
		f.values = append(f.values, value)
	}
	dataRoot, err := tree.Hash()
	if err != nil {
		t.Fatal(err)
	}
	metadata := dvm.SC_META_DATA{DataHash: dataRoot}.MarshalBinaryGood()
	if err := meta.Put(dvm.SC_Meta_Key(f.scid), metadata); err != nil {
		t.Fatal(err)
	}
	f.root, err = meta.Hash()
	if err != nil {
		t.Fatal(err)
	}
	f.version, err = graviton.Commit(tree, meta)
	if err != nil {
		t.Fatal(err)
	}
	anchor, err := meta.GenerateProof(dvm.SC_Meta_Key(f.scid))
	if err != nil || !anchor.VerifyMembership(f.root, dvm.SC_Meta_Key(f.scid)) || !bytes.Equal(anchor.Value(), metadata) {
		t.Fatal("native metadata membership failed", err)
	}
	f.native.Meta = anchor.Marshal()
	for i, key := range f.keys[:8] {
		proof, err := tree.GenerateProof(key)
		if err != nil || !proof.VerifyMembership(dataRoot, key) || !bytes.Equal(proof.Value(), f.values[i]) {
			t.Fatal("native data membership failed", err)
		}
		f.native.Data = append(f.native.Data, proof.Marshal())
	}
	return f
}

func cliArgs(action string, f cliFixture, keys [][]byte) []string {
	args := []string{action}
	if action != "verify" {
		args = append(args, "-store", f.dir, "-version", strconv.FormatUint(f.version, 10))
	}
	if action != "pin" {
		args = append(args, "-root", hex.EncodeToString(f.root[:]), "-scid", hex.EncodeToString(f.scid[:]))
		for _, key := range keys {
			args = append(args, hex.EncodeToString(key))
		}
	}
	return args
}

func cli(t *testing.T, args []string, input []byte, shouldPass bool) []byte {
	t.Helper()
	var output bytes.Buffer
	err := run(args, bytes.NewReader(input), &output)
	if shouldPass && err != nil {
		t.Fatalf("%s failed: %v", args[0], err)
	}
	if !shouldPass && (err == nil || output.Len() != 0) {
		t.Fatalf("%s expected error and no output, got err=%v bytes=%d", args[0], err, output.Len())
	}
	return output.Bytes()
}

func TestCLIPinProveVerifyAndResponseBytes(t *testing.T) {
	f := createCLIStore(t)
	pin := string(cli(t, cliArgs("pin", f, nil), nil, true))
	if pin != fmt.Sprintf("%x\n", f.root) {
		t.Fatalf("unexpected CLI root %q", pin)
	}
	cases := []struct{ n, nativeBytes, compactBytes int }{{1, 592, 510}, {8, 3833, 3082}}
	for _, tc := range cases {
		n := tc.n
		packet := cli(t, cliArgs("prove", f, f.keys[:n]), nil, true)
		result := cli(t, cliArgs("verify", f, f.keys[:n]), packet, true)
		var got []string
		if err := json.Unmarshal(result, &got); err != nil || len(got) != n {
			t.Fatalf("invalid result for %d keys: %v", n, err)
		}
		for i, value := range f.values[:n] {
			if got[i] != hex.EncodeToString(value) {
				t.Fatalf("wrong raw DVM value at index %d", i)
			}
		}
		native := nativeResponse{Meta: f.native.Meta, Data: f.native.Data[:n]}
		var ordinary bytes.Buffer
		if err := json.NewEncoder(&ordinary).Encode(native); err != nil {
			t.Fatal(err)
		}
		if len(packet) != tc.compactBytes || ordinary.Len() != tc.nativeBytes {
			t.Fatalf("response byte count changed: native=%d compact=%d", ordinary.Len(), len(packet))
		}
		t.Logf("keys=%d full-JSON-bytes native=%d compact=%d (one SC_META anchor each; includes newline)", n, ordinary.Len(), len(packet))
	}
	reversed := [][]byte{f.keys[1], f.keys[0]}
	wire := cli(t, cliArgs("prove", f, reversed), nil, true)
	result := cli(t, cliArgs("verify", f, reversed), wire, true)
	if string(result) != fmt.Sprintf("[\"%x\",\"%x\"]\n", f.values[1], f.values[0]) {
		t.Fatal("verified values differ from reversed request order")
	}
	cli(t, cliArgs("verify", f, f.keys[:2]), wire, false)
	wrong := f
	wrong.root[0] ^= 1
	cli(t, cliArgs("prove", wrong, reversed), nil, false)
	cli(t, cliArgs("verify", wrong, reversed), wire, false)
	cli(t, cliArgs("prove", f, [][]byte{f.keys[0], stringVar("absent")}), nil, false)
	wrong = f
	wrong.scid[1] ^= 1
	cli(t, cliArgs("verify", wrong, reversed), wire, false)
}

func TestCLIRejectsStaleCommitmentAndKeepsOldVersion(t *testing.T) {
	f := createCLIStore(t)
	baseline := cli(t, cliArgs("prove", f, f.keys[:2]), nil, true)
	mutate := func() cliFixture {
		store, err := graviton.NewDiskStore(f.dir)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		snap, err := store.LoadSnapshot(f.version)
		if err != nil {
			t.Fatal(err)
		}
		tree, err := snap.GetTree(string(f.scid[:]))
		if err != nil {
			t.Fatal(err)
		}
		if err := tree.Put(f.keys[0], stringVar("changed")); err != nil {
			t.Fatal(err)
		}
		// Deliberately commit a changed data tree without updating SC_META.
		changed := f
		changed.version, err = graviton.Commit(tree)
		if err != nil || changed.version <= f.version {
			t.Fatal("failed to publish a distinct fixture version", err)
		}
		return changed
	}
	stale := mutate()
	cli(t, cliArgs("prove", stale, f.keys[:2]), nil, false)
	replayed := cli(t, cliArgs("prove", f, f.keys[:2]), nil, true)
	if !bytes.Equal(replayed, baseline) {
		t.Fatal("earlier immutable state version changed")
	}
	cli(t, cliArgs("verify", f, f.keys[:2]), replayed, true)
}

func TestCLIInputLimitsAndEmptyErrorOutput(t *testing.T) {
	f := createCLIStore(t)
	wire := cli(t, cliArgs("prove", f, f.keys[:stateproof.MaxKeys]), nil, true)
	cli(t, cliArgs("verify", f, f.keys[:stateproof.MaxKeys]), wire, true)
	for _, count := range []int{0, stateproof.MaxKeys + 1} {
		cli(t, cliArgs("prove", f, f.keys[:count]), nil, false)
		cli(t, cliArgs("verify", f, f.keys[:count]), wire, false)
	}
	cli(t, cliArgs("prove", f, [][]byte{make([]byte, 449)}), nil, false)
	cli(t, cliArgs("verify", f, f.keys[:1]), bytes.Repeat([]byte(" "), (12<<20)+1), false)
	cli(t, cliArgs("verify", f, f.keys[:1]), []byte("{"), false)
	invalid := cliArgs("prove", f, nil)
	invalid = append(invalid, strings.Repeat("x", 4))
	cli(t, invalid, nil, false)
}
