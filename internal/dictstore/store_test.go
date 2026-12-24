package dictstore

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"echogo/internal/dict"
)

func TestOpenMigratesLegacyVocab(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "vocab.txt")
	if err := os.WriteFile(legacy, []byte("SwiftPM\nK8S -> Kubernetes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "dictionary.json")
	st, err := Open(path, legacy, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := st.Snapshot()
	if len(f.Entries) != 2 || dict.RecognitionHint(f, f.ActiveGroupID) != "SwiftPM\nKubernetes" {
		t.Fatalf("migrated = %+v", f)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o", info.Mode().Perm())
	}
	st2, err := Open(path, legacy, nil, nil)
	if err != nil || len(st2.Snapshot().Entries) != 2 {
		t.Fatalf("reopen = %+v err=%v", st2.Snapshot(), err)
	}
}

func TestUpdateValidatesAndRollsBack(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dictionary.json")
	var changed atomic.Int32
	st, err := Open(path, "", nil, func() { changed.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	rev, err := st.Update(func(f *dict.File) error {
		_, err := dict.AddEntry(f, dict.Entry{Term: "EchoGo", Enabled: true}, now)
		return err
	})
	if err != nil || rev != 1 || changed.Load() != 1 {
		t.Fatalf("update rev=%d err=%v changed=%d", rev, err, changed.Load())
	}
	if got := dict.RecognitionHint(st.Snapshot(), dict.DefaultGroupID); got != "EchoGo" {
		t.Errorf("hint = %q", got)
	}
	saved, _ := os.ReadFile(path)
	revBefore := st.Revision()
	if _, err := st.Update(func(f *dict.File) error {
		_, err := dict.AddEntry(f, dict.Entry{Term: "EchoGo", Enabled: true}, now)
		return err
	}); err == nil {
		t.Fatal("duplicate entry should fail")
	}
	if st.Revision() != revBefore || changed.Load() != 1 {
		t.Errorf("failed update changed state rev=%d changed=%d", st.Revision(), changed.Load())
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(saved) {
		t.Errorf("file changed after failed update")
	}
	if _, err := st.Update(func(f *dict.File) error { return ErrNoChange }); err != nil {
		t.Fatalf("ErrNoChange: %v", err)
	}
	if st.Revision() != revBefore || changed.Load() != 1 {
		t.Errorf("ErrNoChange should be a no-op")
	}
	_ = before

	// over-budget entry is rejected by Update
	if _, err := st.Update(func(f *dict.File) error {
		f.Entries[0].Term = strings.Repeat("长", dict.MaxTermChars+1)
		return nil
	}); err == nil {
		t.Error("invalid entry should be rejected")
	}
}

func TestConcurrentUpdates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dictionary.json")
	st, err := Open(path, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := "term-" + string(rune('a'+i))
			if _, err := st.Update(func(f *dict.File) error {
				_, err := dict.AddEntry(f, dict.Entry{Term: name, Enabled: true}, now)
				return err
			}); err != nil {
				t.Errorf("update %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	if got := len(st.Snapshot().Entries); got != 20 {
		t.Errorf("entries = %d, want 20", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f dict.File
	if err := json.Unmarshal(data, &f); err != nil || len(f.Entries) != 20 {
		t.Errorf("file entries = %d err=%v", len(f.Entries), err)
	}
}

func TestReloadExternalEditAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dictionary.json")
	st, err := Open(path, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.Reload(); err != nil || ok {
		t.Errorf("unchanged reload = %v, %v", ok, err)
	}
	data, _ := os.ReadFile(path)
	var f dict.File
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	f.Entries = append(f.Entries, dict.Entry{ID: "e-9999", GroupID: dict.DefaultGroupID, Term: "外部词", Weight: 3, Enabled: true})
	edited, _ := json.MarshalIndent(f, "", "  ")
	if err := os.WriteFile(path, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	ok, err := st.Reload()
	if err != nil || !ok {
		t.Fatalf("reload = %v, %v", ok, err)
	}
	if got := dict.RecognitionHint(st.Snapshot(), dict.DefaultGroupID); got != "外部词" {
		t.Errorf("hint = %q", got)
	}

	if err := os.WriteFile(path, []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.Reload(); err == nil || ok {
		t.Errorf("corrupt reload = %v, %v", ok, err)
	}
	if got := dict.RecognitionHint(st.Snapshot(), dict.DefaultGroupID); got != "外部词" {
		t.Errorf("snapshot lost on corrupt reload: %q", got)
	}

	corruptPath := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(corruptPath, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	st2, err := Open(corruptPath, "", nil, nil)
	if err == nil || len(st2.Snapshot().Groups) == 0 {
		t.Errorf("corrupt open err=%v snapshot=%+v", err, st2.Snapshot())
	}
	if data, _ := os.ReadFile(corruptPath); string(data) != "{bad" {
		t.Errorf("open overwrote corrupt file")
	}
}

func TestWatchPicksExternalChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dictionary.json")
	st, err := Open(path, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go st.Watch(ctx, 20*time.Millisecond)

	data, _ := os.ReadFile(path)
	var f dict.File
	_ = json.Unmarshal(data, &f)
	f.Entries = append(f.Entries, dict.Entry{ID: "e-1000", GroupID: dict.DefaultGroupID, Term: "热重载", Weight: 3, Enabled: true})
	edited, _ := json.MarshalIndent(f, "", "  ")
	if err := os.WriteFile(path, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if dict.RecognitionHint(st.Snapshot(), dict.DefaultGroupID) == "热重载" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("watch did not reload: %q", dict.RecognitionHint(st.Snapshot(), dict.DefaultGroupID))
}
