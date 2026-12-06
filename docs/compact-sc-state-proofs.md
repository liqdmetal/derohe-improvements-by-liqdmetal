# Verifying compact HF4 contract reads

`DERO.GetSCProof` returns membership proofs for up to 64 existing keys of one smart contract at an explicit topoheight. A verifier supplies an independently trusted **SC_META component root**, the contract ID and the ordered keys. It first authenticates the contract's metadata, takes the data-tree hash from those authenticated 33 bytes, then verifies each returned value using Graviton's native membership verifier.

## Try an offline snapshot

Build the command with `go build -mod=vendor -o hf4-stateproof ./cmd/hf4-stateproof`. Use a stopped, trusted copy of the node's `balances` directory. The CLI opens the committed store read-only. Select the **Graviton state version** from the topo record for the block you trust. This number can differ from both block height and topoheight. Set `SCID` to the selected contract ID and `KEY_HEX` to an existing raw key, both in hex.

```sh
pin=$(./hf4-stateproof pin -store "$BALANCES_COPY" -version "$STATE_VERSION")
./hf4-stateproof prove -store "$BALANCES_COPY" -version "$STATE_VERSION" \
  -root "$pin" -scid "$SCID" "$KEY_HEX" > state.proof.json
./hf4-stateproof verify -root "$pin" -scid "$SCID" "$KEY_HEX" < state.proof.json
```

Verification emits an ordered JSON array of raw hex values, including DVM type tags. Missing contracts or keys fail the entire request.

## Query a node

Use the same pin from the trusted checkpoint and the corresponding topoheight. A proof-serving peer can be untrusted. The following command uses `jq` to construct the request and pass the result to the offline verifier.

```sh
jq -nc --arg pin "$pin" --arg scid "$SCID" --arg key "$KEY_HEX" --argjson height "$TOPOHEIGHT" \
  '{jsonrpc:"2.0",id:1,method:"DERO.GetSCProof",params:{topoheight:$height,sc_meta_root:$pin,scid:$scid,keys:[$key]}}' \
  | curl --fail --silent --show-error -H 'Content-Type: application/json' --data-binary @- "$NODE/json_rpc" \
  | jq -ec '.result // error(.error.message)' \
  | ./hf4-stateproof verify -root "$pin" -scid "$SCID" "$KEY_HEX"
```

HF4's combined balance/state hash is the XOR of two component roots. It does not independently pin SC_META. A pin obtained from the proof-serving peer only establishes internal consistency with that peer. Operators select the block and refresh pins after a reorg. Historical proofs remain valid under their original pins.

A pruned node can serve its retained boundary height and later snapshots. Requests for earlier history require a node that retains the selected snapshot.

## What gets smaller

The compact encoding omits unused bytes of the native sibling bitmap. In a batch, it also reuses the common leading siblings of consecutive proofs. All information needed to verify is in the current response and the caller's expected root, SCID and keys. The response has two base64 fields, `meta` and `data`. Both use the compact v1 membership codec. The encoder carries the complete raw values. The verifier bounds the input and reconstructs native Graviton proofs before authenticating them.

| Read | Native proof result JSON | Compact proof result JSON |
| --- | ---: | ---: |
| One DVM key in a 256-key disk fixture | 592 B | 510 B |
| Eight distinct DVM keys in that fixture | 3,833 B | 3,082 B |

Each comparison includes a single SC_META proof and the same values on both sides. The batch baseline uses an array of individually encoded native data proofs. The disk-fixture CLI sizes include the terminal newline. The common JSON-RPC envelope, request and transport are excluded. Existing GetSC responses carry plain values and have a different trust model.

The request accepts 1–64 keys of 1–448 bytes each. The codec caps each value at 1 MiB, and caps the packed data and expanded native batch at 8 MiB each. Nonmembership, wallet transaction proofs and private migration-claim circuits use separate formats. This addition reads existing state and requires no fork activation.

```sh
go test -mod=vendor ./stateproof/... ./cmd/hf4-stateproof ./cmd/derod/rpc
go test -mod=vendor -run 'TestBoundedMembershipLeavesStayLazy|TestPinnedReadersDuringCommits' github.com/deroproject/graviton
```
