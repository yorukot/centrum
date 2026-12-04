package api_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestWireTypesMatchOpenAPI compares every struct in this package whose name
// equals a components.schemas entry in /openapi.yaml with that schema:
//
//   - each JSON field of the struct is a property of the schema and vice versa;
//   - required properties are never `omitempty` (they must always serialise).
//
// Embedded structs are flattened (Challenge embeds ChallengeSummary, matching
// the schema's allOf). New types are checked automatically when their name
// matches a schema.
func TestWireTypesMatchOpenAPI(t *testing.T) {
	schemas := loadSchemas(t)
	structs := parseStructs(t)

	checked := 0
	for name, st := range structs {
		raw, ok := schemas[name]
		if !ok {
			continue
		}
		props, required, ok := flattenSchema(schemas, raw)
		if !ok {
			continue // not an object schema (enum, oneOf, ...)
		}
		checked++
		fields := map[string]bool{} // json name -> omitempty
		collectFields(t, structs, st, fields)
		var problems []string
		for f := range fields {
			if !props[f] {
				problems = append(problems, "Go field "+strconv.Quote(f)+" is not a schema property")
			}
		}
		for p := range props {
			if _, ok := fields[p]; !ok {
				problems = append(problems, "schema property "+strconv.Quote(p)+" has no Go field")
			}
		}
		for p := range required {
			if fields[p] {
				problems = append(problems, "required property "+strconv.Quote(p)+" is omitempty")
			}
		}
		sort.Strings(problems)
		for _, pr := range problems {
			t.Errorf("%s: %s", name, pr)
		}
	}
	t.Logf("checked %d wire types against openapi.yaml", checked)
	if checked < 40 {
		t.Fatalf("only %d types matched openapi schemas; is the parser broken?", checked)
	}
}

func loadSchemas(t *testing.T) map[string]map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Components.Schemas
}

// flattenSchema returns the properties and required set of an object schema,
// following $ref and merging allOf.
func flattenSchema(all map[string]map[string]any, s map[string]any) (props, required map[string]bool, ok bool) {
	props, required = map[string]bool{}, map[string]bool{}
	var walk func(s map[string]any) bool
	walk = func(s map[string]any) bool {
		if ref, _ := s["$ref"].(string); ref != "" {
			target, found := all[strings.TrimPrefix(ref, "#/components/schemas/")]
			return found && walk(target)
		}
		found := false
		if parts, _ := s["allOf"].([]any); len(parts) > 0 {
			for _, p := range parts {
				if m, _ := p.(map[string]any); m != nil && walk(m) {
					found = true
				}
			}
		}
		if ps, _ := s["properties"].(map[string]any); ps != nil {
			found = true
			for k := range ps {
				props[k] = true
			}
		}
		if req, _ := s["required"].([]any); req != nil {
			for _, r := range req {
				required[r.(string)] = true
			}
		}
		return found
	}
	ok = walk(s)
	return props, required, ok
}

func parseStructs(t *testing.T) map[string]*ast.StructType {
	t.Helper()
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*ast.StructType{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			if st, ok := ts.Type.(*ast.StructType); ok {
				out[ts.Name.Name] = st
			}
			return false
		})
	}
	return out
}

func collectFields(t *testing.T, structs map[string]*ast.StructType, st *ast.StructType, out map[string]bool) {
	for _, f := range st.Fields.List {
		tag := ""
		if f.Tag != nil {
			unq, err := strconv.Unquote(f.Tag.Value)
			if err != nil {
				t.Fatal(err)
			}
			tag = reflect.StructTag(unq).Get("json")
		}
		if len(f.Names) == 0 && tag == "" { // embedded struct: flatten
			if id, ok := f.Type.(*ast.Ident); ok {
				if inner, ok := structs[id.Name]; ok {
					collectFields(t, structs, inner, out)
					continue
				}
			}
			t.Fatalf("unsupported embedded field %T", f.Type)
		}
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		if name == "" {
			if len(f.Names) > 0 && !f.Names[0].IsExported() {
				continue
			}
			t.Errorf("field %v has no json tag", f.Names)
			continue
		}
		out[name] = strings.Contains(","+opts+",", ",omitempty,") || strings.Contains(","+opts+",", ",omitzero,")
	}
}
