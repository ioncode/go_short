package main

import (
	"bytes"
	_ "embed"
	"go/format"
	"os"
	"path/filepath"
	"text/template"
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

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(pkg.Dir, "reset.gen.go"), formatted, 0644)
}
