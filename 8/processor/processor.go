package processor

import (
	"fmt"
	"sync"
)

// ProcessFiles возвращает по результату на каждый переданный путь.
// Получатель читает канал до закрытия.
func ProcessFiles(paths []string, workers int) <-chan Result {
	if workers < 1 {
		workers = 1
	}
	results := make(chan Result)
	jobs := make(chan string, workers)
	var (
		lines int
		words int
		mu    sync.Mutex
		wg    sync.WaitGroup
	)
	wg.Add(workers)

	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for path := range jobs {
				result := analyzeFile(path)
				mu.Lock()
				lines += result.Lines
				words += result.Words
				mu.Unlock()
				results <- result
			}
		}()
	}
	go func() {
		for _, path := range paths {
			jobs <- path
		}
		close(jobs)
	}()
	go func() {
		wg.Wait()
		close(results)
		fmt.Printf("Итого строк: %d, слов: %d\n", lines, words)
	}()
	return results
}
