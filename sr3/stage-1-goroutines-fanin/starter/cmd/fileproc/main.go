package main

import (
	"flag"
	"fmt"

	"fileproc"
)

func main() {
	workers := flag.Int("workers", 4, "число воркеров")
	flag.Parse()
	paths := flag.Args()
	stats := fileproc.Process(paths, *workers)
	for _, s := range stats {
		fmt.Printf("{\n\tPath: \"%s\"\n", s.Path)
		fmt.Printf("\tLines: %d\n", s.Lines)
		fmt.Printf("\tWords: %d\n", s.Words)
		fmt.Printf("\tError: %v\n}\n", s.Err)
	}
	totalLines, totalWords, totalFailed := fileproc.Total(stats)
	fmt.Printf("\nTotal lines: %d\n", totalLines)
	fmt.Printf("Total words: %d\n", totalWords)
	fmt.Printf("Total failed counts: %d\n", totalFailed)
}
