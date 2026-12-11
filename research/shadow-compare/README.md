# HF3 shadow compare

Compare two independently exported checkpoint manifests for **the same HF3 network and genesis**, with topology heights aligned. The program keeps block ID and state-root differences separate. Missing checkpoints or missing state roots are inconclusive, not passing results. It does not contact nodes, fetch data or start a network process.

Build with `go build -mod=vendor -o shadow-compare ./research/shadow-compare`. Then run `./shadow-compare baseline.json candidate.json`. The command emits JSON and exits 0 for matching complete records, 1 for an observed mismatch, 2 for insufficient evidence, or 3 for incompatible or invalid inputs.

Both files use schema `dero-hf3-shadow-v1` and contain `network`, `genesis_id` (64 lowercase hex characters), `revision` (40 lowercase hex characters), `binary_sha256` (64 lowercase hex characters) and a `checkpoints` array with `topoheight`, `block_id` (64 lowercase hex characters), and optionally `state_root` (same length). Compare only state roots from the same agreed source and snapshot semantics. Use actual export provenance and independently confirm binary digests outside this tool.

This is an offline evidence comparator, not a live node dashboard, a validation oracle, or proof of network consensus. On a real shadow run, freeze the requested anchors before collecting results, record data provenance, and report the time interval and anything skipped. The integrated tests use synthetic evidence only.
