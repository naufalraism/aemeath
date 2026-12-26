// Command random writes a Go program with random types, one route each, to
// compare what the server does with what the generators say about it:
//
//	bash examples/tscheck/random/run.sh 1 200 60   # seed, types, bodies per type
//
// The handwritten cases of verify.ts only have the combinations someone
// thought of; this finds the others. compare.mjs sends the bodies.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

//go:embed server.go.txt
var server string

// route tells compare.mjs what the types alone do not show.
type route struct {
	// Text is set when a value in the type is only checked by the server (a
	// Color, an IP address, a map of itself), so the schemas accept more.
	Text bool `json:"text"`
	// Number is set when the type has a json.Number: the server also reads
	// "1.5", which the types leave out.
	Number bool `json:"number"`
	// Bytes is set for a []byte. The server also reads a list of numbers.
	Bytes bool `json:"bytes"`
	// Lists is set for a []Color, which the server also reads from base64.
	Lists bool `json:"lists"`
	// Document is set when openapi.json cannot say what the Zod schema does:
	// OpenAPI 3.0 has no rule for the keys of a map or for base64.
	Document bool `json:"document"`
	// Fields are the kinds of the values of a form, query or header input.
	Fields map[string]string `json:"fields,omitempty"`
}

type gen struct {
	*rand.Rand
	routes map[string]*route
}

func (g *gen) one(list ...string) string { return list[g.IntN(len(list))] }
func (g *gen) chance(p float64) bool     { return g.Float64() < p }

var (
	texts   = []string{"string", "*string", "Name"}
	numbers = []string{"int", "*int", "int8", "uint16", "int32", "int64", "uint64", "float32", "float64", "time.Duration"}
	others  = []string{"bool", "*bool", "time.Time", "*time.Time", "[]byte", "*[]byte", "json.Number", "json.RawMessage", "any",
		"Color", "*Color", "Badge", "*Badge", "net.IP", "Level", "Menu"}
)

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// typ returns a type; known is how many named struct types exist already.
func (g *gen) typ(depth, known int) string {
	all := append(append(append([]string{}, texts...), numbers...), others...)
	if depth > 2 || g.chance(.6) {
		return g.one(all...)
	}
	switch g.IntN(10) {
	case 0, 1, 2:
		return "[]" + g.typ(depth+1, known)
	case 3:
		return "map[string]" + g.mapValue(depth, known)
	case 4:
		return "map[" + g.one("int", "uint8", "Color") + "]" + g.mapValue(depth, known)
	case 5:
		return "*[]" + g.typ(depth+1, known)
	case 6:
		return "[2]Pair"
	case 7, 8:
		if known > 0 {
			return g.one("", "*") + fmt.Sprintf("T%d", g.IntN(known))
		}
		return "Pair"
	}
	var fields []string
	for i := range 1 + g.IntN(2) {
		fields = append(fields, g.field(i, depth+1, known))
	}
	return "struct{ " + strings.Join(fields, "; ") + " }"
}

// mapValue is a type whose MarshalText works on a map value: a Badge, or a
// struct that has one, would need a pointer there and panics at startup.
func (g *gen) mapValue(depth, known int) string {
	t := g.typ(depth+1, known)
	switch {
	case t == "Badge", strings.HasPrefix(t, "T"):
		return "*" + t
	case strings.HasPrefix(t, "struct"), strings.HasPrefix(t, "map"):
		return "Name"
	}
	return t
}

// rules returns a validate tag that makes sense for the type. Types whose
// value only the server understands get no rules but required.
func (g *gen) rules(t string, optional bool) string {
	var out []string
	pointer := strings.HasPrefix(t, "*")
	list := strings.HasPrefix(strings.TrimPrefix(t, "*"), "[]") || strings.HasPrefix(t, "map[")
	if !optional && g.chance(.3) && (has(texts, t) || pointer || list || t == "json.RawMessage" || t == "json.Number") {
		out = append(out, "required")
	}
	if g.chance(.5) {
		switch {
		case has(texts, t):
			out = append(out, g.one("min=2", "max=5", "len=3", "min=2,max=4", "email", "url", "uuid", "date", "oneof=a bb ccc", "pattern=^[a-c]+$"))
		case has(numbers, t):
			out = append(out, g.one("min=1", "max=100", "gt=0", "lt=50", "gte=0,lte=7", "oneof=1 2 100"))
		case list:
			out = append(out, g.one("min=1", "max=2", "len=1"))
		}
	}
	return strings.Join(out, ",")
}

func (g *gen) field(i, depth, known int) string {
	t := g.typ(depth, known)
	name, js, optional := fmt.Sprintf("F%d", i), "", false
	quoted := false
	switch x := g.Float64(); {
	case x < .5:
		js = fmt.Sprintf("f%d", i)
	case x < .6:
		js, optional = fmt.Sprintf("f%d,omitempty", i), true
	case x < .65 && (has(numbers, t) || t == "bool" || t == "*bool"):
		js, quoted = fmt.Sprintf("f%d,string", i), true
	case x < .7:
		js, optional = "-", true
	}
	var tags []string
	if js != "" {
		tags = append(tags, fmt.Sprintf("json:%q", js))
	}
	if r := g.rules(t, optional); r != "" && !quoted {
		tags = append(tags, fmt.Sprintf("validate:%q", r))
	}
	if depth > 0 && g.chance(.05) { // counts only in the input of a route
		tags = append(tags, fmt.Sprintf(`%s:"id"`, g.one("path", "query", "form")))
	}
	return fmt.Sprintf("%s %s `%s`", name, t, strings.Join(tags, " "))
}

func (g *gen) body(i int) string {
	var fields []string
	first := 0
	if i > 3 && g.chance(.2) {
		fields, first = append(fields, g.one("", "*")+fmt.Sprintf("T%d", g.IntN(i))), 10
	}
	for k := range 1 + g.IntN(5) {
		fields = append(fields, g.field(first+k, 0, i))
	}
	return fmt.Sprintf("type T%d struct {\n%s\n}\n", i, strings.Join(fields, "\n"))
}

// params is an input of only form, query or header values.
func (g *gen) params(i int) string {
	kinds := map[string]string{
		"string": "text", "*string": "text", "Name": "text", "[]string": "texts", "bool": "bool", "*bool": "bool", "time.Time": "time",
	}
	src := g.one("form", "query", "header")
	name := fmt.Sprintf("P%d", i)
	r := &route{Fields: map[string]string{}}
	g.routes[name] = r
	var fields []string
	for k := range 1 + g.IntN(4) {
		t := g.one(append(append([]string{"bool", "*bool", "time.Time"}, texts...), numbers...)...)
		if src != "header" && g.chance(.3) {
			t = g.one("[]string", "[]int")
		}
		key := fmt.Sprintf("X-F%d", k)
		if r.Fields[key] = kinds[t]; r.Fields[key] == "" {
			r.Fields[key] = "number"
		}
		if t == "[]int" {
			r.Fields[key] = "numbers"
		}
		tag := fmt.Sprintf("%s:%q", src, key)
		if v := g.rules(t, false); v != "" {
			tag += fmt.Sprintf(" validate:%q", v)
		}
		fields = append(fields, fmt.Sprintf("F%d %s `%s`", k, t, tag))
	}
	return fmt.Sprintf("type %s struct {\n%s\n}\n", name, strings.Join(fields, "\n"))
}

func main() {
	seed := flag.Uint64("seed", 1, "the same seed gives the same types")
	n := flag.Int("types", 200, "how many body types; half as many parameter types come on top")
	out := flag.String("out", "", "directory for the program")
	flag.Parse()
	g := &gen{Rand: rand.New(rand.NewPCG(*seed, 0)), routes: map[string]*route{}}

	var b bytes.Buffer
	b.WriteString(server)
	bodies := make([]string, *n)
	for i := range bodies {
		bodies[i] = g.body(i)
		b.WriteString(bodies[i])
		r := &route{}
		mark(r, bodies, i, map[int]bool{})
		g.routes[fmt.Sprintf("T%d", i)] = r
	}
	for i := range *n / 2 {
		b.WriteString(g.params(i))
	}
	b.WriteString("func routes() {\n")
	for i := range *n {
		fmt.Fprintf(&b, "body[T%d](\"T%d\")\n", i, i)
	}
	for i := range *n / 2 {
		fmt.Fprintf(&b, "params[P%d](\"P%d\")\n", i, i)
	}
	b.WriteString("}\n")

	src, err := format.Source(b.Bytes())
	if err != nil {
		log.Fatal(err)
	}
	info, err := json.Marshal(g.routes)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	for name, content := range map[string][]byte{"main.go": src, "routes.json": info} {
		if err := os.WriteFile(filepath.Join(*out, name), content, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

// mark sets what route says about a type, also for what the types it uses have.
func mark(r *route, bodies []string, i int, seen map[int]bool) {
	if seen[i] {
		return
	}
	seen[i] = true
	uses := func(names ...string) bool {
		for _, n := range names {
			if strings.Contains(bodies[i], n) {
				return true
			}
		}
		return false
	}
	r.Text = r.Text || uses("Color", "net.IP", "Menu")
	r.Number = r.Number || uses("json.Number")
	r.Bytes = r.Bytes || uses("[]byte")
	r.Lists = r.Lists || uses("[]Color")
	r.Document = r.Document || uses("[]byte", "map[int]", "map[uint8]")
	for j := range i {
		if usesType(bodies[i], fmt.Sprintf("T%d", j)) {
			mark(r, bodies, j, seen)
		}
	}
}

func usesType(src, name string) bool {
	for _, word := range strings.FieldsFunc(src, func(r rune) bool { return strings.ContainsRune(" \n*[]{};", r) }) {
		if word == name {
			return true
		}
	}
	return false
}
