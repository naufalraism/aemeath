package aemeath_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type (
	日本 struct {
		A int `json:"a"`
	}
	ñ struct {
		B int `json:"b"`
	}
	Ünit[T any] struct {
		V T `json:"v"`
	}
)

// Names that TypeScript and OpenAPI cannot spell get one that they can, each
// its own.
func TestTypesWithoutALetterOfTheAlphabet(t *testing.T) {
	app := aemeath.New()
	aemeath.POST(app, "/x", func(_ *aemeath.Ctx, _ struct {
		A 日本        `json:"a"`
		B ñ         `json:"b"`
		C Ünit[日本]  `json:"c"`
		D Ünit[int] `json:"d"`
	}) (struct {
		A 日本 `json:"a"`
		B ñ  `json:"b"`
	}, error) {
		panic("not called")
	})
	doc, err := json.Marshal(app.OpenAPI(aemeath.Info{}))
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Components struct {
			Schemas map[string]struct{ Properties map[string]any }
		}
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	for field := range map[string]bool{"a": true, "b": true} {
		found := 0
		for name, s := range d.Components.Schemas {
			if strings.Trim(name, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.-") != "" {
				t.Errorf("OpenAPI has the schema name %q", name)
			}
			if _, ok := s.Properties[field]; ok && len(s.Properties) == 1 {
				found++
			}
		}
		if found == 0 {
			t.Errorf("no schema with %s: %s", field, doc)
		}
	}
	ts := app.TypeScriptClient()
	seen := map[string]bool{}
	for _, line := range strings.Split(ts, "\n") {
		if name, ok := strings.CutPrefix(line, "export interface "); ok {
			name, _, _ = strings.Cut(name, " ")
			if name == "" || seen[name] {
				t.Errorf("two types named %q", name)
			}
			seen[name] = true
		}
	}
	if len(seen) < 6 {
		t.Errorf("types are missing: %v", seen)
	}
}
