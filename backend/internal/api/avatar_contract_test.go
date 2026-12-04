package api_test

import (
	"go/ast"
	"strings"
	"testing"
)

// TestUserObjectsCarryAvatarURL: every user object (a schema or Go wire type
// with display_name, other than a request body) also has a required
// avatar_url, which internal/avatar fills on every response and event.
func TestUserObjectsCarryAvatarURL(t *testing.T) {
	schemas := loadSchemas(t)
	userSchemas := 0
	for name, raw := range schemas {
		if strings.HasSuffix(name, "Request") {
			continue
		}
		props, required, ok := flattenSchema(schemas, raw)
		if !ok || !props["display_name"] {
			continue
		}
		userSchemas++
		if !props["avatar_url"] || !required["avatar_url"] {
			t.Errorf("schema %s has display_name but no required avatar_url", name)
		}
	}
	if userSchemas < 2 {
		t.Fatalf("found %d user schemas; expected at least User and UserRef", userSchemas)
	}

	structs := parseStructs(t)
	for name, st := range structs {
		if strings.HasSuffix(name, "Request") || !hasJSONField(st, "display_name") {
			continue
		}
		fields := map[string]bool{}
		collectFields(t, structs, st, fields)
		if _, ok := fields["display_name"]; !ok {
			continue
		}
		if omit, ok := fields["avatar_url"]; !ok || omit {
			t.Errorf("Go type %s has display_name but no (non-omitempty) avatar_url", name)
		}
	}
}

func hasJSONField(st *ast.StructType, name string) bool {
	for _, f := range st.Fields.List {
		if f.Tag == nil {
			continue
		}
		if strings.Contains(f.Tag.Value, `json:"`+name+`"`) || strings.Contains(f.Tag.Value, `json:"`+name+`,`) {
			return true
		}
	}
	return false
}
