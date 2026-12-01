package main

import (
	"log"
	"os"
)

func main() {
	rootDir := "."
	if len(os.Args) > 1 {
		rootDir = os.Args[1]
	}

	if err := run(rootDir); err != nil {
		log.Fatalf("ошибка генерации: %v", err)
	}
}
