package history

import (
	"bufio"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

const (
	StatusDone   = "done"
	StatusFailed = "failed"
	PreviewUnits = 26
)

type Entry struct {
	ID         string `json:"id,omitempty"`
	Time       string `json:"time"`
	Raw        string `json:"raw"`
	Final      string `json:"final"`
	WAV        string `json:"wav,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Polished   bool   `json:"polished"`
	Warning    string `json:"warning,omitempty"`
	Status     string `json:"status,omitempty"`
	Error      string `json:"error,omitempty"`
}

type Result struct {
	ID      string
	Preview string
	Full    string
	Time    string
}

var (
	mu     sync.Mutex
	lastID atomic.Int64

	cache struct {
		mu      sync.Mutex
		path    string
		mod     time.Time
		size    int64
		entries []Entry
		valid   bool
	}
)

func NewID(now time.Time) string {
	n := now.UnixNano()
	for {
		prev := lastID.Load()
		if n <= prev {
			n = prev + 1
		}
		if lastID.CompareAndSwap(prev, n) {
			return fmt.Sprintf("h-%d", n)
		}
	}
}

func legacyID(e Entry) string {
	sum := sha1.Sum([]byte(e.Time + "|" + e.Raw + "|" + e.Final + "|" + e.WAV))
	return "legacy-" + hex.EncodeToString(sum[:6])
}

func List(path string) []Entry {
	f, err := os.Open(path)
	if err != nil {
		invalidateCache(path)
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		invalidateCache(path)
		return nil
	}
	cache.mu.Lock()
	if cache.valid && cache.path == path && cache.mod.Equal(fi.ModTime()) && cache.size == fi.Size() {
		out := append([]Entry(nil), cache.entries...)
		cache.mu.Unlock()
		return out
	}
	cache.mu.Unlock()
	all := parseList(f)
	cache.mu.Lock()
	cache.path = path
	cache.mod = fi.ModTime()
	cache.size = fi.Size()
	cache.entries = all
	cache.valid = true
	out := append([]Entry(nil), all...)
	cache.mu.Unlock()
	return out
}

func parseList(f *os.File) []Entry {
	var all []Entry
	seen := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if e.ID == "" {
			e.ID = legacyID(e)
		}
		if n := seen[e.ID]; n > 0 {
			seen[e.ID] = n + 1
			e.ID = fmt.Sprintf("%s-%d", e.ID, n+1)
		} else {
			seen[e.ID] = 1
		}
		all = append(all, e)
	}
	return all
}

func invalidateCache(path string) {
	cache.mu.Lock()
	if cache.path == path {
		cache.valid = false
		cache.entries = nil
	}
	cache.mu.Unlock()
}

func writeAll(path string, entries []Entry) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".entries-*.tmp")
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
	bw := bufio.NewWriterSize(tmp, 64<<10)
	for i := range entries {
		line, err := json.Marshal(entries[i])
		if err != nil {
			cleanup()
			return err
		}
		if _, err := bw.Write(line); err != nil {
			cleanup()
			return err
		}
		if err := bw.WriteByte('\n'); err != nil {
			cleanup()
			return err
		}
	}
	if err := bw.Flush(); err != nil {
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
	invalidateCache(path)
	return nil
}

func Append(path string, e Entry) error {
	if e.Time == "" {
		e.Time = time.Now().Format(time.RFC3339)
	}
	if e.ID == "" {
		e.ID = NewID(time.Now())
	}
	if e.Status == "" {
		e.Status = StatusDone
	}
	mu.Lock()
	defer mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err := f.Write(line); err != nil {
		return err
	}
	if _, err := f.Write([]byte{'\n'}); err != nil {
		return err
	}
	invalidateCache(path)
	return f.Chmod(0o600)
}

func Recent(path string, n int) []Entry {
	all := List(path)
	if n > 0 && len(all) > n {
		all = all[len(all)-n:]
	}
	return all
}

func Find(path, id string) (Entry, bool) {
	for _, e := range List(path) {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

func UpdateFinal(path, id, final string) (Entry, error) {
	mu.Lock()
	defer mu.Unlock()
	all := List(path)
	for i := range all {
		if all[i].ID != id {
			continue
		}
		all[i].Final = final
		if err := writeAll(path, all); err != nil {
			return Entry{}, err
		}
		return all[i], nil
	}
	return Entry{}, errors.New("history: entry not found")
}

func Update(path, id string, fn func(*Entry) error) (Entry, error) {
	mu.Lock()
	defer mu.Unlock()
	all := List(path)
	for i := range all {
		if all[i].ID != id {
			continue
		}
		if err := fn(&all[i]); err != nil {
			return Entry{}, err
		}
		if err := writeAll(path, all); err != nil {
			return Entry{}, err
		}
		return all[i], nil
	}
	return Entry{}, errors.New("history: entry not found")
}

func Delete(path, id string) (Entry, bool, error) {
	mu.Lock()
	defer mu.Unlock()
	all := List(path)
	for i := range all {
		if all[i].ID != id {
			continue
		}
		removed := all[i]
		next := append(all[:i], all[i+1:]...)
		if err := writeAll(path, next); err != nil {
			return Entry{}, false, err
		}
		if removed.WAV != "" {
			_ = os.Remove(removed.WAV)
		}
		return removed, true, nil
	}
	return Entry{}, false, nil
}

func RecentResults(entries []Entry, n int, now time.Time) []Result {
	var out []Result
	for i := len(entries) - 1; i >= 0 && len(out) < n; i-- {
		e := entries[i]
		if e.Status == StatusFailed || strings.TrimSpace(e.Final) == "" {
			continue
		}
		out = append(out, Result{
			ID:      e.ID,
			Preview: Preview(e.Final, PreviewUnits),
			Full:    e.Final,
			Time:    ShortTime(e.Time, now),
		})
	}
	return out
}

func Preview(text string, maxUnits int) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || maxUnits <= 0 {
		return ""
	}
	var kept []rune
	units := 0
	for _, r := range []rune(text) {
		w := 1
		if isWideRune(r) {
			w = 2
		}
		if units+w > maxUnits {
			for units+1 > maxUnits && len(kept) > 0 {
				last := kept[len(kept)-1]
				if isWideRune(last) {
					units -= 2
				} else {
					units--
				}
				kept = kept[:len(kept)-1]
			}
			return strings.TrimSpace(string(kept)) + "…"
		}
		kept = append(kept, r)
		units += w
	}
	return text
}

func isWideRune(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

func ShortTime(iso string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	t = t.In(now.Location())
	y1, m1, d1 := now.Date()
	y2, m2, d2 := t.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return t.Format("15:04")
	}
	yesterday := now.AddDate(0, 0, -1)
	yy, ym, yd := yesterday.Date()
	if y2 == yy && m2 == ym && d2 == yd {
		return "昨天"
	}
	return t.Format("01-02")
}
