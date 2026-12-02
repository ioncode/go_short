package main

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/token"
)

type fieldData struct {
	Name        string
	Kind        string
	ZeroVal     string
	TypeStr     string
	ElemKind    string
	ElemZero    string
	ElemTypeStr string
}

type tmplStruct struct {
	Name   string
	Fields []fieldData
}

type tmplPackage struct {
	PkgName string
	Structs []tmplStruct
}

func buildTemplateData(pkg *packageInfo) tmplPackage {
	data := tmplPackage{PkgName: pkg.Name}
	for _, st := range pkg.Structs {
		ts := tmplStruct{Name: st.Name}
		for _, field := range st.Fields {
			if len(field.Names) == 0 {
				if ident, ok := getBaseIdent(field.Type); ok {
					ts.Fields = append(ts.Fields, mapField(ident, field.Type))
				}
				continue
			}
			for _, name := range field.Names {
				if name.Name != "_" {
					ts.Fields = append(ts.Fields, mapField(name.Name, field.Type))
				}
			}
		}
		data.Structs = append(data.Structs, ts)
	}
	return data
}

func mapField(name string, expr ast.Expr) fieldData {
	switch t := expr.(type) {
	case *ast.Ident:
		if z, ok := primitiveZeroValue(t.Name); ok {
			return fieldData{Name: name, Kind: "primitive", ZeroVal: z}
		}
		return fieldData{Name: name, Kind: "struct", TypeStr: t.Name}
	case *ast.SelectorExpr:
		return fieldData{Name: name, Kind: "struct", TypeStr: exprToString(t)}
	case *ast.ArrayType:
		if t.Len == nil {
			return fieldData{Name: name, Kind: "slice"}
		}
		return fieldData{Name: name, Kind: "array", TypeStr: exprToString(t)}
	case *ast.MapType:
		return fieldData{Name: name, Kind: "map"}
	case *ast.StarExpr:
		inner := mapField(name, t.X)
		return fieldData{
			Name:        name,
			Kind:        "ptr",
			ElemKind:    inner.Kind,
			ElemZero:    inner.ZeroVal,
			ElemTypeStr: inner.TypeStr,
		}
	}
	return fieldData{}
}

func primitiveZeroValue(typeName string) (string, bool) {
	switch typeName {
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"byte", "rune", "float32", "float64", "complex64", "complex128":
		return "0", true
	case "string":
		return `""`, true
	case "bool":
		return "false", true
	case "error":
		return "nil", true
	}
	return "", false
}

func exprToString(expr ast.Expr) string {
	var buf bytes.Buffer
	_ = format.Node(&buf, token.NewFileSet(), expr)
	return buf.String()
}

func getBaseIdent(expr ast.Expr) (string, bool) {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name, true
	case *ast.StarExpr:
		return getBaseIdent(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name, true
	}
	return "", false
}
