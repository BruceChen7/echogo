package history

import (
	"path/filepath"
	"testing"
)

func TestAppendAndRecent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history", "entries.jsonl")
	for i := 0; i < 3; i++ {
		if err := Append(path, Entry{Raw: "raw", Final: "final"}); err != nil {
			t.Fatal(err)
		}
	}
	got := Recent(path, 2)
	if len(got) != 2 || got[0].Final != "final" || got[1].Time == "" {
		t.Errorf("recent = %+v", got)
	}
	if got := Recent("/nonexistent/entries.jsonl", 2); got != nil {
		t.Errorf("missing file = %+v", got)
	}
}
