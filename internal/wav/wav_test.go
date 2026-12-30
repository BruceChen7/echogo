package wav

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestConcurrentWriteAndClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.wav")
	w, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 100 {
			_ = w.WritePCM([]byte{1, 0, 2, 0})
		}
	}()
	_ = w.Close()
	wg.Wait()
}

func TestWriteAfterCloseFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.wav")
	w, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.WritePCM([]byte{1, 0}); err == nil {
		t.Error("WritePCM after Close should fail")
	}
}

func TestWriteThenReadPCM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.wav")
	w, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{1, 0, 2, 0, 3, 0, 4, 0}
	if err := w.WritePCM(want); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPCM(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if err := os.WriteFile(path, []byte("not a wav"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPCM(path); err == nil {
		t.Error("invalid wav should fail")
	}
}
