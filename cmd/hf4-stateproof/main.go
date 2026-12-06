// hf4-stateproof pins a trusted HF4 snapshot, proves contract reads, or verifies
// a GetSCProof result independently. Only verify accepts data from stdin.
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/deroproject/derohe/config"
	"github.com/deroproject/derohe/stateproof"
	"github.com/deroproject/graviton"
)

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || (args[0] != "pin" && args[0] != "prove" && args[0] != "verify") {
		return errors.New("usage: hf4-stateproof {pin|prove|verify} [flags] [raw-key-hex ...]")
	}
	action := args[0]
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	var dir, pinned, contract string
	var version uint64
	if action != "verify" {
		flags.StringVar(&dir, "store", "", "balances directory of an offline snapshot copy")
		flags.Uint64Var(&version, "version", 0, "exact positive Graviton state version")
	}
	if action != "pin" {
		flags.StringVar(&pinned, "root", "", "independently trusted 32-byte SC_META root, hex")
		flags.StringVar(&contract, "scid", "", "32-byte contract ID, hex")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	var root, scid [32]byte
	var keys [][]byte
	var err error
	if action != "pin" {
		if root, err = stateproof.ParseHash(pinned); err != nil {
			return fmt.Errorf("root: %w", err)
		}
		if scid, err = stateproof.ParseHash(contract); err != nil {
			return fmt.Errorf("scid: %w", err)
		}
		if keys, err = stateproof.ParseKeys(flags.Args()); err != nil {
			return err
		}
	} else if flags.NArg() != 0 {
		return errors.New("pin accepts no keys")
	}
	if action == "verify" {
		// Two base64 fields, bounded by 8 MiB of data and 9 KiB of metadata.
		const maxJSON = 12 << 20
		raw, err := io.ReadAll(io.LimitReader(in, maxJSON+1))
		if err != nil {
			return err
		}
		if len(raw) > maxJSON {
			return errors.New("proof JSON exceeds 12 MiB")
		}
		var b stateproof.Bundle
		if err := json.Unmarshal(raw, &b); err != nil {
			return err
		}
		values, err := stateproof.Verify(root, scid, keys, b)
		if err != nil {
			return err
		}
		rows := make([]string, len(values))
		for i, v := range values {
			rows[i] = hex.EncodeToString(v)
		}
		return json.NewEncoder(out).Encode(rows)
	}
	if dir == "" || version == 0 {
		return errors.New("pin and prove require an offline -store copy and a positive -version")
	}
	store, err := graviton.OpenReadOnlyDiskStore(dir)
	if err != nil {
		return err
	}
	defer store.Close()
	snapshot, err := store.LoadSnapshot(version)
	if err != nil {
		return err
	}
	if snapshot.GetVersion() != version {
		return errors.New("loaded state version differs from requested version")
	}
	if action == "pin" {
		tree, err := snapshot.GetTree(config.SC_META)
		if err != nil {
			return err
		}
		hash, err := tree.Hash()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%x\n", hash)
		return err
	}
	b, err := stateproof.Prove(context.Background(), snapshot, root, scid, keys)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(b)
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
