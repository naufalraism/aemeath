package aemeath

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// Every pair and many triples of bounds, against the plain definition: rules
// are refused exactly when no value passes all of them.
func TestRefusedRulesAreTheOnesNoValuePasses(t *testing.T) {
	try := func(typ reflect.Type, tag string, values []reflect.Value) {
		st := reflect.StructOf([]reflect.StructField{{Name: "F", Type: typ, Tag: reflect.StructTag(`json:"f" validate:"` + tag + `"`)}})
		var rules []rule
		msg := panicMessage(func() { _, rules = parseRules(st, st.Field(0)) })
		passes := ""
		single := map[string]rule{}
		for _, part := range strings.Split(tag, ",") {
			one := reflect.StructOf([]reflect.StructField{{Name: "F", Type: typ, Tag: reflect.StructTag(`json:"f" validate:"` + part + `"`)}})
			_, r := parseRules(one, one.Field(0))
			single[part] = r[0]
		}
		for _, v := range values {
			good := true
			for _, part := range strings.Split(tag, ",") {
				good = good && single[part].check(v) == ""
			}
			if good {
				passes = fmt.Sprintf("%#v", v)
				break
			}
		}
		if (msg == "") != (passes != "") {
			t.Errorf("%s %q: refused with %q, but %q passes", typ, tag, msg, passes)
		}
		if msg != "" {
			return
		}
		for _, v := range values { // together they mean what they mean alone
			together, alone := true, true
			for _, r := range rules {
				together = together && r.check(v) == ""
			}
			for _, part := range strings.Split(tag, ",") {
				alone = alone && single[part].check(v) == ""
			}
			if together != alone {
				t.Errorf("%s %q: %v passes %v, and each rule alone %v", typ, tag, v, together, alone)
			}
		}
	}
	var numbers, ints, words []string
	for n := range 4 {
		for _, r := range []string{"gt", "gte", "lt", "lte", "min", "max"} {
			numbers = append(numbers, fmt.Sprintf("%s=%d", r, n))
		}
		ints = append(ints, fmt.Sprintf("gte=%d", n), fmt.Sprintf("lte=%d", n), fmt.Sprintf("min=%d", n), fmt.Sprintf("max=%d", n))
		for _, r := range []string{"min", "max", "len"} {
			words = append(words, fmt.Sprintf("%s=%d", r, n))
		}
	}
	numbers = append(numbers, "oneof=1 3", "oneof=0", "oneof=2")
	ints = append(ints, "oneof=1 3", "oneof=0", "oneof=2")
	words = append(words, "oneof=a bbb", "oneof=cc", "oneof=é")
	var fs, is, ss, ls []reflect.Value
	for x := -2.0; x < 6; x += .5 {
		fs = append(fs, reflect.ValueOf(x))
	}
	for i := -2; i < 6; i++ {
		is = append(is, reflect.ValueOf(i))
	}
	for _, s := range []string{"", "a", "é", "zz", "cc", "zzz", "bbb", "zzzz"} {
		ss = append(ss, reflect.ValueOf(s))
	}
	for n := range 5 {
		ls = append(ls, reflect.ValueOf(make([]int, n)))
	}
	each := func(typ reflect.Type, rules []string, values []reflect.Value) {
		name := func(r string) string { n, _, _ := strings.Cut(r, "="); return n }
		n := 0
		for _, a := range rules {
			for _, b := range rules {
				if name(a) == name(b) {
					continue
				}
				try(typ, a+","+b, values)
				for _, c := range rules {
					if n++; n%5 == 0 && name(c) != name(a) && name(c) != name(b) {
						try(typ, a+","+b+","+c, values)
					}
				}
			}
		}
	}
	each(reflect.TypeFor[float64](), numbers, fs)
	each(reflect.TypeFor[int](), ints, is)
	each(reflect.TypeFor[string](), words, ss)
	each(reflect.TypeFor[[]int](), words[:12], ls)
}

// A long name is cut in the middle: never over the limit, never through a
// character, and both ends are those of the whole name.
func TestLongFieldNamesKeepBothEnds(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	letters := []string{"a", "é", "日", "😀", ".", "x"}
	for range 20000 {
		var p *fieldPath
		var whole strings.Builder
		word := func() string {
			var b strings.Builder
			for range r.IntN([]int{3, 40, 700}[r.IntN(3)]) + 1 {
				b.WriteString(letters[r.IntN(len(letters))])
			}
			return b.String()
		}
		for range r.IntN(6) {
			up := p
			switch r.IntN(3) {
			case 0:
				n := r.IntN(1000)
				p = &fieldPath{up: up, index: n, kind: pathIndex}
				fmt.Fprintf(&whole, "[%d]", n)
			case 1:
				w := word()
				p = &fieldPath{up: up, field: w, kind: pathKey}
				whole.WriteString("[" + w + "]")
			default:
				w := word()
				p = &fieldPath{up: up, field: w}
				if up != nil {
					whole.WriteString(".")
				}
				whole.WriteString(w)
			}
		}
		last := word()
		if p == nil {
			continue // a field of the input itself: a name from the code
		}
		whole.WriteString(".")
		whole.WriteString(last)
		want, got := whole.String(), p.name(last)
		if len(want) <= maxFieldName {
			if got != want {
				t.Fatalf("%q, want %q", got, want)
			}
			continue
		}
		ok := false
		for i := range got { // the dots may also be part of a name
			if strings.HasPrefix(got[i:], "...") && strings.HasPrefix(want, got[:i]) && strings.HasSuffix(want, got[i+3:]) && i > maxFieldName/2-12 && len(got)-i-3 > maxFieldName/2-12 {
				ok = true
			}
		}
		if len(got) > maxFieldName || !utf8.ValidString(got) || !ok {
			t.Fatalf("%d bytes from %d: %q", len(got), len(want), got)
		}
	}
}
