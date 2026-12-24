package dictstore

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"echogo/internal/dict"
	"echogo/internal/vocab"
)

var ErrNoChange = errors.New("dictstore: no change")

type Store struct {
	path       string
	legacyPath string
	now        func() time.Time
	onChange   func()

	mu      sync.RWMutex
	file    dict.File
	rev     int
	hash    [32]byte
	stamp   fileStamp
	hasStmp bool
}

type fileStamp struct {
	mod  time.Time
	size int64
}

func Open(path, legacyPath string, now func() time.Time, onChange func()) (*Store, error) {
	if path == "" {
		return nil, errors.New("dictstore: empty dictionary path")
	}
	if now == nil {
		now = time.Now
	}
	s := &Store{path: path, legacyPath: legacyPath, now: now, onChange: onChange}
	data, stat, err := readFile(path)
	if err == nil {
		f, derr := decodeFile(data)
		if derr != nil {
			s.file = dict.NewFile(now())
			return s, fmt.Errorf("读取词典失败：%w", derr)
		}
		dict.EnsureDefaults(&f, now())
		if verr := dict.ValidateStructure(&f); verr != nil {
			s.file = dict.NewFile(now())
			return s, fmt.Errorf("词典结构无效：%w", verr)
		}
		s.file = f
		s.hash = sha256.Sum256(data)
		s.stamp = fileStamp{mod: stat.ModTime(), size: stat.Size()}
		s.hasStmp = true
		return s, nil
	}
	if !os.IsNotExist(err) {
		s.file = dict.NewFile(now())
		return s, err
	}
	f := dict.NewFile(now())
	if legacyPath != "" {
		if v := vocab.Load(legacyPath); len(v.Terms) > 0 || len(v.Mappings) > 0 {
			f = dict.FromVocab(v)
			dict.EnsureDefaults(&f, now())
		}
	}
	if verr := dict.ValidateStructure(&f); verr != nil {
		f = dict.NewFile(now())
	}
	data, err = encodeFile(f)
	if err != nil {
		s.file = dict.NewFile(now())
		return s, err
	}
	if err := writeAtomic(path, data); err != nil {
		s.file = dict.NewFile(now())
		return s, err
	}
	s.file = f
	s.hash = sha256.Sum256(data)
	if st, err := os.Stat(path); err == nil {
		s.stamp = fileStamp{mod: st.ModTime(), size: st.Size()}
		s.hasStmp = true
	}
	return s, nil
}

func readFile(path string) ([]byte, os.FileInfo, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return data, fi, nil
}

func decodeFile(data []byte) (dict.File, error) {
	var f dict.File
	if err := json.Unmarshal(data, &f); err != nil {
		return dict.File{}, err
	}
	return f, nil
}

func encodeFile(f dict.File) ([]byte, error) {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".dictionary-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(name)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func cloneFile(f dict.File) dict.File {
	out := f
	out.Groups = append([]dict.Group(nil), f.Groups...)
	out.Entries = make([]dict.Entry, len(f.Entries))
	for i, e := range f.Entries {
		e.Aliases = append([]string(nil), e.Aliases...)
		out.Entries[i] = e
	}
	out.Suggestions = append([]dict.Suggestion(nil), f.Suggestions...)
	out.Dismissed = append([]string(nil), f.Dismissed...)
	return out
}

func (s *Store) Path() string { return s.path }

func (s *Store) SetOnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Store) Snapshot() dict.File {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneFile(s.file)
}

func (s *Store) Revision() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rev
}

func (s *Store) Update(fn func(*dict.File) error) (int, error) {
	s.mu.Lock()
	next := cloneFile(s.file)
	if err := fn(&next); err != nil {
		rev := s.rev
		s.mu.Unlock()
		if errors.Is(err, ErrNoChange) {
			return rev, nil
		}
		return rev, err
	}
	dict.EnsureDefaults(&next, s.now())
	if err := dict.Validate(&next); err != nil {
		rev := s.rev
		s.mu.Unlock()
		return rev, err
	}
	data, err := encodeFile(next)
	if err != nil {
		rev := s.rev
		s.mu.Unlock()
		return rev, err
	}
	if err := writeAtomic(s.path, data); err != nil {
		rev := s.rev
		s.mu.Unlock()
		return rev, err
	}
	s.file = next
	s.rev++
	s.hash = sha256.Sum256(data)
	if st, err := os.Stat(s.path); err == nil {
		s.stamp = fileStamp{mod: st.ModTime(), size: st.Size()}
		s.hasStmp = true
	}
	rev := s.rev
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return rev, nil
}

func (s *Store) Reload() (bool, error) {
	data, st, err := readFile(s.path)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	s.stamp = fileStamp{mod: st.ModTime(), size: st.Size()}
	s.hasStmp = true
	hash := sha256.Sum256(data)
	if hash == s.hash {
		s.mu.Unlock()
		return false, nil
	}
	f, err := decodeFile(data)
	if err != nil {
		s.mu.Unlock()
		return false, fmt.Errorf("读取词典失败：%w", err)
	}
	now := s.now()
	dict.EnsureDefaults(&f, now)
	if err := dict.ValidateStructure(&f); err != nil {
		s.mu.Unlock()
		return false, fmt.Errorf("词典结构无效：%w", err)
	}
	s.file = f
	s.hash = hash
	s.rev++
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true, nil
}

func (s *Store) Watch(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			st, err := os.Stat(s.path)
			if err != nil {
				continue
			}
			s.mu.RLock()
			same := s.hasStmp && st.ModTime().Equal(s.stamp.mod) && st.Size() == s.stamp.size
			s.mu.RUnlock()
			if same {
				continue
			}
			_, _ = s.Reload()
		}
	}
}
