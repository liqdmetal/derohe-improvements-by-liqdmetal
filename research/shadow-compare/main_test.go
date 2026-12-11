package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func height(h uint64) *uint64 { return &h }
func hash(s string) string    { return strings.Repeat(s, 64) }
func sample() (plan, manifest, manifest) {
	b := build{strings.Repeat("2", 40), hash("3")}
	c := build{strings.Repeat("9", 40), hash("3")}
	p := plan{"dero-hf3-shadow-plan-v1", "synthetic", hash("1"), b, c, []*uint64{height(12)}}
	x := manifest{"dero-hf3-shadow-v1", p.Network, p.GenesisID, b, []checkpoint{{height(12), hash("4"), hash("5")}}}
	y := manifest{"dero-hf3-shadow-v1", p.Network, p.GenesisID, c, []checkpoint{{height(12), hash("4"), hash("5")}}}
	return p, x, y
}

func TestCoverageAndIdentities(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*plan, *manifest, *manifest)
		status string
		code   int
	}{
		{"match", func(p *plan, b, c *manifest) {}, "match", 0},
		{"same block different state", func(p *plan, b, c *manifest) { c.Checkpoints[0].StateRoot = hash("6") }, "mismatch", 1},
		{"different block", func(p *plan, b, c *manifest) { c.Checkpoints[0].BlockID = hash("6") }, "mismatch", 1},
		{"missing state", func(p *plan, b, c *manifest) { c.Checkpoints[0].StateRoot = "" }, "inconclusive", 2},
		{"both omit required anchor", func(p *plan, b, c *manifest) { p.Required = append(p.Required, height(13)) }, "inconclusive", 2},
		{"both empty", func(p *plan, b, c *manifest) { b.Checkpoints = nil; c.Checkpoints = nil }, "inconclusive", 2},
		{"wrong binary", func(p *plan, b, c *manifest) { c.BinarySHA = hash("6") }, "", 3},
		{"wrong network", func(p *plan, b, c *manifest) { c.Network = "other" }, "", 3},
		{"wrong genesis", func(p *plan, b, c *manifest) { c.GenesisID = hash("6") }, "", 3},
		{"no required heights", func(p *plan, b, c *manifest) { p.Required = nil }, "", 3},
		{"duplicate required height", func(p *plan, b, c *manifest) { p.Required = append(p.Required, height(12)) }, "", 3},
		{"duplicate recorded height", func(p *plan, b, c *manifest) { c.Checkpoints = append(c.Checkpoints, c.Checkpoints[0]) }, "", 3},
		{"extra anchors don't replace required", func(p *plan, b, c *manifest) { p.Required = []*uint64{height(13)} }, "inconclusive", 2},
		{"observed mismatch beats missing", func(p *plan, b, c *manifest) {
			p.Required = append(p.Required, height(13))
			c.Checkpoints[0].BlockID = hash("a")
		}, "mismatch", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, b, c := sample()
			tt.change(&p, &b, &c)
			dir := t.TempDir()
			paths := []string{filepath.Join(dir, "plan.json"), filepath.Join(dir, "base.json"), filepath.Join(dir, "candidate.json")}
			for i, v := range []interface{}{p, b, c} {
				raw, e := json.Marshal(v)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(paths[i], raw, 0600); e != nil {
					t.Fatal(e)
				}
			}
			var out, stderr bytes.Buffer
			if code := run(paths, &out, &stderr); code != tt.code {
				t.Fatalf("exit=%d stderr=%s report=%s", code, stderr.String(), out.String())
			}
			if tt.status != "" {
				var r report
				if e := json.Unmarshal(out.Bytes(), &r); e != nil || r.Status != tt.status || len(r.InputSHA256) != 3 {
					t.Fatalf("report=%s err=%v", out.String(), e)
				}
			}
		})
	}
}

func TestDuplicateKeyIsRejected(t *testing.T) {
	p := filepath.Join(t.TempDir(), "duplicate.json")
	if e := os.WriteFile(p, []byte(`{"schema":"a","SCHEMA":"b"}`), 0600); e != nil {
		t.Fatal(e)
	}
	var v plan
	if _, e := read(p, &v); e == nil || !strings.Contains(e.Error(), "duplicate JSON key") {
		t.Fatalf("err=%v", e)
	}
}
