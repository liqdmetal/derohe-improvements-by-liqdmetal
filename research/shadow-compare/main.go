// Command shadow-compare compares offline DERO HF3 snapshot exports against a fixed plan.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

type build struct {
	Revision  string `json:"revision"`
	BinarySHA string `json:"binary_sha256"`
}

type plan struct {
	Schema    string    `json:"schema"`
	Network   string    `json:"network"`
	GenesisID string    `json:"genesis_id"`
	Baseline  build     `json:"baseline"`
	Candidate build     `json:"candidate"`
	Required  []*uint64 `json:"required_topoheights"`
}

type checkpoint struct {
	TopoHeight *uint64 `json:"topoheight"`
	BlockID    string  `json:"block_id"`
	StateRoot  string  `json:"state_root,omitempty"`
}

type manifest struct {
	Schema    string `json:"schema"`
	Network   string `json:"network"`
	GenesisID string `json:"genesis_id"`
	build
	Checkpoints []checkpoint `json:"checkpoints"`
}

type finding struct {
	TopoHeight uint64 `json:"topoheight"`
	Field      string `json:"field"`
	Baseline   string `json:"baseline,omitempty"`
	Candidate  string `json:"candidate,omitempty"`
}

type report struct {
	Status        string            `json:"status"`
	Baseline      build             `json:"baseline"`
	Candidate     build             `json:"candidate"`
	InputSHA256   map[string]string `json:"input_files_sha256"`
	Requested     int               `json:"requested_checkpoints"`
	Compared      int               `json:"block_ids_compared"`
	StateCompared int               `json:"state_roots_compared"`
	ExtraIgnored  int               `json:"extra_observations_ignored"`
	Missing       []finding         `json:"missing"`
	Mismatches    []finding         `json:"mismatches"`
	Limit         string            `json:"limit"`
}

func validHex(s string, size int) bool {
	if len(s) != 2*size {
		return false
	}
	raw, err := hex.DecodeString(s)
	return err == nil && s == hex.EncodeToString(raw)
}

func validBuild(b build) bool { return validHex(b.Revision, 20) && validHex(b.BinarySHA, 32) }

func checkPlan(p plan) ([]uint64, error) {
	if p.Schema != "dero-hf3-shadow-plan-v1" || p.Network == "" || !validHex(p.GenesisID, 32) ||
		!validBuild(p.Baseline) || !validBuild(p.Candidate) || len(p.Required) == 0 || len(p.Required) > 10000 {
		return nil, errors.New("invalid plan schema, network, build identity, or required checkpoint count")
	}
	heights := make([]uint64, 0, len(p.Required))
	seen := make(map[uint64]bool, len(p.Required))
	for _, h := range p.Required {
		if h == nil || seen[*h] {
			return nil, errors.New("required topoheights must be non-null and unique")
		}
		seen[*h] = true
		heights = append(heights, *h)
	}
	sort.Slice(heights, func(i, j int) bool { return heights[i] < heights[j] })
	return heights, nil
}

func checked(m manifest, p plan, want build) (map[uint64]checkpoint, error) {
	if m.Schema != "dero-hf3-shadow-v1" || m.Network != p.Network || m.GenesisID != p.GenesisID ||
		m.build != want || len(m.Checkpoints) > 10000 {
		return nil, errors.New("manifest network, genesis, schema, or build does not match the plan, or checkpoint limit exceeded")
	}
	out := make(map[uint64]checkpoint, len(m.Checkpoints))
	for _, c := range m.Checkpoints {
		if c.TopoHeight == nil || !validHex(c.BlockID, 32) || (c.StateRoot != "" && !validHex(c.StateRoot, 32)) {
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

func compare(p plan, base, candidate manifest) (report, error) {
	heights, e := checkPlan(p)
	if e != nil {
		return report{}, e
	}
	b, e := checked(base, p, p.Baseline)
	if e != nil {
		return report{}, fmt.Errorf("baseline: %w", e)
	}
	c, e := checked(candidate, p, p.Candidate)
	if e != nil {
		return report{}, fmt.Errorf("candidate: %w", e)
	}
	r := report{Status: "match", Baseline: p.Baseline, Candidate: p.Candidate, Requested: len(heights),
		ExtraIgnored: len(b) + len(c), Missing: []finding{}, Mismatches: []finding{},
		Limit: "Matches are limited to the required checkpoints and declared artifacts. This tool does not authenticate exports or validate the chain."}
	for _, h := range heights {
		x, xb := b[h]
		y, yc := c[h]
		if xb {
			r.ExtraIgnored--
		}
		if yc {
			r.ExtraIgnored--
		}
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
			continue
		}
		r.StateCompared++
		if x.StateRoot != y.StateRoot {
			r.Mismatches = append(r.Mismatches, finding{h, "state_root", x.StateRoot, y.StateRoot})
		}
	}
	if len(r.Missing) != 0 {
		r.Status = "inconclusive"
	}
	if len(r.Mismatches) != 0 {
		r.Status = "mismatch"
	}
	return r, nil
}

// Prevent duplicate (including case-variant) keys from silently overriding evidence.
func oneValue(d *json.Decoder, depth int) error {
	if depth > 32 {
		return errors.New("manifest nesting too deep")
	}
	t, e := d.Token()
	if e != nil {
		return e
	}
	switch t {
	case json.Delim('{'):
		keys := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			if e != nil {
				return e
			}
			s, ok := k.(string)
			if !ok {
				return errors.New("invalid object key")
			}
			fold := strings.ToLower(s)
			if keys[fold] {
				return fmt.Errorf("duplicate JSON key %q", s)
			}
			keys[fold] = true
			if e = oneValue(d, depth+1); e != nil {
				return e
			}
		}
		_, e = d.Token()
		return e
	case json.Delim('['):
		for d.More() {
			if e = oneValue(d, depth+1); e != nil {
				return e
			}
		}
		_, e = d.Token()
		return e
	}
	return nil
}

func read(path string, into interface{}) (string, error) {
	const limit = 4 << 20
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil {
		return "", e
	}
	if len(raw) > limit {
		return "", errors.New("input exceeds 4 MiB")
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	if e = oneValue(check, 0); e != nil {
		return "", e
	}
	if _, e = check.Token(); e != io.EOF {
		return "", errors.New("unexpected data after JSON document")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(into); e != nil {
		return "", e
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}

func run(args []string, out, stderr io.Writer) int {
	if len(args) != 3 {
		fmt.Fprintln(stderr, "usage: shadow-compare PLAN.json BASELINE.json CANDIDATE.json")
		return 3
	}
	var p plan
	var b, c manifest
	digests := map[string]string{}
	for i, x := range []struct {
		name string
		into interface{}
	}{{"plan", &p}, {"baseline", &b}, {"candidate", &c}} {
		sha, e := read(args[i], x.into)
		if e != nil {
			fmt.Fprintf(stderr, "%s: %v\n", x.name, e)
			return 3
		}
		digests[x.name] = sha
	}
	r, e := compare(p, b, c)
	if e != nil {
		fmt.Fprintln(stderr, e)
		return 3
	}
	r.InputSHA256 = digests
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
