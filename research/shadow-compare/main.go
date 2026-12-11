// Command shadow-compare compares two offline DERO HF3 snapshot manifests.
package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
)

type checkpoint struct {
	TopoHeight *uint64 `json:"topoheight"`
	BlockID    string  `json:"block_id"`
	StateRoot  string  `json:"state_root,omitempty"`
}

type manifest struct {
	Schema      string       `json:"schema"`
	Network     string       `json:"network"`
	GenesisID   string       `json:"genesis_id"`
	Revision    string       `json:"revision"`
	BinarySHA   string       `json:"binary_sha256"`
	Checkpoints []checkpoint `json:"checkpoints"`
}

type finding struct {
	TopoHeight uint64 `json:"topoheight"`
	Field      string `json:"field"`
	Baseline   string `json:"baseline,omitempty"`
	Candidate  string `json:"candidate,omitempty"`
}

type report struct {
	Status             string    `json:"status"`
	BaselineRevision   string    `json:"baseline_revision"`
	BaselineBinarySHA  string    `json:"baseline_binary_sha256"`
	CandidateRevision  string    `json:"candidate_revision"`
	CandidateBinarySHA string    `json:"candidate_binary_sha256"`
	Compared           int       `json:"compared_checkpoints"`
	Missing            []finding `json:"missing"`
	Mismatches         []finding `json:"mismatches"`
	Limit              string    `json:"limit"`
}

func validHex(s string, bytes int) bool {
	if len(s) != 2*bytes {
		return false
	}
	raw, err := hex.DecodeString(s)
	return err == nil && s == hex.EncodeToString(raw)
}

func checked(m manifest) (map[uint64]checkpoint, error) {
	if m.Schema != "dero-hf3-shadow-v1" || m.Network == "" ||
		!validHex(m.GenesisID, 32) || !validHex(m.Revision, 20) ||
		!validHex(m.BinarySHA, 32) || len(m.Checkpoints) > 10000 {
		return nil, errors.New("invalid manifest schema, build identity, or checkpoint count")
	}
	out := make(map[uint64]checkpoint, len(m.Checkpoints))
	for _, c := range m.Checkpoints {
		if c.TopoHeight == nil || !validHex(c.BlockID, 32) ||
			(c.StateRoot != "" && !validHex(c.StateRoot, 32)) {
			return nil, errors.New("invalid checkpoint height or hash")
		}
		h := *c.TopoHeight
		if _, exists := out[h]; exists {
			return nil, fmt.Errorf("duplicate topoheight %d", h)
		}
		out[h] = c
	}
	return out, nil
}

func compare(base, candidate manifest) (report, error) {
	b, e := checked(base)
	if e != nil {
		return report{}, fmt.Errorf("baseline: %w", e)
	}
	c, e := checked(candidate)
	if e != nil {
		return report{}, fmt.Errorf("candidate: %w", e)
	}
	if base.Network != candidate.Network || base.GenesisID != candidate.GenesisID {
		return report{}, errors.New("manifests must describe the same network and genesis")
	}

	r := report{Status: "match", BaselineRevision: base.Revision, BaselineBinarySHA: base.BinarySHA,
		CandidateRevision: candidate.Revision, CandidateBinarySHA: candidate.BinarySHA, Missing: []finding{}, Mismatches: []finding{},
		Limit: "Equal exported records are not chain validation, proof parity, or mainnet readiness."}
	heights := make([]uint64, 0, len(b)+len(c))
	for h := range b {
		heights = append(heights, h)
	}
	for h := range c {
		if _, present := b[h]; !present {
			heights = append(heights, h)
		}
	}
	sort.Slice(heights, func(i, j int) bool { return heights[i] < heights[j] })
	for _, h := range heights {
		x, xb := b[h]
		y, yc := c[h]
		if !xb || !yc {
			r.Missing = append(r.Missing, finding{h, "checkpoint", x.BlockID, y.BlockID})
			continue
		}
		r.Compared++
		if x.BlockID != y.BlockID {
			r.Mismatches = append(r.Mismatches, finding{h, "block_id", x.BlockID, y.BlockID})
		}
		if x.StateRoot == "" || y.StateRoot == "" {
			r.Missing = append(r.Missing, finding{h, "state_root", x.StateRoot, y.StateRoot})
		} else if x.StateRoot != y.StateRoot {
			r.Mismatches = append(r.Mismatches, finding{h, "state_root", x.StateRoot, y.StateRoot})
		}
	}
	if r.Compared == 0 || len(r.Missing) != 0 {
		r.Status = "inconclusive"
	}
	if len(r.Mismatches) != 0 {
		r.Status = "mismatch"
	}
	return r, nil
}

func read(path string) (manifest, error) {
	const limit = 4 << 20
	var m manifest
	f, e := os.Open(path)
	if e != nil {
		return m, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil {
		return m, e
	}
	if len(raw) > limit {
		return m, errors.New("manifest exceeds 4 MiB")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(&m); e != nil {
		return m, e
	}
	var extra interface{}
	if e = d.Decode(&extra); e != io.EOF {
		return m, errors.New("unexpected data after manifest")
	}
	return m, nil
}

func run(args []string, out, stderr io.Writer) int {
	if len(args) != 2 {
		fmt.Fprintln(stderr, "usage: shadow-compare BASELINE.json CANDIDATE.json")
		return 3
	}
	base, e := read(args[0])
	if e != nil {
		fmt.Fprintln(stderr, e)
		return 3
	}
	candidate, e := read(args[1])
	if e != nil {
		fmt.Fprintln(stderr, e)
		return 3
	}
	r, e := compare(base, candidate)
	if e != nil {
		fmt.Fprintln(stderr, e)
		return 3
	}
	d := json.NewEncoder(out)
	d.SetIndent("", "  ")
	if e = d.Encode(r); e != nil {
		fmt.Fprintln(stderr, e)
		return 3
	}
	if r.Status == "mismatch" {
		return 1
	}
	if r.Status == "inconclusive" {
		return 2
	}
	return 0
}
func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
