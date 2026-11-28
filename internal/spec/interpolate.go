package spec

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// LookupFunc returns the value of a variable and whether it is set.
type LookupFunc func(name string) (string, bool)

// Interpolate replaces variable references in every string value of the spec
// (ADR-0022):
//
//	${VAR}           value of VAR; error if VAR is not set
//	${VAR:-default}  value of VAR, or default if VAR is unset or empty
//	$${              a literal "${"
//
// Bare $VAR and $(...) are left untouched, so shell snippets in commands work as written.
// Substitution happens after YAML parsing, so values can't break the YAML structure.
func (s *Spec) Interpolate(lookup LookupFunc) error {
	return InterpolateValue(s, "", lookup)
}

// InterpolateValue applies the same substitution to every string reachable
// from ptr (a pointer to a struct, e.g. *Node). path prefixes error locations.
func InterpolateValue(ptr any, path string, lookup LookupFunc) error {
	in := &interpolator{lookup: lookup}
	in.walk(reflect.ValueOf(ptr).Elem(), path)
	sort.Strings(in.errs)
	if len(in.errs) > 0 {
		return errors.New(strings.Join(in.errs, "\n"))
	}
	return nil
}

type interpolator struct {
	lookup LookupFunc
	errs   []string
}

// walk visits every string reachable from v, with path being its YAML location
// (e.g. "nodes[1].env.PGPASSWORD") for error messages.
func (in *interpolator) walk(v reflect.Value, path string) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			in.walk(v.Elem(), path)
		}
	case reflect.Struct:
		t := v.Type()
		for i := range t.NumField() {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if !f.IsExported() || name == "-" {
				continue
			}
			in.walk(v.Field(i), join(path, name))
		}
	case reflect.Slice:
		for i := range v.Len() {
			in.walk(v.Index(i), fmt.Sprintf("%s[%d]", path, i))
		}
	case reflect.Map:
		if v.Type().Elem().Kind() != reflect.String {
			return
		}
		for _, k := range v.MapKeys() {
			if out, ok := in.expand(v.MapIndex(k).String(), join(path, k.String())); ok {
				v.SetMapIndex(k, reflect.ValueOf(out).Convert(v.Type().Elem()))
			}
		}
	case reflect.String:
		if out, ok := in.expand(v.String(), path); ok {
			v.SetString(out)
		}
	}
}

// expand substitutes the references in s. ok is false if s had errors.
func (in *interpolator) expand(s, path string) (string, bool) {
	if !strings.Contains(s, "${") {
		return s, true
	}
	var b strings.Builder
	ok := true
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "$${"):
			b.WriteString("${")
			i += 3
		case strings.HasPrefix(s[i:], "${"):
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				in.errs = append(in.errs, fmt.Sprintf("%s: unterminated ${ in %q", path, s))
				return s, false
			}
			ref := s[i+2 : i+end]
			name, def, hasDef := strings.Cut(ref, ":-")
			if !envKey.MatchString(name) {
				in.errs = append(in.errs, fmt.Sprintf("%s: invalid variable reference ${%s}", path, ref))
				ok = false
			} else if val, set := in.lookup(name); set && (val != "" || !hasDef) {
				b.WriteString(val)
			} else if hasDef {
				b.WriteString(def)
			} else {
				in.errs = append(in.errs, fmt.Sprintf("%s: variable %s is not set (define it in .env or in the environment)", path, name))
				ok = false
			}
			i += end + 1
		default:
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String(), ok
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}
