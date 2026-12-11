# HF3 offline shadow comparison

Freeze a comparison plan before collecting the two exports. The plan identifies the network and genesis, the two source revisions and binary SHA-256s, and the required topology heights. The checker does not infer coverage from the heights the two exporters happen to share. If both omit the same required height, it reports **inconclusive**.

## Run the synthetic example

From the repository root:

```sh
go run -mod=vendor ./research/shadow-compare \
  research/shadow-compare/examples/plan.json \
  research/shadow-compare/examples/baseline.json \
  research/shadow-compare/examples/candidate.json
go test -mod=vendor -race ./research/shadow-compare
```

The example identifiers and hashes are fictional. Its result should report one required checkpoint, one block ID compared and one state root compared. For an executable whose exit code is suitable for scripting, build with `go build -mod=vendor -o shadow-compare ./research/shadow-compare`.

| Exit | Result |
|---|---|
| 0 | Every required height was present on both sides, with equal block IDs and state roots. |
| 1 | At least one observed block ID or state root differs, including when other required records are missing. |
| 2 | No mismatch observed, but required checkpoint or state evidence is missing. |
| 3 | Bad input or an identity that does not match the plan. |

## Use real exports

1. Record a reviewed `dero-hf3-shadow-plan-v1` JSON file before collecting data. Set `network`, `genesis_id` (64 lowercase hex characters), `required_topoheights`, and the baseline and candidate `revision` (40 hex) and `binary_sha256` (64 hex). Planned heights must be unique.
2. Export each node independently to `dero-hf3-shadow-v1` JSON, including its corresponding identity and a `checkpoints` array. Each checkpoint has `topoheight`, `block_id` and `state_root`. Use the same state-root definition and capture point. If an export cannot produce the state root, omit it; do not substitute a different digest.
3. Keep the JSON report with the original inputs and separate export provenance. The report records the SHA-256 of all three input files; extra heights do not count toward coverage. Duplicate keys, duplicate heights and identity mismatches are errors.

The checker reads local files only. It does not contact nodes, authenticate exporters, validate a chain, or establish production readiness. Do not connect it to an unapproved RPC endpoint. The real-node experiment remains open.
