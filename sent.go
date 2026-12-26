package aemeath

import (
	"encoding/json"
	"fmt"
	"strings"
)

// jsonBody is the JSON body a typed route was called with, for Ctx.Sent.
type jsonBody struct {
	info *inputInfo
	raw  []byte
	keys map[string]json.RawMessage // made by the first Sent
}

// Sent reports whether the request's JSON body has the field, given by its
// JSON name, also when its value is null. A PATCH needs it to tell "leave
// this alone" from "clear this", because the input holds nil for both:
//
//	type PatchTask struct {
//		ID  int     `path:"id"`
//		Due *string `json:"due"`
//	}
//
//	if c.Sent("due") {
//		task.Due = in.Due // {"due": null} clears it; {} does not get here
//	}
//
// It looks at the top level of the body. It works in typed routes with a JSON
// body, and panics for a name that is not a JSON field of the input type, so
// a typing error does not become "never sent".
func (c *Ctx) Sent(name string) bool {
	b := &c.body
	if b.info == nil {
		panic(fmt.Sprintf("aemeath: c.Sent(%q) needs a typed route (aemeath.PATCH, POST, ...) with a JSON body", name))
	}
	known := false
	for _, f := range b.info.plan.fields {
		known = known || (f.jsonKey == name && name != "")
	}
	if !known {
		panic(fmt.Sprintf("aemeath: c.Sent(%q): the input type %s has no field %q in its JSON body", name, b.info.typ, name))
	}
	if b.keys == nil {
		b.keys = map[string]json.RawMessage{}
		_ = json.Unmarshal(b.raw, &b.keys) // valid: it was decoded into the input
	}
	if _, ok := b.keys[name]; ok {
		return true
	}
	for k := range b.keys { // encoding/json accepts any case
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}
