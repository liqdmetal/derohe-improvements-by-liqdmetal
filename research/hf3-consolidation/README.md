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

## Reproducible runtime comparison

Built stock Release153 (`0e8a90770b2817e6857af03f1c5642cb7913815f`) and the initial candidate (`8b075ff17c6182c60015b2481843d510256ad32a`) from separate Git source exports. The subsequent checker/README revision changes only research and documentation files.

Environment: Go 1.27.5 on Linux amd64, `GOTOOLCHAIN=local`, `GOARCH=amd64`, `CGO_ENABLED=0`. Built once for each `GOOS=linux` and `GOOS=windows`. Go embeds source control metadata by default; `-buildvcs=false` was deliberate so the comparison measures the executable, not a revision label.

Run in each clean exported source directory, supplying a separate output directory for each source and OS:

```sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 GOTOOLCHAIN=local \
  go build -mod=vendor -trimpath -buildvcs=false -o OUT-LINUX/ ./cmd/derod ./cmd/dero-wallet-cli
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 GOTOOLCHAIN=local \
  go build -mod=vendor -trimpath -buildvcs=false -o OUT-WINDOWS/ ./cmd/derod ./cmd/dero-wallet-cli
```

Compared each stock executable directly to its candidate counterpart; all bytes were equal.

| Target | Matching SHA-256 |
|---|---|
| Linux daemon | `9b074e9b9206218bc2e32032ab8b1ac5c846aa16e50c1283ee1aaedf5bf4e07a` |
| Linux wallet CLI | `68d4c61043be0bcd2c043968fdfc7526865500645927e9f323b35614acad3fe6` |
| Windows daemon | `237e5208eb57285ec738e47002a9e4b6a2330cf5c80767ab5e3d2b152eb45405` |
| Windows wallet CLI | `da30bf3bca74fc2c6960742cac9ac6ab35fb62fde54b0ce8fceafd9b87c18eb3` |

The comparison is evidence for those exact builds, not a signed release. Windows binaries were cross-compiled, not executed on Windows. The offline test gate is:

```sh
go test -mod=vendor -short -count=1 -timeout=80s \
  ./tests/vectors ./dvm ./cryptography/crypto ./transaction ./block
go test -mod=vendor -race -count=1 \
  ./research/parallel-verification ./research/shadow-compare
```

Do not infer a full-suite pass. A broad suite attempted an external RPC; it was not repeated. The [shadow checker](../shadow-compare/) is now strict about a fixed checkpoint schedule, but still needs authorized real exports to close the shadow-sync gate.
