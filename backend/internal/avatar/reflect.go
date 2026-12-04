package avatar

import (
	"reflect"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// maxDepth guards against pathological values (JSON cannot encode cycles anyway).
const maxDepth = 64

var (
	uuidType      = reflect.TypeFor[uuid.UUID]()
	stringPtrType = reflect.TypeFor[*string]()
	stringType    = reflect.TypeFor[string]()
)

// typeInfo describes how a type is walked.
type typeInfo struct {
	// user: a struct with `id` (uuid.UUID) and `avatar_url` (*string) JSON
	// fields; email is the index of its `email` string field or -1.
	user              bool
	id, avatar, email int
	// mayContain: values of this type can hold a user object.
	mayContain bool
	// fields: indexes of exported struct fields whose type may contain one.
	fields []int
}

var infos sync.Map // reflect.Type -> *typeInfo

func info(t reflect.Type) *typeInfo { return infoOf(t, map[reflect.Type]bool{}) }

// infoOf returns the cached info of t, computing (and caching) it first. A
// type that is being computed further up (a recursive type) is assumed to
// contain users: walking more than necessary is harmless, missing a user is
// not.
func infoOf(t reflect.Type, visiting map[reflect.Type]bool) *typeInfo {
	if ti, ok := infos.Load(t); ok {
		return ti.(*typeInfo)
	}
	if visiting[t] {
		return &typeInfo{id: -1, avatar: -1, email: -1, mayContain: true}
	}
	visiting[t] = true
	defer delete(visiting, t)
	actual, _ := infos.LoadOrStore(t, computeInfo(t, visiting))
	return actual.(*typeInfo)
}

func computeInfo(t reflect.Type, visiting map[reflect.Type]bool) *typeInfo {
	ti := &typeInfo{id: -1, avatar: -1, email: -1}
	may := func(ft reflect.Type) bool { return infoOf(ft, visiting).mayContain }
	switch t.Kind() {
	case reflect.Interface:
		ti.mayContain = true
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		ti.mayContain = may(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			switch name := jsonName(f); {
			case name == "id" && f.Type == uuidType:
				ti.id = i
			case name == "avatar_url" && f.Type == stringPtrType:
				ti.avatar = i
			case name == "email" && f.Type == stringType:
				ti.email = i
			}
			if may(f.Type) {
				ti.fields = append(ti.fields, i)
			}
		}
		ti.user = ti.id >= 0 && ti.avatar >= 0
		ti.mayContain = ti.user || len(ti.fields) > 0
	}
	return ti
}

func jsonName(f reflect.StructField) string {
	tag, ok := f.Tag.Lookup("json")
	if !ok {
		return f.Name
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" {
		return f.Name
	}
	return name
}

func reflectValue(v any) reflect.Value { return reflect.ValueOf(v) }

// collector finds user objects and the IDs that need a lookup.
type collector struct {
	users int
	ids   map[uuid.UUID]struct{}
}

func (c *collector) collect(v reflect.Value, depth int) {
	if depth > maxDepth || !v.IsValid() {
		return
	}
	ti := info(v.Type())
	if !ti.mayContain {
		return
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !v.IsNil() {
			c.collect(v.Elem(), depth+1)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			c.collect(v.Index(i), depth+1)
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			c.collect(it.Value(), depth+1)
		}
	case reflect.Struct:
		if ti.user {
			c.users++
			if ti.email >= 0 && v.Field(ti.email).String() != "" {
				return
			}
			if id := v.Field(ti.id).Interface().(uuid.UUID); id != uuid.Nil {
				if c.ids == nil {
					c.ids = map[uuid.UUID]struct{}{}
				}
				c.ids[id] = struct{}{}
			}
			return
		}
		for _, i := range ti.fields {
			c.collect(v.Field(i), depth+1)
		}
	}
}

// rebuild returns a copy of v in which every user object has avatar_url set
// to url(id, email). Subtrees that cannot contain a user are shared, not
// copied; nothing reachable from v is modified.
func rebuild(v reflect.Value, url func(id uuid.UUID, email string) *string, depth int) reflect.Value {
	if depth > maxDepth || !v.IsValid() {
		return v
	}
	t := v.Type()
	ti := info(t)
	if !ti.mayContain {
		return v
	}
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		out := reflect.New(t).Elem()
		out.Set(rebuild(v.Elem(), url, depth+1))
		return out
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		elem := rebuild(v.Elem(), url, depth+1)
		out := reflect.New(t.Elem())
		out.Elem().Set(elem)
		return out
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeSlice(t, v.Len(), v.Len())
		for i := range v.Len() {
			out.Index(i).Set(rebuild(v.Index(i), url, depth+1))
		}
		return out
	case reflect.Array:
		out := reflect.New(t).Elem()
		for i := range v.Len() {
			out.Index(i).Set(rebuild(v.Index(i), url, depth+1))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeMapWithSize(t, v.Len())
		for it := v.MapRange(); it.Next(); {
			out.SetMapIndex(it.Key(), rebuild(it.Value(), url, depth+1))
		}
		return out
	case reflect.Struct:
		out := reflect.New(t).Elem()
		out.Set(v)
		if ti.user {
			email := ""
			if ti.email >= 0 {
				email = v.Field(ti.email).String()
			}
			out.Field(ti.avatar).Set(reflect.ValueOf(url(v.Field(ti.id).Interface().(uuid.UUID), email)))
			return out
		}
		for _, i := range ti.fields {
			if f := out.Field(i); f.CanSet() {
				f.Set(rebuild(v.Field(i), url, depth+1))
			}
		}
		return out
	}
	return v
}
