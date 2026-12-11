package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sample() manifest {
	h := uint64(12)
	return manifest{Schema: "dero-hf3-shadow-v1", Network: "synthetic", GenesisID: strings.Repeat("1", 64),
		Revision: strings.Repeat("2", 40), BinarySHA: strings.Repeat("3", 64),
		Checkpoints: []checkpoint{{&h, strings.Repeat("4", 64), strings.Repeat("5", 64)}}}
}

func TestOfflineCases(t *testing.T) {
	for _, row := range []struct {
		name   string
		mutate func(*manifest)
		status string
		code   int
	}{
		{"match", func(c *manifest) {}, "match", 0},
		{"same block different state", func(c *manifest) { c.Checkpoints[0].StateRoot = strings.Repeat("6", 64) }, "mismatch", 1},
		{"different block", func(c *manifest) { c.Checkpoints[0].BlockID = strings.Repeat("6", 64) }, "mismatch", 1},
		{"missing state", func(c *manifest) { c.Checkpoints[0].StateRoot = "" }, "inconclusive", 2},
		{"no checkpoints", func(c *manifest) { c.Checkpoints = nil }, "inconclusive", 2},
		{"different network", func(c *manifest) { c.Network = "other" }, "", 3},
		{"duplicate topoheight", func(c *manifest) { c.Checkpoints = append(c.Checkpoints, c.Checkpoints[0]) }, "", 3},
		{"omitted topoheight", func(c *manifest) { c.Checkpoints[0].TopoHeight = nil }, "", 3},
	} {
		t.Run(row.name, func(t *testing.T) {
			base, c := sample(), sample()
			row.mutate(&c)
			dir := t.TempDir()
			paths := []string{filepath.Join(dir, "base.json"), filepath.Join(dir, "candidate.json")}
			for i, m := range []manifest{base, c} {
				data, e := json.Marshal(m)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(paths[i], data, 0600); e != nil {
					t.Fatal(e)
				}
			}
			var out, stderr bytes.Buffer
			if code := run(paths, &out, &stderr); code != row.code {
				t.Fatalf("exit=%d stderr=%s report=%s", code, stderr.String(), out.String())
			}
			if row.status != "" {
				var r report
				if e := json.Unmarshal(out.Bytes(), &r); e != nil || r.Status != row.status {
					t.Fatalf("report=%s err=%v", out.String(), e)
				}
			}
		})
	}
}
