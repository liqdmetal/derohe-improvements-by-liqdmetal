package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/creachadair/jrpc2"
	"github.com/creachadair/jrpc2/server"
	"github.com/deroproject/derohe/blockchain"
	"github.com/deroproject/derohe/stateproof"
	"github.com/deroproject/derohe/stateproof/compact"
)

func TestSCProofAdmission(t *testing.T) {
	previous := chain
	chain = &blockchain.Blockchain{Pruned: 1}
	defer func() { chain = previous }()
	local := server.NewLocal(d, &server.LocalOptions{Server: &jrpc2.ServerOptions{Concurrency: 4}})
	defer local.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var h int64
	req := GetSCProofParams{TopoHeight: &h, SCID: strings.Repeat("00", 32), SCMetaRoot: strings.Repeat("00", 32), Keys: []string{"4305"}}
	done := make(chan error, maxSCProofCalls)
	// Keep the two admitted requests at a real storage boundary. On unlock,
	// their pruned height fails before a database handle is needed.
	chain.Lock()
	locked := true
	defer func() {
		if locked {
			chain.Unlock()
		}
	}()
	for _, method := range []string{"DERO.GetSCProof", "getscproof"} {
		go func(method string) {
			_, err := local.Client.Call(ctx, method, req)
			done <- err
		}(method)
	}
	for len(scProofSlots) < maxSCProofCalls {
		if ctx.Err() != nil {
			t.Fatal("registered calls did not enter proof service")
		}
		runtime.Gosched()
	}
	_, err := local.Client.Call(ctx, "getscproof", req)
	var busy *jrpc2.Error
	if !errors.As(err, &busy) || busy.Code != errSCProofBusy.Code {
		t.Fatalf("expected retryable busy code, got %v", err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := GetSCProof(cancelled, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("already-cancelled request: %v", err)
	}
	chain.Unlock()
	locked = false
	for i := 0; i < maxSCProofCalls; i++ {
		if err := <-done; err == nil || !strings.Contains(err.Error(), "retained snapshot history") {
			t.Fatalf("storage boundary: %v", err)
		}
	}
	if len(scProofSlots) != 0 {
		t.Fatal("proof slots were not released")
	}
}

func TestSCProofParameterSize(t *testing.T) {
	req := GetSCProofParams{SCID: strings.Repeat("a", 64), SCMetaRoot: strings.Repeat("b", 64)}
	for i := 0; i < stateproof.MaxKeys; i++ {
		req.Keys = append(req.Keys, strings.Repeat("a", compact.MaxKeyBytes*2))
	}
	full, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var parsed GetSCProofParams
	if err := json.Unmarshal(full, &parsed); err != nil || len(parsed.Keys) != stateproof.MaxKeys {
		t.Fatalf("maximum legal key array: %v", err)
	}
	const framing = `{"padding":""}`
	for _, size := range []int{maxSCProofParams, maxSCProofParams + 1} {
		raw := []byte(`{"padding":"` + strings.Repeat("a", size-len(framing)) + `"}`)
		if err := json.Unmarshal(raw, &parsed); (err == nil) != (size == maxSCProofParams) {
			t.Fatalf("parameter bytes %d: %v", size, err)
		}
	}
}

func TestSCProofRechecksMapping(t *testing.T) {
	for _, tc := range []struct {
		name        string
		replacement uint64
		resolveErr  error
		ok          bool
	}{
		{"same version", 41, nil, true},
		{"reorganized", 73, nil, false},
		{"height gone", 0, errors.New("topo record no longer retained"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := uint64(41)
			var currentErr error
			proof, err := proofForStableVersion(context.Background(), func() (uint64, error) {
				return current, currentErr
			}, func(version uint64) (stateproof.Bundle, error) {
				if version != 41 {
					t.Fatalf("built against version %d, want 41", version)
				}
				current, currentErr = tc.replacement, tc.resolveErr
				return stateproof.Bundle{Data: []byte{1}}, nil
			})
			if (err == nil) != tc.ok || (len(proof.Data) > 0) != tc.ok {
				t.Fatalf("returned data=%v err=%v", proof.Data, err)
			}
		})
	}
}
