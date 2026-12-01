package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

func run(rootDir string) error {
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		return err
	}

	var (
		pkgName string
		structs []structInfo
		fset    = token.NewFileSet()
	)

	for _, entry := range entries {
		name := entry.Name()
		fullPath := filepath.Join(rootDir, name)

		if entry.IsDir() {
			if !strings.HasPrefix(name, ".") && name != "vendor" {
				if err := run(fullPath); err != nil {
					return err
				}
			}
			continue
		}

		if !isTargetFile(name) {
			continue
		}

		file, err := parser.ParseFile(fset, fullPath, nil, parser.ParseComments)
		if err != nil {
			return err
		}

		pkgName = file.Name.Name
		structs = append(structs, extractResetableStructs(file)...)
	}

	if len(structs) == 0 {
		return nil
	}

	return generateFile(&packageInfo{
		Name:    pkgName,
		Dir:     rootDir,
		Structs: structs,
	})
}

func isTargetFile(name string) bool {
	return strings.HasSuffix(name, ".go") &&
		!strings.HasSuffix(name, "_test.go") &&
		name != "reset.gen.go"
}
