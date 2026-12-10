package fileproc

import (
	"bufio"
	"cmp"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
)

// Stat — статистика одного файла. Err содержит ошибку его обработки.
type Stat struct {
	Path  string
	Lines int
	Words int
	Err   error
}

// countFile считает строки и слова в одном файле.
func countFile(path string) Stat {
	res := Stat{Path: path}
	file, err := os.Open(path)
	if err != nil {
		res.Err = err
		return res
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			res.Lines++
			res.Words += len(strings.Fields(line))
		}
		if err != nil {
			if err != io.EOF {
				res.Err = err
			}
			break
		}
	}
	return res
}

// Process обрабатывает файлы фиксированным числом воркеров.
func Process(paths []string, workers int) []Stat {
	var wg sync.WaitGroup
	if workers <= 0 {
		workers = 1
	}
	jobs := make(chan string, workers)
	results := make(chan Stat)
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(jobs)
		for _, path := range paths {
			jobs <- path
		}
	}()

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				path, ok := <- jobs
				if !ok {
					return
				}
				stat := countFile(path)
				results <- stat
			}
		}()
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	var out []Stat
	for result := range results {
		out = append(out, result)
	}
	slices.SortFunc(out, func(s1, s2 Stat) int {
		return cmp.Compare(s1.Path, s2.Path)
	})
	return out
}

// Total суммирует счётчики успешных файлов и отдельно считает ошибки.
func Total(stats []Stat) (lines, words, failed int) {
	for _, stat := range stats {
		if stat.Err == nil {
			lines += stat.Lines
			words += stat.Words
		} else {
			failed++
		}
	}
	return lines, words, failed
}
