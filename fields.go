package omnifuse

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// IsIn reports whether a value or reflect.Type embeds In.
func IsIn(v any) bool { return embeds(typeOf(v), inType) }

// IsOut reports whether a value or reflect.Type embeds Out.
func IsOut(v any) bool { return embeds(typeOf(v), outType) }

func typeOf(v any) reflect.Type {
	if t, ok := v.(reflect.Type); ok {
		return t
	}
	return reflect.TypeOf(v)
}

func embeds(t, marker reflect.Type) bool {
	if t == nil || t.Kind() != reflect.Struct {
		return false
	}
	if t == marker {
		return true
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && (f.Type == reflect.PointerTo(marker) || embeds(f.Type, marker)) {
			return true
		}
	}
	return false
}

// dep identifies a single binding or a group of elements of typ.
type dep struct {
	typ         reflect.Type
	name, group string
}

func (d dep) String() string {
	if d.name != "" {
		return fmt.Sprintf("%v name=%q", d.typ, d.name)
	}
	if d.group != "" {
		return fmt.Sprintf("%v group=%q", d.typ, d.group)
	}
	return d.typ.String()
}

// slot addresses one parameter or result, possibly nested inside In or Out.
type slot struct {
	dep
	index                   int
	path                    []int
	optional, soft, flatten bool
}

func (s slot) value(values []reflect.Value) reflect.Value {
	v := values[s.index]
	if len(s.path) > 0 {
		return v.FieldByIndex(s.path)
	}
	return v
}

func fields(t reflect.Type, index int, output, decorator bool) ([]slot, error) {
	var result []slot
	var walk func(reflect.Type, reflect.StructTag, []int) error
	walk = func(t reflect.Type, tag reflect.StructTag, path []int) error {
		if t.Kind() == reflect.Pointer && (IsIn(t.Elem()) || IsOut(t.Elem())) {
			return fmt.Errorf("use a value instead of a pointer to %v", t.Elem())
		}
		in, out := IsIn(t), IsOut(t)
		if output && in || !output && out {
			return fmt.Errorf("invalid parameter or result object %v", t)
		}
		if in || out {
			if tag.Get("name") != "" || tag.Get("group") != "" {
				return fmt.Errorf("cannot name or group object %v", t)
			}
			ignore := false
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if f.Anonymous && f.Type == inType {
					if raw, ok := f.Tag.Lookup("ignore-unexported"); ok {
						b, err := strconv.ParseBool(raw)
						if err != nil {
							return err
						}
						ignore = b
					}
				}
			}
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if f.Anonymous && (f.Type == inType || f.Type == outType) {
					continue
				}
				if !f.IsExported() {
					if ignore {
						continue
					}
					return fmt.Errorf("unexported field %s on %v", f.Name, t)
				}
				if err := walk(f.Type, f.Tag, append(path, i)); err != nil {
					return fmt.Errorf("%s: %w", f.Name, err)
				}
			}
			return nil
		}
		if output && t.Implements(errorType) {
			return fmt.Errorf("error must be the final result, got %v", t)
		}
		s := slot{dep: dep{typ: t, name: tag.Get("name")}, index: index, path: append([]int(nil), path...)}
		if raw, ok := tag.Lookup("optional"); ok {
			b, err := strconv.ParseBool(raw)
			if err != nil || output {
				return fmt.Errorf("invalid optional tag %q", raw)
			}
			s.optional = b
		}
		if group, ok := tag.Lookup("group"); ok {
			parts := strings.Split(group, ",")
			s.group = parts[0]
			if s.group == "" || s.name != "" || s.optional {
				return fmt.Errorf("invalid group tags %q", tag)
			}
			for _, mod := range parts[1:] {
				switch {
				case mod == "soft" && !output && !s.soft:
					s.soft = true
				case mod == "flatten" && output && !decorator && !s.flatten:
					s.flatten = true
				default:
					return fmt.Errorf("invalid group modifier %q", mod)
				}
			}
			if output && decorator {
				s.flatten = true
			}
			if !output || s.flatten {
				if t.Kind() != reflect.Slice {
					return fmt.Errorf("group %q requires a slice", s.group)
				}
				s.typ = t.Elem()
			}
		}
		result = append(result, s)
		return nil
	}
	err := walk(t, "", nil)
	return result, err
}
