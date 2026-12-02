package main

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
	"text/template"

	"golang.org/x/tools/imports"
)

//go:embed reset.go.tmpl
var resetTmplRaw string

var resetTmpl = template.Must(template.New("reset").Parse(resetTmplRaw))

func generateFile(pkg *packageInfo) error {
	data := buildTemplateData(pkg)

	var buf bytes.Buffer
	if err := resetTmpl.Execute(&buf, data); err != nil {
		return err
	}

	outPath := filepath.Join(pkg.Dir, "reset.gen.go")
	formatted, err := imports.Process(outPath, buf.Bytes(), nil)
	if err != nil {
		return err
	}

	return os.WriteFile(outPath, formatted, 0644)
}
