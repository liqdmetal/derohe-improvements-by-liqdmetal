# HF3 consolidation candidate

This is an HF3-only review and test branch based on Release153 and the public HF3 improvements branch. It does not merge current fork main or the HF4 lines. No existing branch is removed, no fork schedule is changed, and it is not a network release.

## Consolidated

- Imported the offline conformance test file from `conformance-test-vectors` at `f85fa916e`. The copy on `feature/conformance-suite` has the identical blob; do not reimport it or copy its module/dependency changes.
- Imported only the two DVM test files from `feature/relayos-dvm` at `333b50c3f`. They compile and pass against the unchanged HF3 DVM. The runtime changes, module changes, and other ancestors of that branch are not included.
- Retained the proof-scheduling lab, made it build under the baseline Go language directive, and added the independent offline [shadow comparator](../shadow-compare/) with synthetic tests.
- The Release153 lineage already contains the inspected `community-dev` head. No separate merge needed for it.

## Explicitly held

Keep the community network branches, foundation line, and HF4 feature and archive branches on their own tracks. DVM-language, proof intrinsics, K0/consensus behavior, supply changes, proof-verifier hardening, P2P/wallet hardening, and decoy wallet changes need their own compatibility entries before any assembly into an HF3 candidate. The combined security PR is not a clean one-shot merge. No third-party enhanced-fork source was copied.

## Validation

Local scope: vendored Linux build for daemon and wallet CLI, Windows amd64 cross-build, targeted offline conformance/DVM/crypto/transaction/block tests, and race-enabled tests for both research helpers. A broad suite was not completed because a test attempted access to an external RPC. Actual shadow sync has not been performed. A useful next gate is comparing stock Release153 and this candidate on authorized offline exports at the same topology heights; equal records will not be a claim of deployment readiness.
