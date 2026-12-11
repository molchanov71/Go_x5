package fileproc

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func fixture(name string) string { return filepath.Join("..", "testdata", name) }

func checkStat(t *testing.T, got, want Stat) {
	t.Helper()
	if got.Path != want.Path {
		t.Errorf("path: got %q, want %q", got.Path, want.Path)
	}
	if !errors.Is(got.Err, want.Err) {
		t.Errorf("error: got %v, want %v", got.Err, want.Err)
	}
	if got.Lines != want.Lines || got.Words != want.Words {
		t.Errorf("counts: got %d lines and %d words, want %d lines and %d words",
			got.Lines, got.Words, want.Lines, want.Words)
	}
}

func TestCountFile(t *testing.T) {
	tests := []struct {
		name string
		want Stat
	}{
		{name: "empty", want: Stat{Path: fixture("empty.txt")}},
		{name: "regular", want: Stat{Path: fixture("testA.txt"), Lines: 3, Words: 7}},
		{name: "whitespace_and_no_final_newline", want: Stat{Path: fixture("testB.txt"), Lines: 5, Words: 10}},
		{name: "missing", want: Stat{Path: filepath.Join(t.TempDir(), "missing.txt"), Err: fs.ErrNotExist}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkStat(t, countFile(tt.want.Path), tt.want)
		})
	}
}

func TestProcess(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "a-first.txt")
	missing := filepath.Join(dir, "b-missing.txt")
	second := filepath.Join(dir, "c-second.txt")
	for path, content := range map[string]string{
		first:  "one two\nthree\n",
		second: "four five six",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	want := []Stat{
		{Path: first, Lines: 2, Words: 3},
		{Path: missing, Err: fs.ErrNotExist},
		{Path: second, Lines: 1, Words: 3},
	}

	for _, workers := range []int{1, 3, 8, 0, -1} {
		t.Run(fmt.Sprintf("workers=%d", workers), func(t *testing.T) {
			got := Process([]string{second, missing, first}, workers)
			if len(got) != len(want) {
				t.Fatalf("result count: got %d, want %d", len(got), len(want))
			}
			for i, expected := range want {
				t.Run(filepath.Base(expected.Path), func(t *testing.T) {
					checkStat(t, got[i], expected)
				})
			}
		})
	}
}

func TestProcessEdgeCases(t *testing.T) {
	if got := Process([]string{}, 1); len(got) != 0 {
		t.Errorf("result count for empty input: got %d, want 0", len(got))
	}
}

func TestTotal(t *testing.T) {
	stats := []Stat{
		{Lines: 3, Words: 7},
		{Lines: 100, Words: 200, Err: errors.New("read failed")},
		{Lines: 5, Words: 10},
		{Err: fs.ErrNotExist},
	}

	lines, words, failed := Total(stats)
	if lines != 8 || words != 17 || failed != 2 {
		t.Errorf("Total: got (%d, %d, %d), want (8, 17, 2)", lines, words, failed)
	}
}
