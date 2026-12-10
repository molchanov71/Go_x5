package fileproc

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type TestFile struct {
	path string
	wantLines int
	wantWords int
	wantPathError bool
}

func fixture(name string) string { return filepath.Join("..", "testdata", name) }

func TestCountFile(t *testing.T) {
	singleTests := []TestFile{
		{
			path: "empty.txt",
			wantLines: 0,
			wantWords: 0,
		},
		{
			path: "testA.txt",
			wantLines: 3,
			wantWords: 7,
		},
		{
			path: "testB.txt",
			wantLines: 4,
			wantWords: 10,
		},
		{
			path: "no file",
			wantLines: 0,
			wantWords: 0,
			wantPathError: true,
		},
	}
	for _, tt := range singleTests {		
		t.Run(tt.path, func (t *testing.T){
			path := fixture(tt.path)
			got := countFile(path)
			if tt.wantPathError {
				var pathErr *os.PathError
				if !errors.As(got.Err, &pathErr) {
					t.Fatalf("want *os.PathError, got %T: %v", got.Err, got.Err)
				}
			} else if got.Err != nil {
				t.Fatalf("error: %v", got.Err)
			}
			if got.Lines != tt.wantLines {
				t.Errorf("want lines = %d, got lines = %d", tt.wantLines, got.Lines)
			}
			if got.Words != tt.wantWords {
				t.Errorf("want words = %d, got words = %d", tt.wantWords, got.Words)
			}
		})

	}
}

func TestProcess(t *testing.T) {
	// TODO: напишите проверку по списку сценариев в README.
	t.Skip("TODO: реализовать тест")
}

func TestProcessEdgeCases(t *testing.T) {
	// TODO: напишите проверку по списку сценариев в README.
	t.Skip("TODO: реализовать тест")
}

func TestTotal(t *testing.T) {
	// TODO: напишите проверку по списку сценариев в README.
	t.Skip("TODO: реализовать тест")
}
