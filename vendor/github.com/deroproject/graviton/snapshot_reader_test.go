package graviton

import (
	"bytes"
	"errors"
	"testing"
)

func TestPinnedReadersDuringCommits(t *testing.T) {
	for _, mode := range []string{"memory", "disk"} {
		t.Run(mode, func(t *testing.T) {
			var s *Store
			var err error
			if mode == "disk" {
				s, err = NewDiskStore(t.TempDir())
			} else {
				s, err = NewMemStore()
			}
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			ss, err := s.LoadSnapshot(0)
			if err != nil {
				t.Fatal(err)
			}
			tree, err := ss.GetTree("pinned")
			if err != nil {
				t.Fatal(err)
			}
			key := []byte("key")
			value := []byte("original")
			if err := tree.Put(key, value); err != nil {
				t.Fatal(err)
			}
			version, err := Commit(tree)
			if err != nil {
				t.Fatal(err)
			}
			read := func() error {
				pin, err := s.LoadSnapshot(version)
				if err != nil {
					return err
				}
				old, err := pin.GetTree("pinned")
				if err != nil {
					return err
				}
				got, err := old.Get(key)
				if err == nil && !bytes.Equal(got, value) {
					return errors.New("old snapshot value changed")
				}
				return err
			}
			start := make(chan struct{})
			results := make(chan error, 3)
			for i := 0; i < 3; i++ {
				go func() {
					<-start
					for j := 0; j < 80; j++ {
						if err := read(); err != nil {
							results <- err
							return
						}
					}
					results <- nil
				}()
			}
			close(start)
			for i := 0; i < 80; i++ {
				if err = tree.Put(key, []byte{byte(i)}); err != nil {
					break
				}
				if _, err = Commit(tree); err != nil {
					break
				}
			}
			for i := 0; i < 3; i++ {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
