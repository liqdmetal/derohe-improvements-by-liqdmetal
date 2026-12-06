package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/creachadair/jrpc2"
	"github.com/deroproject/derohe/stateproof"
)

const (
	maxSCProofParams = 64 << 10
	maxSCProofCalls  = 2
	scProofTimeout   = 10 * time.Second
)

// Both method aliases share the node's proof budget across connections.
var scProofSlots = make(chan struct{}, maxSCProofCalls)
var errSCProofBusy = jrpc2.Errorf(-32001, "state proof service busy; retry later")

type GetSCProofParams struct {
	TopoHeight *int64   `json:"topoheight"`
	SCID       string   `json:"scid"`
	SCMetaRoot string   `json:"sc_meta_root"`
	Keys       []string `json:"keys"`
}

func (p *GetSCProofParams) UnmarshalJSON(raw []byte) error {
	if len(raw) > maxSCProofParams {
		return errors.New("state proof parameters exceed 64 KiB")
	}
	type params GetSCProofParams
	return json.Unmarshal(raw, (*params)(p))
}

// GetSCProof proves the requested raw DVM keys under the caller's SC_META pin.
func GetSCProof(ctx context.Context, p GetSCProofParams) (stateproof.Bundle, error) {
	if err := ctx.Err(); err != nil {
		return stateproof.Bundle{}, err
	}
	select {
	case scProofSlots <- struct{}{}:
		defer func() { <-scProofSlots }()
	default:
		return stateproof.Bundle{}, errSCProofBusy
	}
	ctx, cancel := context.WithTimeout(ctx, scProofTimeout)
	defer cancel()
	if p.TopoHeight == nil || *p.TopoHeight < 0 {
		return stateproof.Bundle{}, errors.New("an explicit nonnegative topoheight is required")
	}
	scid, err := stateproof.ParseHash(p.SCID)
	if err != nil {
		return stateproof.Bundle{}, fmt.Errorf("scid: %w", err)
	}
	root, err := stateproof.ParseHash(p.SCMetaRoot)
	if err != nil {
		return stateproof.Bundle{}, fmt.Errorf("sc_meta_root: %w", err)
	}
	keys, err := stateproof.ParseKeys(p.Keys)
	if err != nil {
		return stateproof.Bundle{}, err
	}
	if err := ctx.Err(); err != nil {
		return stateproof.Bundle{}, err
	}
	return proofForStableVersion(ctx, func() (uint64, error) {
		return stateProofVersion(*p.TopoHeight)
	}, func(version uint64) (stateproof.Bundle, error) {
		snapshot, err := chain.Store.Balance_store.LoadSnapshot(version)
		if err != nil {
			return stateproof.Bundle{}, err
		}
		return stateproof.Prove(ctx, snapshot, root, scid, keys)
	})
}

// The immutable snapshot can be read without holding up block processing.
// Confirm its topoheight still names that version before returning the proof.
func proofForStableVersion(ctx context.Context, resolve func() (uint64, error), prove func(uint64) (stateproof.Bundle, error)) (stateproof.Bundle, error) {
	version, err := resolve()
	if err != nil {
		return stateproof.Bundle{}, err
	}
	if err := ctx.Err(); err != nil {
		return stateproof.Bundle{}, err
	}
	bundle, err := prove(version)
	if err != nil {
		return stateproof.Bundle{}, err
	}
	if err := ctx.Err(); err != nil {
		return stateproof.Bundle{}, err
	}
	current, err := resolve()
	if err != nil {
		return stateproof.Bundle{}, err
	}
	if current != version {
		return stateproof.Bundle{}, errors.New("snapshot changed during proof generation; retry")
	}
	if err := ctx.Err(); err != nil {
		return stateproof.Bundle{}, err
	}
	return bundle, nil
}

func stateProofVersion(height int64) (uint64, error) {
	chain.RLock()
	defer chain.RUnlock()
	// Pruning rewrites earlier topo records to point at the boundary snapshot.
	if height < chain.Pruned {
		return 0, errors.New("requested topoheight precedes the retained snapshot history")
	}
	if height > chain.Load_TOPO_HEIGHT() {
		return 0, errors.New("requested topoheight is above the local chain tip")
	}
	record, err := chain.Store.Topo_store.Read(height)
	if err != nil {
		return 0, err
	}
	// Zero would ask Graviton for its latest version.
	if record.State_Version == 0 {
		return 0, errors.New("no committed snapshot at requested topoheight")
	}
	return record.State_Version, nil
}
