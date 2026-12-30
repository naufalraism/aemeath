package aemeath

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"math/big"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Info is the metadata of the OpenAPI document.
type Info struct {
	Title       string
	Version     string
	Description string
}

type routeSpec struct {
	method, path string
	in, out      reflect.Type
	cfg          routeConfig
}

// reservedSchemaNames are component names owned by Aemeath itself.
var reservedSchemaNames = []string{"Error", "ValidationError", "FieldError"}

// OpenAPI builds an OpenAPI 3.0 document from all typed routes.
//
// Named structs become reusable entries in components.schemas (referenced
// with $ref), so recursive types work. Types used as request input are named
// "<Type>Input" because their requiredness and constraints differ from the
// same type used in a response.
//
// The map is the JSON document: marshal it, serve it or compare it whole.
// Its exact contents are not part of the API's compatibility promise: a
// release may add keys, schemas or descriptions, so code that walks into it
// should tolerate entries it does not know.
func (a *App) OpenAPI(info Info) map[string]any {
	if info.Version == "" {
		info.Version = "0.1.0"
	}
	i := map[string]any{"title": info.Title, "version": info.Version}
	if info.Description != "" {
		i["description"] = info.Description
	}

	sb := newSchemaBuilder()
	paths := map[string]any{}
	secured := false
	usedIDs := map[string]bool{}
	for _, s := range a.specs {
		p := openAPIPath(s.path)
		item, _ := paths[p].(map[string]any)
		if item == nil {
			item = map[string]any{}
			paths[p] = item
		}
		op := s.operation(sb)
		// An operationId must be unique; the next routes with the same one
		// get a number, as the functions of client.ts do.
		base, _ := op["operationId"].(string)
		id := base
		for n := 2; usedIDs[id]; n++ {
			id = base + strconv.Itoa(n)
		}
		usedIDs[id] = true
		op["operationId"] = id
		item[strings.ToLower(s.method)] = op
		secured = secured || s.cfg.secure
	}

	schemas := sb.schemas
	schemas["Error"] = map[string]any{
		"type":       "object",
		"properties": map[string]any{"error": map[string]any{"type": "string"}},
		"required":   []string{"error"},
	}
	schemas["FieldError"] = map[string]any{
		"type": "object",
		"properties": map[string]any{
			"field":   map[string]any{"type": "string", "description": "Name of the invalid field, e.g. address.city or items[0].name"},
			"rule":    map[string]any{"type": "string", "description": "The validation rule that failed"},
			"param":   map[string]any{"type": "string", "description": "The rule's value, e.g. 50 for max=50; absent for rules without one"},
			"message": map[string]any{"type": "string"},
		},
		"required": []string{"field", "rule", "message"},
	}
	schemas["ValidationError"] = map[string]any{
		"type": "object",
		"properties": map[string]any{
			"error":  map[string]any{"type": "string"},
			"errors": map[string]any{"type": "array", "items": schemaRef("FieldError")},
		},
		"required": []string{"error", "errors"},
	}
	components := map[string]any{"schemas": schemas}
	if secured {
		components["securitySchemes"] = map[string]any{
			"bearerAuth": map[string]any{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"},
		}
	}
	return map[string]any{"openapi": "3.0.3", "info": i, "paths": paths, "components": components}
}

// EnableDocs registers GET /openapi.json and GET /docs.
//
// They are public. To serve them only to some users, use Group.EnableDocs on
// a group whose middleware checks them.
func (a *App) EnableDocs(info Info) {
	a.enableDocs(a, info)
}

// EnableDocs registers GET <prefix>/openapi.json and GET <prefix>/docs inside
// the group, behind the group's middlewares: for example docs that only
// signed-in admins can open. The document still describes the whole app.
func (g *Group) EnableDocs(info Info) {
	g.app.enableDocs(g, info)
}

func (a *App) enableDocs(r Router, info Info) {
	a.docsInfo = info // also the title of the document written for the CLI (EnvOpenAPIOut)
	var (
		mu     sync.Mutex
		cached []byte
		routes = -1
	)
	// Built once: it took 6 ms and 4 MB for 100 routes, and anyone may ask.
	document := func() ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if routes != len(a.specs) {
			var buf bytes.Buffer
			if err := encodeJSON(&buf, a.OpenAPI(info)); err != nil {
				return nil, err
			}
			buf.WriteByte('\n')
			cached, routes = buf.Bytes(), len(a.specs)
		}
		return cached, nil
	}
	r.Handle("GET", "/openapi.json", func(c *Ctx) error {
		doc, err := document()
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "application/json")
		_, err = c.W.Write(doc)
		return err
	})
	r.Handle("GET", "/docs", func(c *Ctx) error {
		c.W.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, err := io.WriteString(c.W, fmt.Sprintf(docsHTML, html.EscapeString(info.Title)))
		return err
	})
}

// docsHTML loads the OpenAPI document by a relative URL ("openapi.json"), so
// the page finds it next to itself behind a reverse proxy that adds a path
// prefix, and inside a Group.
//
// It loads Scalar from a CDN at a pinned version, with a Subresource
// Integrity hash: the browser refuses to run the file if the CDN serves
// anything else, so neither a new upstream release nor a compromised CDN can
// change what runs on your origin. To bump the version, update both the URL
// and the hash (it is the sha384 of dist/browser/standalone.js in the npm
// package):
//
//	npm pack @scalar/api-reference@VERSION && tar xzf scalar-api-reference-VERSION.tgz
//	echo "sha384-$(openssl dgst -sha384 -binary package/dist/browser/standalone.js | openssl base64 -A)"
const docsHTML = `<!doctype html>
<html><head><meta charset="utf-8"><title>%s</title>
<meta name="viewport" content="width=device-width, initial-scale=1"></head>
<body>
<script id="api-reference" data-url="openapi.json"></script>
<script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.76.4/dist/browser/standalone.js" integrity="sha384-hwB9WroDTpZaI38gr+u9CXA6ksz5gUYgD2GxXazKl/agT1L2GWUiRFWGJYNiFu4Q" crossorigin="anonymous"></script>
</body></html>`

var pathParamRe = regexp.MustCompile(`\{([^}.$]+)(?:\.\.\.)?\}`)

func openAPIPath(p string) string {
	p = strings.TrimSuffix(p, "{$}")
	return strings.ReplaceAll(p, "...}", "}")
}

func jsonContent(schema map[string]any) map[string]any {
	return map[string]any{"application/json": map[string]any{"schema": schema}}
}

func schemaRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/schemas/" + name}
}

func (s routeSpec) operation(sb *schemaBuilder) map[string]any {
	op := map[string]any{}
	op["operationId"] = s.opID()
	if s.cfg.summary != "" {
		op["summary"] = s.cfg.summary
	}
	if s.cfg.description != "" {
		op["description"] = s.cfg.description
	}
	if len(s.cfg.tags) > 0 {
		op["tags"] = s.cfg.tags
	}
	if s.cfg.deprecated {
		op["deprecated"] = true
	}
	if s.cfg.secure {
		op["security"] = []any{map[string]any{"bearerAuth": []any{}}}
	}

	params := []any{}
	declared := map[string]bool{}
	t := s.in
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	hasBody := false
	if t.Kind() == reflect.Struct {
		for _, f := range flatFields(t) {
			src, name := paramSource(f.StructField)
			if src == "" {
				continue
			}
			schema := sb.annotate(sb.schemaOf(f.Type, true), f.StructField, true)
			params = append(params, map[string]any{
				"name": name, "in": src,
				"required": src == "path" || hasRequired(f.StructField),
				"schema":   schema,
			})
			declared[src+":"+name] = true
		}
		if form := sb.formBody(t); form != nil { // refused at registration for a GET
			hasBody = true
			ct := "application/x-www-form-urlencoded"
			if formHasFile(t) {
				ct = "multipart/form-data"
			}
			op["requestBody"] = map[string]any{
				"required": form["required"] != nil,
				"content":  map[string]any{ct: map[string]any{"schema": form}},
			}
		} else if bodyMethod(s.method) {
			body := sb.structSchema(t, true, true)
			if len(body["properties"].(map[string]any)) > 0 {
				hasBody = true
				op["requestBody"] = map[string]any{
					"required": body["required"] != nil,
					"content":  jsonContent(body),
				}
			}
		}
	} else if bodyMethod(s.method) { // a list, a map or one value
		hasBody = true
		op["requestBody"] = map[string]any{
			"required": typeNeedsValue(t),
			"content":  jsonContent(sb.schemaOf(t, true)),
		}
	}
	// Path params present in the pattern but not declared in the input struct.
	for _, m := range pathParamRe.FindAllStringSubmatch(s.path, -1) {
		if !declared["path:"+m[1]] {
			params = append(params, map[string]any{
				"name": m[1], "in": "path", "required": true,
				"schema": map[string]any{"type": "string"},
			})
		}
	}
	if len(params) > 0 {
		op["parameters"] = params
	}

	success := map[string]any{"description": "Success"}
	if bodyAllowed(s.cfg.status) && s.out != reflect.TypeFor[Handled]() {
		success["content"] = jsonContent(sb.schemaOf(s.out, false))
	}
	responses := map[string]any{
		strconv.Itoa(s.cfg.status): success,
		"500":                      map[string]any{"description": "Internal server error", "content": jsonContent(schemaRef("Error"))},
	}
	if len(params) > 0 || hasBody {
		responses["400"] = map[string]any{"description": "Malformed request (for example an invalid JSON body or parameter)", "content": jsonContent(schemaRef("Error"))}
		responses["422"] = map[string]any{"description": "Validation failed", "content": jsonContent(schemaRef("ValidationError"))}
	}
	if hasBody {
		responses["413"] = map[string]any{"description": "Request body too large", "content": jsonContent(schemaRef("Error"))}
		responses["415"] = map[string]any{"description": "Unsupported Content-Type", "content": jsonContent(schemaRef("Error"))}
	}
	if s.cfg.secure {
		responses["401"] = map[string]any{"description": "Missing or invalid token", "content": jsonContent(schemaRef("Error"))}
	}
	op["responses"] = responses
	return op
}

var timeType = reflect.TypeFor[time.Time]()

const maxSchemaDepth = 8

type nameKey struct {
	t     reflect.Type
	input bool
}

type schemaBuilder struct {
	schemas map[string]any
	owner   map[string]nameKey
}

func newSchemaBuilder() *schemaBuilder {
	sb := &schemaBuilder{
		schemas: map[string]any{},
		owner:   map[string]nameKey{},
	}
	for _, n := range reservedSchemaNames {
		sb.owner[n] = nameKey{}
	}
	return sb
}

var nonNameChars = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// nameFor is the name of t in components.schemas, and whether it is new there.
func (sb *schemaBuilder) nameFor(key nameKey) (string, bool) {
	base := upperFirst(strings.Trim(nonNameChars.ReplaceAllString(typeName(key.t), "_"), "_"))
	if base == "" {
		base = "Anonymous"
	}
	if key.input {
		base += "Input"
	}
	for name, i := base, 2; ; i++ {
		if o, taken := sb.owner[name]; !taken || o == key {
			sb.owner[name] = key
			return name, !taken
		}
		name = base + strconv.Itoa(i)
	}
}

// ref registers a named struct in components.schemas and returns a $ref to it.
func (sb *schemaBuilder) ref(t reflect.Type, input bool) map[string]any {
	name, isNew := sb.nameFor(nameKey{t, input})
	if isNew {
		sb.schemas[name] = sb.structSchema(t, input, false)
	}
	return schemaRef(name)
}

func (sb *schemaBuilder) schemaOf(t reflect.Type, input bool) map[string]any {
	ptr := false
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
		ptr = true
	}
	var s map[string]any
	switch {
	case t == timeType:
		s = map[string]any{"type": "string", "format": "date-time"}
	case isCustomJSON(t):
		return map[string]any{} // MarshalJSON / json.RawMessage: any JSON value
	case travelsAsText(t, input):
		s = map[string]any{"type": "string"}
		if t.Name() == "UUID" {
			s["format"] = "uuid"
		}
	case t == jsonNumberType:
		s = map[string]any{"type": "number"}
	default:
		s = sb.kindSchema(t, input)
	}
	if ptr && !input {
		s = withNull(s, true)
	}
	return s
}

func (sb *schemaBuilder) kindSchema(t reflect.Type, input bool) map[string]any {
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		s := map[string]any{"type": "integer"}
		switch t.Kind() {
		case reflect.Int, reflect.Int64:
			s["format"] = "int64" // without it, Kotlin and Java clients take 32 bits
		case reflect.Int32:
			s["format"] = "int32"
		}
		return withRange(s, t.Kind())
	case reflect.Float32, reflect.Float64:
		return withRange(map[string]any{"type": "number"}, t.Kind())
	case reflect.Slice, reflect.Array:
		if isBytes(t) {
			return map[string]any{"type": "string", "format": "byte"}
		}
		s := map[string]any{"type": "array", "items": sb.schemaOf(t.Elem(), input)}
		if n := neededItems(t, input); n > 0 {
			s["minItems"] = n
		}
		return withNull(s, !input && nilIsNull && t.Kind() == reflect.Slice)
	case reflect.Map:
		return withNull(map[string]any{"type": "object", "additionalProperties": sb.schemaOf(t.Elem(), input)}, !input && nilIsNull)
	case reflect.Struct:
		if t.Name() != "" {
			return sb.ref(t, input)
		}
		return sb.structSchema(t, input, false)
	}
	return map[string]any{}
}

func (sb *schemaBuilder) structSchema(t reflect.Type, input bool, skipParams bool) map[string]any {
	props := map[string]any{}
	var required []string
	fields := nestedFields(t)
	if skipParams { // the input struct of a route
		fields = jsonFields(t)
	}
	for _, f := range fields {
		if src, _ := paramSource(f); src != "" || jsonSkipped(f) {
			continue
		}
		name := jsonName(f)
		if jsonQuoted(f) {
			// `json:",string"`: a number or boolean sent as a JSON string.
			schema := withNull(map[string]any{"type": "string", "pattern": quotedPattern(f.Type)}, acceptsNull(f, input))
			props[name] = sb.annotate(schema, f, false)
		} else {
			schema := sb.schemaOf(f.Type, input)
			if input && acceptsNull(f, true) {
				schema = withNull(schema, true) // null means "not provided"
			}
			props[name] = sb.annotate(schema, f, input)
		}

		// Requiredness depends on direction: input uses `validate:"required"`,
		// output uses the absence of `omitempty`.
		if input {
			if inputRequired(f) {
				required = append(required, name)
			}
		} else if !outputOptional(f) {
			required = append(required, name)
		}
	}
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// annotate adds documentation (`description` and `example` tags) and, for
// input, the constraints of the field's `validate` rules to a schema.
func (sb *schemaBuilder) annotate(schema map[string]any, f reflect.StructField, input bool) map[string]any {
	extras := map[string]any{}
	if d := f.Tag.Get("description"); d != "" {
		extras["description"] = d
	}
	if ex := f.Tag.Get("example"); ex != "" {
		extras["example"], _ = exampleValue(f, ex, input) // checked at registration
	}
	if input {
		rc := ruleConstraints(f)
		keepTighter(rc, schema)
		if enum := reflect.ValueOf(rc["enum"]); enum.IsValid() && schema["nullable"] == true {
			var withNil []any // an enum has to list null as well
			for i := range enum.Len() {
				withNil = append(withNil, enum.Index(i).Interface())
			}
			rc["enum"] = append(withNil, nil)
		}
		for k, v := range rc {
			extras[k] = v
		}
	}
	if len(extras) == 0 {
		return schema
	}
	if _, isRef := schema["$ref"]; isRef {
		extras["allOf"] = []any{schema}
		return extras
	}
	for k, v := range extras {
		schema[k] = v
	}
	return schema
}

// exampleValue turns the `example` tag of f into the value /openapi.json
// shows, with the type the field has on the wire: a `json:",string"` number
// stays a string, an integer keeps every digit, a list or an object is
// decoded from its JSON. The tag has it as a request does; the example of a
// response is what the field is written as. It fails when raw is not a value of
// that type.
func exampleValue(f reflect.StructField, raw string, input bool) (any, error) {
	t := f.Type
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if jsonQuoted(f) {
		if _, err := scalarExample(t, raw); err != nil {
			return nil, err
		}
		return raw, nil
	}
	if isCustomJSON(t) || travelsAsText(t, input) {
		return jsonExample(t, raw)
	}
	if readsText(t) { // a response with a type that is text in a request only
		quoted, _ := json.Marshal(raw)
		v := reflect.New(t)
		_ = json.Unmarshal(quoted, v.Interface()) // checked at registration
		return v.Elem().Interface(), nil
	}
	if t == jsonNumberType {
		_, err := scalarExample(reflect.TypeFor[float64](), raw)
		return json.Number(raw), err
	}
	switch t.Kind() {
	case reflect.String, reflect.Interface:
		return raw, nil
	case reflect.Slice, reflect.Array, reflect.Map, reflect.Struct:
		return jsonExample(t, raw)
	}
	return scalarExample(t, raw)
}

// scalarExample parses a number or a boolean of kind t.Kind().
func scalarExample(t reflect.Type, raw string) (any, error) {
	switch t.Kind() {
	case reflect.Bool:
		return strconv.ParseBool(raw)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.ParseInt(raw, 10, t.Bits())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.ParseUint(raw, 10, t.Bits())
	case reflect.Float32, reflect.Float64:
		n, err := strconv.ParseFloat(raw, t.Bits())
		if math.IsNaN(n) || math.IsInf(n, 0) {
			err = errors.New("JSON has no NaN or infinity")
		}
		return n, err
	}
	return raw, nil
}

// jsonExample decodes raw as the JSON of a t (a list, an object, a type with
// its own JSON). A value JSON writes as a string (a time, []byte) may be
// written without the quotes.
func jsonExample(t reflect.Type, raw string) (any, error) {
	quoted, _ := json.Marshal(raw)
	if json.Unmarshal(quoted, reflect.New(t).Interface()) == nil {
		return raw, nil
	}
	v := reflect.New(t)
	if err := json.Unmarshal([]byte(raw), v.Interface()); err != nil {
		return nil, err
	}
	return v.Elem().Interface(), nil
}

// ruleConstraints maps `validate` rules to OpenAPI schema keywords.
func ruleConstraints(f reflect.StructField) map[string]any {
	required, rules := parseRules(reflect.TypeOf(struct{}{}), f)
	out := map[string]any{}
	class := wireClass(f.Type)
	base := f.Type
	for base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	isMap := base.Kind() == reflect.Map
	inBytes := isBytes(base)
	if required && !hasRule(rules, "oneof") { // a min or len below may ask for more
		switch emptyIsMissing(f) {
		case reflect.String:
			out["minLength"] = 1
		case reflect.Slice:
			out["minItems"] = 1
		case reflect.Map:
			out["minProperties"] = 1
		}
	}
	lo, hi := bound{lower: true}, bound{}
	for _, r := range rules {
		switch class {
		case kindString:
			switch r.name {
			case "min":
				lo.offer(r, false)
			case "max":
				hi.offer(r, false)
			case "len":
				lo.offer(r, false)
				hi.offer(r, false)
			case "oneof":
				var enum []string
				for _, i := range oneofAllowed(f.Type, rules) {
					enum = append(enum, r.set[i])
				}
				out["enum"] = enum
			case "email":
				out["format"], out["pattern"] = "email", emailPattern
			case "url":
				out["format"], out["pattern"] = "uri", urlPattern
			case "uuid":
				out["format"], out["pattern"] = "uuid", uuidPattern
			case "date":
				out["format"], out["pattern"] = "date", datePattern
			case "pattern":
				// OpenAPI patterns are JavaScript regular expressions without
				// flags; leave out what cannot be expressed that way.
				// The pattern is meant for u-mode, which JSON Schema
				// validators use (ajv does by default).
				if p, flags, _ := jsRegexp(r.arg); flags == "u" {
					out["pattern"] = p
				}
			}
		case kindNumber:
			switch r.name {
			case "min", "gte":
				lo.offer(r, false)
			case "gt":
				lo.offer(r, true)
			case "max", "lte":
				hi.offer(r, false)
			case "lt":
				hi.offer(r, true)
			case "oneof":
				var enum []any
				for _, i := range oneofAllowed(f.Type, rules) {
					enum = append(enum, jsonNum(r.nums[i], r.exactSet[i]))
				}
				out["enum"] = enum
			}
		case kindList:
			if inBytes {
				r.num = math.Ceil(r.num/3) * 4 // three bytes are four characters of base64
			}
			switch r.name {
			case "min":
				lo.offer(r, false)
			case "max":
				hi.offer(r, false)
			case "len":
				lo.offer(r, false)
				hi.offer(r, false)
			}
		}
	}
	// Several rules can bound one side (gt=5,min=3; len=5,min=3): the
	// server enforces all of them, so the tightest is the one to document.
	switch class {
	case kindString:
		lo.writeLength(out, "minLength")
		hi.writeLength(out, "maxLength")
	case kindNumber:
		lo.writeNumber(out, "minimum", "exclusiveMinimum")
		hi.writeNumber(out, "maximum", "exclusiveMaximum")
	case kindList:
		switch {
		case inBytes:
			lo.writeLength(out, "minLength")
			hi.writeLength(out, "maxLength")
		case isMap:
			lo.writeLength(out, "minProperties")
			hi.writeLength(out, "maxProperties")
		default:
			lo.writeLength(out, "minItems")
			hi.writeLength(out, "maxItems")
		}
	}
	return out
}

// withNull marks a schema nullable: a nil pointer is encoded as JSON null in responses.
//
// "nullable" only works next to a "type", and OpenAPI 3.0 has no type null, so
// a reference gets a second choice that is null and nothing else.
func withNull(schema map[string]any, nullable bool) map[string]any {
	if !nullable {
		return schema
	}
	if _, isRef := schema["$ref"]; isRef {
		return map[string]any{"anyOf": []any{schema, map[string]any{"type": "object", "nullable": true, "enum": []any{nil}}}}
	}
	if schema["type"] == nil {
		return schema // any value, null too; validators refuse "nullable" on its own
	}
	schema["nullable"] = true
	return schema
}

// formFields returns the form-tagged fields of t.
func formFields(t reflect.Type) []flatField {
	var out []flatField
	for _, f := range flatFields(t) {
		if formName(f.StructField) != "" {
			out = append(out, f)
		}
	}
	return out
}

func formHasFile(t reflect.Type) bool {
	for _, f := range formFields(t) {
		if isFileType(f.Type) {
			return true
		}
	}
	return false
}

// formBody builds the request-body schema of a form input, or nil if t has no form fields.
func (sb *schemaBuilder) formBody(t reflect.Type) map[string]any {
	ff := formFields(t)
	if len(ff) == 0 {
		return nil
	}
	props := map[string]any{}
	var required []string
	for _, f := range ff {
		name := formName(f.StructField)
		var schema map[string]any
		switch f.Type {
		case fileHeaderPtrType:
			schema = map[string]any{"type": "string", "format": "binary"}
		case fileHeaderSliceType:
			schema = map[string]any{"type": "array", "items": map[string]any{"type": "string", "format": "binary"}}
		default:
			schema = sb.schemaOf(f.Type, true)
		}
		schema = sb.annotate(schema, f.StructField, true)
		if ms := f.Tag.Get("maxsize"); ms != "" {
			text := "Maximum file size: " + ms
			if d := f.Tag.Get("description"); d != "" {
				text = d + " (" + text + ")"
			}
			schema["description"] = text
		}
		if ac := f.Tag.Get("accept"); ac != "" {
			schema["x-accept"] = strings.Split(ac, ",")
		}
		props[name] = schema
		if inputRequired(f.StructField) {
			required = append(required, name)
		}
	}
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// maxFloat32JSON is the largest number encoding/json reads into a float32:
// 2^128 - 2^103, halfway between MaxFloat32 and the next power of two.
// Anything larger overflows and the request is refused.
const maxFloat32JSON = 3.4028235677973366e38

// numberRange is the range of values encoding/json accepts for a Go number
// type, when it is narrower than JavaScript's safe integers. hi is 0 when
// only the lower bound applies (uint, uint64).
func numberRange(k reflect.Kind) (lo, hi float64, ok bool) {
	switch k {
	case reflect.Int8:
		return math.MinInt8, math.MaxInt8, true
	case reflect.Int16:
		return math.MinInt16, math.MaxInt16, true
	case reflect.Int32:
		return math.MinInt32, math.MaxInt32, true
	case reflect.Uint8:
		return 0, math.MaxUint8, true
	case reflect.Uint16:
		return 0, math.MaxUint16, true
	case reflect.Uint32:
		return 0, math.MaxUint32, true
	case reflect.Uint, reflect.Uint64, reflect.Uintptr:
		return 0, 0, true
	case reflect.Float32:
		return -maxFloat32JSON, maxFloat32JSON, true
	}
	return 0, 0, false
}

// withRange adds the type's range to a number schema.
func withRange(s map[string]any, k reflect.Kind) map[string]any {
	if lo, hi, ok := numberRange(k); ok {
		s["minimum"] = lo
		if hi != 0 {
			s["maximum"] = hi
		}
	}
	return s
}

// bound is the tightest of the rules that limit one side of a value.
type bound struct {
	lower bool
	r     *rule
	excl  bool
}

// offer keeps r if it is tighter than the bound so far: a higher lower
// bound or a lower upper bound, or the same value exclusive.
func (b *bound) offer(r rule, excl bool) {
	if b.r != nil {
		c := exactOf(r.num, r.exact).Cmp(exactOf(b.r.num, b.r.exact))
		if !b.lower {
			c = -c
		}
		if c < 0 || c == 0 && !excl {
			return
		}
	}
	b.r, b.excl = &r, excl
}

func (b bound) writeLength(out map[string]any, key string) {
	if b.r != nil {
		out[key] = jsonNum(b.r.num, b.r.exact)
		if n := b.r.num; n < 1<<53 {
			out[key] = int(n)
		}
	}
}

func (b bound) writeNumber(out map[string]any, key, exclKey string) {
	if b.r != nil {
		out[key] = jsonNum(b.r.num, b.r.exact)
		if b.excl {
			out[exclKey] = true
		}
	}
}

// exactOf is a rule's number as a big.Rat, for comparing bounds.
func exactOf(f float64, exact *big.Rat) *big.Rat {
	if exact != nil {
		return exact
	}
	return new(big.Rat).SetFloat64(f)
}

// jsonNum is a rule's number for a JSON document: a float64, or the exact
// digits (a json.Number) when the rule kept an exact value that a float64
// would round.
func jsonNum(f float64, exact *big.Rat) any {
	if exact == nil {
		return f
	}
	return json.Number(numText(f, exact))
}

// asFloat reads a number written by jsonNum.
func asFloat(v any) float64 {
	if n, ok := v.(json.Number); ok {
		f, _ := n.Float64() // too large is an infinity
		return f
	}
	f, _ := v.(float64)
	return f
}

// keepTighter drops a rule's bound when the type's own range is already
// narrower (a "gte=-1" rule on a uint must not document minimum -1).
func keepTighter(rules, schema map[string]any) {
	for _, b := range []struct {
		key, excl string
		lower     bool
	}{{"minimum", "exclusiveMinimum", true}, {"maximum", "exclusiveMaximum", false}} {
		rv := asFloat(rules[b.key]) // 0 without a rule: never beyond the range
		tv, ok := schema[b.key].(float64)
		if !ok {
			continue
		}
		if (b.lower && rv < tv) || (!b.lower && rv > tv) {
			delete(rules, b.key)
			delete(rules, b.excl)
		}
	}
}
