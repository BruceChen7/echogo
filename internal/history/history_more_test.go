package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecentResultsFiltersAndOrders(t *testing.T) {
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.Local)
	path := filepath.Join(t.TempDir(), "entries.jsonl")
	_ = Append(path, Entry{Time: now.Add(-24 * time.Hour).Format(time.RFC3339), Final: "昨天说过的话"})
	_ = Append(path, Entry{Time: now.Add(-2 * time.Hour).Format(time.RFC3339), Final: ""})
	_ = Append(path, Entry{Time: now.Add(-time.Hour).Format(time.RFC3339), Final: "失败的", Status: StatusFailed, Error: "boom"})
	_ = Append(path, Entry{Time: now.Add(-30 * time.Minute).Format(time.RFC3339), Final: "今天下午把本地识别的链路跑通了，Voxt 负责识别，DeepSeek 负责润色"})
	_ = Append(path, Entry{Time: now.Add(-10 * time.Minute).Format(time.RFC3339), Final: "把那段代码的 review 意见整理一下"})
	res := RecentResults(List(path), 2, now)
	if len(res) != 2 {
		t.Fatalf("results = %+v", res)
	}
	if res[0].Full != "把那段代码的 review 意见整理一下" || res[0].Time != "14:50" {
		t.Errorf("first = %+v", res[0])
	}
	if res[1].Time != "14:30" {
		t.Errorf("second time = %q", res[1].Time)
	}
	if !strings.HasSuffix(res[1].Preview, "…") || strings.Contains(res[1].Preview, "DeepSeek") {
		t.Errorf("preview = %q", res[1].Preview)
	}
	if all := RecentResults(List(path), 10, now); len(all) != 3 || all[2].Time != "昨天" {
		t.Errorf("all results = %+v", all)
	}
	if got := ShortTime(now.Add(-24*time.Hour).Format(time.RFC3339), now); got != "昨天" {
		t.Errorf("short yesterday = %q", got)
	}
	if got := Preview("短句", 26); got != "短句" {
		t.Errorf("short preview = %q", got)
	}
	if got := Preview("一二三四五六七八九十十一十二十三十四", 26); got != "一二三四五六七八九十十一…" {
		t.Errorf("cjk preview = %q", got)
	}
}

func TestUpdateDeleteAndLegacyIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "entries.jsonl")
	dir := filepath.Dir(path)
	raw := `{"time":"2026-12-24T10:00:00Z","raw":"raw","final":"old","polished":true}` + "\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	list := List(path)
	if len(list) != 1 || !strings.HasPrefix(list[0].ID, "legacy-") {
		t.Fatalf("legacy list = %+v", list)
	}
	id := list[0].ID
	if list2 := List(path); list2[0].ID != id {
		t.Errorf("legacy id changed: %q vs %q", list2[0].ID, id)
	}
	updated, err := UpdateFinal(path, id, "new final")
	if err != nil || updated.Final != "new final" {
		t.Fatalf("update = %+v err=%v", updated, err)
	}
	if got := List(path); len(got) != 1 || got[0].Final != "new final" {
		t.Errorf("after update = %+v", got)
	}
	wavPath := filepath.Join(dir, "a.wav")
	if err := os.WriteFile(wavPath, []byte("wav"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = Append(path, Entry{Raw: "r2", Final: "f2", WAV: wavPath})
	second := List(path)[1]
	removed, ok, err := Delete(path, second.ID)
	if err != nil || !ok || removed.ID != second.ID {
		t.Fatalf("delete = %+v ok=%v err=%v", removed, ok, err)
	}
	if _, err := os.Stat(wavPath); !os.IsNotExist(err) {
		t.Errorf("wav not deleted: %v", err)
	}
	if len(List(path)) != 1 {
		t.Errorf("entries after delete = %+v", List(path))
	}
	if _, err := UpdateFinal(path, "missing", "x"); err == nil {
		t.Errorf("missing update should fail")
	}
}

func TestListCacheReturnsCopiesAndReloadsOnChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "entries.jsonl")
	if err := Append(path, Entry{Raw: "one", Final: "first"}); err != nil {
		t.Fatal(err)
	}
	first := List(path)
	if len(first) != 1 {
		t.Fatalf("first = %+v", first)
	}
	first[0].Final = "mutated"
	if again := List(path); len(again) != 1 || again[0].Final != "first" {
		t.Fatalf("cache leaked caller mutation: %+v", again)
	}
	if err := Append(path, Entry{Raw: "two", Final: "second"}); err != nil {
		t.Fatal(err)
	}
	if got := List(path); len(got) != 2 || got[1].Final != "second" {
		t.Fatalf("append not visible: %+v", got)
	}
}

func TestFailedEntryAppendRetainsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "entries.jsonl")
	if err := Append(path, Entry{Raw: "", Final: "", WAV: "/tmp/x.wav", Status: StatusFailed, Error: "本地识别失败"}); err != nil {
		t.Fatal(err)
	}
	e := Recent(path, 1)[0]
	if e.ID == "" || e.Status != StatusFailed || e.Error != "本地识别失败" || e.WAV != "/tmp/x.wav" {
		t.Errorf("failed entry = %+v", e)
	}
	if res := RecentResults([]Entry{e}, 3, time.Now()); len(res) != 0 {
		t.Errorf("failed entry leaked into recent results: %+v", res)
	}
}
