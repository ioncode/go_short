package main

import (
	"go/ast"
	"go/token"
	"strings"
)

const resetMarker = "generate:reset"

type structInfo struct {
	Name   string
	Fields []*ast.Field
}

type packageInfo struct {
	Name    string
	Dir     string
	Structs []structInfo
}

func extractResetableStructs(file *ast.File) []structInfo {
	var result []structInfo

	for _, decl := range file.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok || genDecl.Tok != token.TYPE {
			continue
		}

		groupHasMarker := hasResetMarker(genDecl.Doc)

		for _, spec := range genDecl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}

			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok {
				continue
			}

			if groupHasMarker || hasResetMarker(typeSpec.Doc) {
				result = append(result, structInfo{
					Name:   typeSpec.Name.Name,
					Fields: structType.Fields.List,
				})
			}
		}
	}

	return result
}

func hasResetMarker(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}

	for _, comment := range doc.List {
		text := strings.TrimPrefix(comment.Text, "//")
		text = strings.TrimPrefix(text, "/*")
		text = strings.TrimSuffix(text, "*/")
		if strings.TrimSpace(text) == resetMarker {
			return true
		}
	}

	return false
}
