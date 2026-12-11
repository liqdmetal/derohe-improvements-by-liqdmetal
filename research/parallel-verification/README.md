# Parallel proof verification: HF3 research plan

**Status:** standalone scheduling lab, not a cryptographic verifier implementation or an HF3 release. No consensus, proof-format, or wallet changes are enabled by this branch.

## What can be parallelized

Schedule independent checks through an existing, compatible verifier. Each submitted proof retains its own result and input index. This differs from combining multiple proofs into a single batch-verification equation, which is out of scope. No proof bytes, challenge transcript, validation rule, or block format changes in the scheduling design.

This branch is pinned to the DERO Project's [HF3 follow-up release (Release153)](https://github.com/deroproject/derohe/releases/tag/Release153), commit `0e8a90770b2817e6857af03f1c5642cb7913815f`. The [DERO-Foundation release lineage](https://github.com/DEROFDN/derohe/releases/tag/Release153) carries the same release label at a different commit; do not mix artifacts or results across them.

## Browser and light-client work

The public [derohe-rs WASM code](https://github.com/liqdmetal/derohe-rs/blob/89124feafe034de838c85be7f5c22b6888ba5377/wasm-light-client/src/lib.rs#L255-L405) is the starting point for local verification of an existing DERO proof against the supplied statement. A wallet also needs a separately verified account of canonical-chain membership, transaction inclusion and state provenance. Verifying a proof supplied by a peer is not a confirmation or a verified balance. Client-side scheduling does not require a hard fork if it preserves the existing verification rules.

- [DERO developer toolkit](https://github.com/liqdmetal/dero-dev-tooling): SDK and simulated contract workflows, not the production verifier.
- [DERO Stargate diagrams](https://github.com/liqdmetal/DERO.STARGATE.DIAGRAMS): community diagrams for orientation; draft, not an audited specification.
- [Bulletproofs paper](https://eprint.iacr.org/2017/1066): scheme background. Implementations on different groups and with different transcripts are not interchangeable.

## Run the scheduling lab

From this directory, run `GO111MODULE=off go test -race`. The tests use synthetic callbacks, not cryptographic proofs. They check ordered agreement between sequential and parallel modes, preservation of reported errors, one evaluation per item, and configured limits. The lab is not integrated into the node or wallet.

## Evidence needed before claiming an improvement

1. Freeze the HF3 implementation revision and an authorized set of fixed, non-sensitive fixtures. Use the unmodified sequential verifier as the reference.
2. Run the same fixtures through the scheduled path and require identical per-item results, including errors and omissions. Review concurrency and mutable state separately. Do not call this a production consensus change or silently switch a live node to the experimental path.
3. Report the hardware, toolchain, fixture count, worker counts, elapsed time, and memory use for both paths. The local-verification design does not imply a measured speedup or an HF4 result.

No candidate verification optimization, mainnet build, compatibility claim, or performance figure is published here.
