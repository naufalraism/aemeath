package aemeath

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// errorsFull reports whether no more validation errors should be collected
// (limit 0 means no limit).
func errorsFull(errs []FieldError, limit int) bool {
	return limit > 0 && len(errs) >= limit
}

// capErrors trims errs to the limit (a field with several failing rules can
// add more than one past the check).
func capErrors(errs []FieldError, limit int) []FieldError {
	if limit > 0 {
		return errs[:min(len(errs), limit)]
	}
	return errs
}

type routeConfig struct {
	summary     string
	description string
	tags        []string
	status      int
	opID        string
	deprecated  bool
	secure      bool
}

// RouteOption configures route metadata or behavior.
type RouteOption func(*routeConfig)

// OperationID names a route explicitly (used in OpenAPI and as the TypeScript client function name).
func OperationID(id string) RouteOption { return func(c *routeConfig) { c.opID = id } }

// Summary adds a short description to the route (shown in the OpenAPI docs).
func Summary(s string) RouteOption { return func(c *routeConfig) { c.summary = s } }

// Description adds a longer description (Markdown) to the route in the OpenAPI docs.
func Description(s string) RouteOption { return func(c *routeConfig) { c.description = s } }

// Tags groups the route under one or more categories in OpenAPI.
func Tags(t ...string) RouteOption { return func(c *routeConfig) { c.tags = t } }

// Status changes the default (200 OK) HTTP status code of a successful
// response. A code outside 200-599 is refused when the route is registered.
func Status(code int) RouteOption { return func(c *routeConfig) { c.status = code } }

// Deprecated marks the route as deprecated in the OpenAPI docs.
func Deprecated() RouteOption { return func(c *routeConfig) { c.deprecated = true } }

// RequireAuth makes the route answer 401 unless a middleware authenticated
// the caller (see Ctx.MarkAuthenticated; jwt.Middleware does it for you). It
// also documents the route as protected by a Bearer token in the OpenAPI
// docs, with a 401 response. It works on typed routes, on Handle and in the
// Options of a group.
//
// It is a safety net, not the authentication itself: a route with RequireAuth
// and no authentication middleware in front of it refuses every request.
func RequireAuth() RouteOption { return func(c *routeConfig) { c.secure = true } }

func newRouteConfig(opts []RouteOption) routeConfig {
	cfg := routeConfig{status: http.StatusOK}
	for _, o := range opts {
		o(&cfg)
	}
	return cfg
}

// inputInfo is everything computed once, at registration, about an input type.
type inputInfo struct {
	typ    reflect.Type
	plan   *typePlan
	items  *typePlan   // of the structs in a body that is a list or a map; plan is empty then
	params []flatField // fields bound from path, query, header or cookie
	forms  []flatField // fields bound from an urlencoded or multipart form body

	sentOnce sync.Once
	wantSent bool

	growth growth // see decodedSize
}

// needsSent reports whether validation needs to know which keys the JSON body
// has (see typePlan.validate). It is false for inputs without rules, which
// then pay nothing for it.
func (i *inputInfo) needsSent() bool {
	i.sentOnce.Do(func() { i.wantSent = i.plan.hasRules(map[*typePlan]bool{}) || i.items.hasRules(map[*typePlan]bool{}) })
	return i.wantSent
}

// prepareInput analyses the input type of a route. It panics at startup for
// tag combinations that cannot work, which beats a silent bug at runtime:
//
//   - a non-pointer scalar or struct with `required` cannot tell "not sent"
//     from "sent as zero": use a pointer;
//   - `required` together with `omitempty` contradict each other;
//   - unknown or misapplied `validate` rules (see supportedRules).
//
// A json-tagged field on a bodyless method (GET/DELETE) is never bound, so a
// warning is logged.
func prepareInput(t reflect.Type, method, path string, logger *slog.Logger) *inputInfo {
	checkJSONNames(t, map[reflect.Type]bool{})
	info := &inputInfo{typ: t, plan: planFor(t), growth: growthOf(t)}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		info.items = planForItems(t)
		return info
	}
	wild := wildcards(path)
	sources := map[string]string{} // the field each parameter fills
	once := func(src, name string, f flatField) {
		key := src + " " + name
		if src == "header" {
			key = strings.ToLower(key)
		}
		if first, taken := sources[key]; taken {
			panic(fmt.Sprintf("aemeath: %s %s: fields %s and %s of %s are both filled from the %s value %q; keep one of them", method, path, first, f.Name, t.Name(), src, name))
		}
		sources[key] = f.Name
	}
	for _, ff := range flatFields(t) {
		checkFormTags(t, ff.StructField)
		if src, name := paramSource(ff.StructField); src != "" {
			if !paramFillable(ff.Type, src == "query") {
				panic(fmt.Sprintf("aemeath: %s %s: field %s.%s is a %s, which a %s parameter cannot fill; use a string, number or bool, a type with UnmarshalText (time.Time), or a pointer to one (and a slice of them for a query parameter)", method, path, t.Name(), ff.Name, ff.Type, src))
			}
			if src == "path" && !wild[name] {
				panic(fmt.Sprintf("aemeath: %s %s: field %s.%s has `path:%q` but the route has no {%s}, so it would always be empty", method, path, t.Name(), ff.Name, name, name))
			}
			once(src, name, ff)
			info.params = append(info.params, ff)
		} else if formName(ff.StructField) != "" {
			if !bodyMethod(method) {
				panic(fmt.Sprintf("aemeath: %s %s: field %s.%s has a `form` tag but %s requests have no body", method, path, t.Name(), ff.Name, method))
			}
			once("form", formName(ff.StructField), ff)
			info.forms = append(info.forms, ff)
		} else if !bodyMethod(method) && hasJSONName(ff.StructField) {
			logger.Warn(fmt.Sprintf("aemeath: %s %s: field %s.%s has a json tag but %s requests have no body, so it is never bound; use `query:\"...\"` or `path:\"...\"`",
				method, path, t.Name(), ff.Name, method))
		}
	}
	if len(info.forms) > 0 {
		checkNoJSON(t, method, path, logger)
	}
	return info
}

// checkNoJSON looks for JSON fields in an input that is read from a form: a
// request has one body, so they stay empty. A required one would refuse every
// request, so it panics; for the others a warning is logged.
func checkNoJSON(t reflect.Type, method, path string, logger *slog.Logger) {
	for _, ff := range flatFields(t) {
		if src, _ := paramSource(ff.StructField); src != "" || formName(ff.StructField) != "" || jsonSkipped(ff.StructField) {
			continue
		}
		if inputRequired(ff.StructField) {
			panic(fmt.Sprintf("aemeath: %s %s: field %s.%s is required but never filled, so every request would be refused: the input has `form` fields, and a form has no JSON body; give the field a `form` tag", method, path, t.Name(), ff.Name))
		}
		if hasJSONName(ff.StructField) {
			logger.Warn(fmt.Sprintf("aemeath: %s %s: field %s.%s has a json tag but the input is read from a form, so it is never bound; use `form:\"...\"`", method, path, t.Name(), ff.Name))
		}
	}
}

// wildcards returns the names of the wildcards in a route pattern:
// "id" and "rest" for "/users/{id}/files/{rest...}".
func wildcards(pattern string) map[string]bool {
	names := map[string]bool{}
	for {
		i := strings.IndexByte(pattern, '{')
		if i < 0 {
			return names
		}
		j := strings.IndexByte(pattern[i:], '}')
		if j < 0 {
			return names
		}
		names[strings.TrimSuffix(pattern[i+1:i+j], "...")] = true // {$} adds "$", which no field can name
		pattern = pattern[i+j+1:]
	}
}

// typedHandler adapts a typed handler to a HandlerFunc: it binds and
// validates the input, calls fn, and serializes the output as JSON.
// An output of type Handled means fn wrote the response itself.
func typedHandler[In, Out any](cfg routeConfig, info *inputInfo, fn func(*Ctx, In) (Out, error)) HandlerFunc {
	handled := reflect.TypeFor[Out]() == reflect.TypeFor[Handled]()
	isInterface := reflect.TypeFor[Out]().Kind() == reflect.Interface
	return func(c *Ctx) error {
		if cfg.secure && !c.authed {
			return Unauthorized("authentication required")
		}
		var in In
		defer c.runCleanups()
		if err := bind(c, &in, info); err != nil {
			return err
		}
		out, err := fn(c, in)
		if err != nil {
			return err
		}
		if handled {
			return nil
		}
		if isInterface {
			return c.JSON(cfg.status, out)
		}
		// By address: encoding/json calls a MarshalText or MarshalJSON of a
		// pointer only on a value it can point to, and the generators say that
		// such a type travels as text.
		return c.JSON(cfg.status, &out)
	}
}

// Router is where routes are registered: an *App or a *Group. Route, GET,
// POST, PUT, PATCH, DELETE and Register accept either, so a group's routes
// use the same functions as the app's:
//
//	api := app.Group("/api", auth)
//	aemeath.GET(api, "/users/{id}", getUser)
//
// Only *App and *Group implement it.
type Router interface {
	// Handle registers a plain route (no automatic JSON binding).
	Handle(method, path string, h HandlerFunc, opts ...RouteOption)
	// target returns the app, the full path of a route and the options it
	// gets (a group's prefix and options included).
	target(path string, opts []RouteOption) (a *App, full string, merged []RouteOption)
}

func (a *App) target(path string, opts []RouteOption) (*App, string, []RouteOption) {
	return a, path, opts
}

func (g *Group) target(path string, opts []RouteOption) (*App, string, []RouteOption) {
	return g.app, g.fullPath(path), append(append([]RouteOption(nil), g.opts...), opts...)
}

// Route registers a type-safe handler on an App or a Group. The input (In)
// is bound and validated automatically and the output (Out) is serialized as
// JSON. Inside a Group the path is relative to the group's prefix, and the
// group's middlewares and options apply.
func Route[In, Out any](r Router, method, path string, fn func(*Ctx, In) (Out, error), opts ...RouteOption) Endpoint[In, Out] {
	a, full, merged := r.target(path, opts)
	cfg := newRouteConfig(merged)
	if cfg.status < 200 || cfg.status > 599 {
		panic(fmt.Sprintf("aemeath: %s %s: Status(%d) is not a status a successful response can have; use 200 to 599", method, full, cfg.status))
	}
	info := prepareInput(reflect.TypeFor[In](), method, full, a.Logger())
	checkJSONNames(reflect.TypeFor[Out](), map[reflect.Type]bool{})
	checkMapValues(reflect.TypeFor[Out](), true, map[reflect.Type]bool{})
	a.specs = append(a.specs, routeSpec{
		method: method, path: full,
		in: reflect.TypeFor[In](), out: reflect.TypeFor[Out](),
		cfg: cfg,
	})
	r.Handle(method, path, typedHandler(cfg, info, fn))
	return Endpoint[In, Out]{Method: method, Path: full}
}

// GET registers a type-safe HTTP GET route.
func GET[In, Out any](r Router, path string, fn func(*Ctx, In) (Out, error), o ...RouteOption) Endpoint[In, Out] {
	return Route(r, "GET", path, fn, o...)
}

// POST registers a type-safe HTTP POST route.
func POST[In, Out any](r Router, path string, fn func(*Ctx, In) (Out, error), o ...RouteOption) Endpoint[In, Out] {
	return Route(r, "POST", path, fn, o...)
}

// PUT registers a type-safe HTTP PUT route.
func PUT[In, Out any](r Router, path string, fn func(*Ctx, In) (Out, error), o ...RouteOption) Endpoint[In, Out] {
	return Route(r, "PUT", path, fn, o...)
}

// PATCH registers a type-safe HTTP PATCH route.
func PATCH[In, Out any](r Router, path string, fn func(*Ctx, In) (Out, error), o ...RouteOption) Endpoint[In, Out] {
	return Route(r, "PATCH", path, fn, o...)
}

// DELETE registers a type-safe HTTP DELETE route.
func DELETE[In, Out any](r Router, path string, fn func(*Ctx, In) (Out, error), o ...RouteOption) Endpoint[In, Out] {
	return Route(r, "DELETE", path, fn, o...)
}

// bodyMethod reports whether the HTTP method carries a request body.
func bodyMethod(m string) bool { return m == "POST" || m == "PUT" || m == "PATCH" }

// paramSources lists the struct tags that bind a field from the request line
// or headers instead of the JSON body.
var paramSources = []string{"path", "query", "header", "cookie"}

// paramSource returns ("path"|"query"|"header"|"cookie", name) if the field has such a tag.
func paramSource(f reflect.StructField) (string, string) {
	for _, src := range paramSources {
		if n := f.Tag.Get(src); n != "" {
			return src, n
		}
	}
	return "", ""
}

// jsonName returns the field name from the json tag, or the Go field name if absent.
func jsonName(f reflect.StructField) string {
	if name := jsonTagName(f); name != "" {
		return name
	}
	return f.Name
}

// jsonTagName is the name the json tag gives the field, as encoding/json reads
// it: "" when there is none or encoding/json ignores it and uses the Go field
// name. Which names it accepts depends on the Go version (tagJSONName).
// `json:"-,"` names the field "-"; only `json:"-"` leaves it out (see
// jsonSkipped).
func jsonTagName(f reflect.StructField) string {
	tag := f.Tag.Get("json")
	if tag == "-" {
		return ""
	}
	return tagJSONName(tag)
}

// hasJSONName reports whether the json tag gives the field a name. An
// embedded struct without one is flattened into its parent.
func hasJSONName(f reflect.StructField) bool { return jsonTagName(f) != "" }

// jsonSkipped reports whether encoding/json leaves the field out: `json:"-"`
// on the field, or on an embedded struct it was promoted from.
func jsonSkipped(f reflect.StructField) bool {
	return f.Tag.Get("json") == "-" || f.Tag.Get("aemeath_json") == "skip"
}

// hasRequired reports whether the field has the `validate:"required"` tag.
func hasRequired(f reflect.StructField) bool {
	for _, p := range splitRules(f.Tag.Get("validate")) {
		if p == "required" {
			return true
		}
	}
	return false
}

// fieldDisplayName is the name shown to clients in validation errors:
// the parameter name for path/query/header/cookie fields, the JSON name otherwise.
func fieldDisplayName(f reflect.StructField) string {
	if _, name := paramSource(f); name != "" {
		return name
	}
	if name := formName(f); name != "" {
		return name
	}
	return jsonName(f)
}

// isJSONContentType reports whether the Content-Type header denotes JSON.
func isJSONContentType(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	return mt == "application/json" || strings.HasSuffix(mt, "+json")
}

// bind fills the struct from the JSON body and from the path, query, header
// and cookie tags, then validates it.
func bind(c *Ctx, in any, info *inputInfo) (err error) {
	if info.hasForm() {
		return bindWithForm(c, in, info)
	}
	c.body.info = info
	var body []byte // the JSON body as sent, to tell "" from a missing key
	if bodyMethod(c.R.Method) && c.R.Body != nil {
		limit := c.app.bodyBytes()
		most := limit
		if most < math.MaxInt64 {
			most++ // to see that there is more than the limit
		}
		read, err := io.ReadAll(io.LimitReader(c.R.Body, most))
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return PayloadTooLarge(fmt.Sprintf("request body exceeds the limit of %d bytes", mbe.Limit))
			}
			return BadRequest("failed to read request body")
		}
		if int64(len(read)) > limit {
			return PayloadTooLarge(fmt.Sprintf("request body exceeds the limit of %d bytes", limit))
		}
		body = read
		c.body.raw = read
		if len(body) > 0 {
			// A missing Content-Type is refused too: a page of another site can
			// send one with the visitor's cookies and no CORS preflight (fetch
			// with a Blob that has no type), while application/json needs one.
			if !isJSONContentType(c.R.Header.Get("Content-Type")) {
				return UnsupportedMediaType("Content-Type must be application/json")
			}
			grows := info.growth
			if info.needsSent() { // may be decoded into an any as well
				grows = growth{max(grows.element, anySize), max(grows.field, anySize)}
			}
			if size := decodedSize(body, grows); size > 0 {
				giveBack, err := heavyBodies.take(c.Context(), size)
				if err != nil {
					return err
				}
				defer giveBack() // after the validation: it decodes the body once more
			}
			if err := json.Unmarshal(body, in); err != nil {
				return BadRequest("invalid JSON body")
			}
			// JSON can only carry a NUL as \u0000 (invalid UTF-8 is already
			// replaced by U+FFFD), so the decoded value is searched only
			// when the body has that escape.
			if bytes.Contains(body, []byte(`\u0000`)) && hasNUL(reflect.ValueOf(in)) {
				return BadRequest("invalid JSON body: " + badTextMsg)
			}
		}
	}

	v := reflect.ValueOf(in).Elem()
	for v.Kind() == reflect.Pointer { // null, or no body
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		v = v.Elem()
	}
	validate := func(sent any, errs *[]FieldError, needSent *bool) {
		info.items.validateNested(v, nil, sent, errs, c.app.validationErrors(), needSent)
	}
	if v.Kind() == reflect.Struct {
		zeros, err := bindParams(c, v, info)
		if err != nil {
			return err
		}
		validate = func(sent any, errs *[]FieldError, needSent *bool) {
			info.plan.validate(v, nil, sent, zeros, errs, c.app.validationErrors(), needSent)
		}
	} else if info.items == nil {
		return nil
	}
	var errs []FieldError
	var needSent bool
	var ask *bool // nil unless there is a body to decode a second time
	if len(body) > 0 && info.needsSent() {
		ask = &needSent
	}
	validate(nil, &errs, ask)
	if needSent {
		// A rule depends on whether a key was sent: decode the body once more
		// and validate again, now knowing the keys.
		errs = nil
		validate(decodeSent(body), &errs, nil)
	}
	if errs = capErrors(errs, c.app.validationErrors()); len(errs) > 0 {
		return ValidationError(errs...)
	}
	return nil
}

// decodeSent decodes the body a second time, generically, so validation can
// see which keys were sent. It costs about as much as the first decode, so it
// runs only when a rule's outcome actually depends on it (see typePlan.validate).
// The body is valid JSON: it decoded once already.
func decodeSent(body []byte) any {
	var sent any
	_ = json.Unmarshal(body, &sent)
	return sent
}

// bindParams binds path, query, header and cookie values into the struct.
// Query parameters may also be slices (repeated keys: ?tag=a&tag=b).
//
// zeros are the fields that were sent with a value that Go cannot tell from
// "not sent", such as ?page=0 (see typePlan.validate).
func bindParams(c *Ctx, v reflect.Value, info *inputInfo) (zeros [][]int, err error) {
	for _, pf := range info.params {
		src, name := paramSource(pf.StructField)
		fv, _ := fieldByPath(v, pf.Path, true)
		fv.SetZero() // a client can never set these through the JSON body

		if src == "query" && fv.Kind() == reflect.Slice && isRepeated(fv.Type(), len(c.R.URL.Query()[name])) {
			vals := c.R.URL.Query()[name]
			if len(vals) == 0 {
				continue
			}
			sl := reflect.MakeSlice(fv.Type(), len(vals), len(vals))
			for j, raw := range vals {
				if badText(raw) {
					return nil, BadRequest(fmt.Sprintf("invalid value for %s parameter '%s': %s", src, name, badTextMsg))
				}
				if err := setField(sl.Index(j), raw); err != nil {
					return nil, BadRequest(fmt.Sprintf("invalid value for %s parameter '%s'", src, name))
				}
			}
			fv.Set(sl)
			continue
		}

		var raw string
		switch src {
		case "path":
			raw = c.R.PathValue(name)
		case "query":
			raw = c.R.URL.Query().Get(name)
		case "header":
			raw = c.R.Header.Get(name)
		case "cookie":
			if ck, err := c.R.Cookie(name); err == nil {
				raw = ck.Value
			}
		}
		if raw == "" {
			continue
		}
		if badText(raw) {
			return nil, BadRequest(fmt.Sprintf("invalid value for %s parameter '%s': %s", src, name, badTextMsg))
		}
		if err := setField(fv, raw); err != nil {
			return nil, BadRequest(fmt.Sprintf("invalid value for %s parameter '%s'", src, name))
		}
		if isAbsent(fv) {
			zeros = append(zeros, pf.Path)
		}
	}
	return zeros, nil
}

var textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()

// isRepeated reports whether n values fill a t one by one (?tag=a&tag=b). A list
// that reads itself from text (?ids=1,2 with UnmarshalText) does so when there
// is one.
func isRepeated(t reflect.Type, n int) bool {
	return t.Kind() == reflect.Slice && (n > 1 || !readsText(t))
}

// paramFillable reports whether setField can fill a field of type t from one
// text value; a query parameter may also be a slice of such values (?tag=a&tag=b).
func paramFillable(t reflect.Type, query bool) bool {
	if query && t.Kind() == reflect.Slice && !isBytes(t) && !readsText(t) {
		return paramFillable(t.Elem(), false) // query=false: a slice of slices is refused
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if readsText(t) {
		return true
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

// badTextMsg explains why badText refuses a value.
const badTextMsg = "it contains a NUL character or invalid UTF-8"

// badText reports whether s holds a NUL character or invalid UTF-8. Neither
// is meaningful text, and databases refuse both (PostgreSQL: "invalid byte
// sequence"), which made such a request a 500 instead of a 400.
func badText(s string) bool {
	return strings.IndexByte(s, 0) >= 0 || !utf8.ValidString(s)
}

// hasNUL reports whether a decoded JSON value holds a string, or a map key,
// with a NUL character. A []byte is not text (base64 may carry any byte):
// its elements are numbers, which hasNUL does not look at.
func hasNUL(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.String:
		return strings.IndexByte(v.String(), 0) >= 0
	case reflect.Pointer, reflect.Interface:
		return hasNUL(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			if hasNUL(v.Field(i)) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if hasNUL(v.Index(i)) {
				return true
			}
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			if hasNUL(it.Key()) || hasNUL(it.Value()) {
				return true
			}
		}
	}
	return false
}

// setField converts a string from the request into the field's type.
// Types implementing encoding.TextUnmarshaler (time.Time, UUID types, ...) are supported.
func setField(fv reflect.Value, raw string) error {
	if fv.Kind() == reflect.Pointer {
		fv.Set(reflect.New(fv.Type().Elem()))
		return setField(fv.Elem(), raw)
	}
	if fv.Addr().Type().Implements(textUnmarshalerType) {
		return fv.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(raw))
	}
	switch fv.Kind() {
	case reflect.String:
		fv.SetString(raw)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(raw, 10, fv.Type().Bits())
		if err != nil {
			return err
		}
		fv.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(raw, 10, fv.Type().Bits())
		if err != nil {
			return err
		}
		fv.SetUint(n)
	case reflect.Float32, reflect.Float64:
		// ParseFloat reads Go source syntax: digit separators ("1_000") and
		// hexadecimal floats ("0x1p4"). Ints and JSON bodies refuse both, and
		// no client sends them, so a parameter is a plain decimal number.
		if strings.ContainsAny(raw, "_xX") {
			return errors.New("not a decimal number")
		}
		n, err := strconv.ParseFloat(raw, fv.Type().Bits())
		if err != nil {
			return err
		}
		// "NaN" and "Inf" parse, but no JSON client can send them, NaN slips
		// through every numeric rule (it compares false with everything) and
		// neither can be written back as JSON.
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return errors.New("not a finite number")
		}
		fv.SetFloat(n)
	case reflect.Bool:
		b, err := parseBool(raw)
		if err != nil {
			return err
		}
		fv.SetBool(b)
	default: // several values for a list that only reads itself from one text
		return fmt.Errorf("type %s is not supported", fv.Kind())
	}
	return nil
}

// Register registers a handler for an existing Endpoint definition on an App
// or a Group. Useful for sharing one contract between server and client.
// Inside a Group, e.Path is relative to the group's prefix.
func Register[In, Out any](r Router, e Endpoint[In, Out], fn func(*Ctx, In) (Out, error), opts ...RouteOption) Endpoint[In, Out] {
	return Route(r, e.Method, e.Path, fn, opts...)
}

// parseBool reads a bool parameter: what strconv.ParseBool accepts, plus "on"
// and "off" in any case. An HTML checkbox without a value attribute submits
// "on" when ticked (and nothing when not).
func parseBool(raw string) (bool, error) {
	switch {
	case strings.EqualFold(raw, "on"):
		return true, nil
	case strings.EqualFold(raw, "off"):
		return false, nil
	}
	return strconv.ParseBool(raw)
}
