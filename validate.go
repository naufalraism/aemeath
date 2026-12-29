package aemeath

import (
	"encoding"
	"fmt"
	"math"
	"math/big"
	"mime/multipart"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// FieldError describes one validation failure.
type FieldError struct {
	Field string `json:"field"`
	Rule  string `json:"rule"`
	// Param is the rule's value as written in the tag: "50" for max=50,
	// "a b c" for oneof=a b c, "1MB" for maxsize:"1MB". It is empty, and
	// left out of the JSON, for a rule without one (required, email, ...).
	// A frontend uses it to write its own message in its own language.
	Param   string `json:"param,omitempty"`
	Message string `json:"message"`
}

// ValidationError returns a 422 error carrying per-field details. Handlers can
// return it for checks only they can make (for example "email already taken").
func ValidationError(errs ...FieldError) *HTTPError {
	return &HTTPError{Code: 422, Message: "validation failed", Errors: errs}
}

// Supported `validate` rules (comma separated, for example `validate:"required,min=3,max=50"`):
//
//	required       the value must be present and non-empty
//	min=N, max=N   string: characters; slice/map: items; number: value
//	len=N          string: characters; slice/map: items (exactly N)
//	gt, gte, lt, lte=N   number comparisons
//	oneof=a b c    one of the space separated values (string or number)
//	email, url, uuid     string formats (url must be absolute http/https)
//	date           a day that exists, as YYYY-MM-DD (2026-02-30 does not)
//	pattern=REGEX  string must match the regular expression (no commas)
//
// Rules other than `required` only run when a value was provided, so an
// optional field can still be constrained. Use a pointer to make "sent as zero"
// distinguishable from "not sent".
const supportedRules = "required, min, max, len, gt, gte, lt, lte, oneof, email, url, uuid, date, pattern"

type rule struct {
	name string
	num  float64
	arg  string
	set  []string
	nums []float64
	re   *regexp.Regexp

	// exact holds a numeric bound float64 cannot hold exactly (beyond
	// 2^53), and exactSet the oneof values that need it, so integers are
	// compared exactly (see checkInteger).
	exact    *big.Rat
	exactSet []*big.Rat
}

// float64 holds every integer up to 2^53 exactly.
const exactFloatLimit = 1 << 53

// exactRat returns s as an exact number when float64 would round it, else nil.
func exactRat(s string, f float64) *big.Rat {
	if math.Abs(f) < exactFloatLimit {
		return nil
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil
	}
	return r
}

type fieldPlan struct {
	field    reflect.StructField
	path     []int
	name     string
	jsonKey  string // key in a JSON body; "" for path, query, header, cookie and form fields
	required bool
	rules    []rule
	nested   *typePlan
}

type typePlan struct {
	fields []*fieldPlan
}

// planKey tells the input struct of a route, whose path, query, header, cookie
// and form tags count, from the same type inside a body, where they do not.
type planKey struct {
	t      reflect.Type
	nested bool
}

var (
	planMu sync.Mutex
	plans  = map[planKey]*typePlan{}
)

// planFor builds (once) the validation plan of a struct type. It panics at
// startup for invalid rules, so a typo never becomes a silent runtime bug.
func planFor(t reflect.Type) *typePlan {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return &typePlan{}
	}
	planMu.Lock()
	defer planMu.Unlock()
	return buildPlan(planKey{t, false})
}

// planForItems is planFor for the structs in a list or a map, or nil when it
// holds none.
func planForItems(t reflect.Type) *typePlan {
	nt := nestedStruct(t)
	if nt == nil {
		return nil
	}
	planMu.Lock()
	defer planMu.Unlock()
	return buildPlan(planKey{nt, true})
}

func buildPlan(key planKey) *typePlan {
	t := key.t
	if p, ok := plans[key]; ok {
		return p
	}
	p := &typePlan{}
	plans[key] = p // registered before the fields so recursive types terminate
	defer func() {
		// An invalid tag panics below. Forget the half-built plan, so a
		// recovered panic cannot leave a type that is silently not validated.
		if r := recover(); r != nil {
			delete(plans, key)
			panic(r)
		}
	}()
	if t == timeType {
		return p
	}
	for _, ff := range flatFields(t) {
		f := ff.StructField
		checkTagSyntax(t, f)
		if name := hiddenPointer(t, ff.Path); name != "" {
			panic(fmt.Sprintf("aemeath: %s embeds *%s, a pointer to an unexported struct, which Go does not let any package fill; embed %s without the pointer, or export it", t, name, name))
		}
		if key.nested {
			f.Tag = dropSourceTags(f.Tag)
		}
		fp := &fieldPlan{field: f, path: ff.Path, name: fieldDisplayName(f)}
		if _, param := paramSource(f); param == "" && formName(f) == "" && !jsonSkipped(f) {
			fp.jsonKey = jsonName(f)
		}
		fp.required, fp.rules = parseRules(t, f)
		if fp.required && hasOmitEmpty(f) {
			panic(fmt.Sprintf("aemeath: field %s.%s has both `required` and `omitempty`, which contradict each other", t.Name(), f.Name))
		}
		if fp.required && requiredNeedsPointer(f.Type) {
			panic(fmt.Sprintf(
				"aemeath: field %s.%s of type %s has `required` but cannot tell a missing value from a zero value; use a pointer (*%s) or remove `required`",
				t.Name(), f.Name, f.Type, f.Type))
		}
		if _, param := paramSource(f); jsonSkipped(f) && param == "" && formName(f) == "" {
			// Nothing in a request fills this field, so nothing inside is checked.
			if fp.required {
				panic(fmt.Sprintf("aemeath: field %s.%s is required but never filled (`json:\"-\"`), so every request would be refused; remove `required`, or use a type without this field as the input", t.Name(), f.Name))
			}
		} else if nt := nestedStruct(f.Type); nt != nil {
			fp.nested = buildPlan(planKey{nt, true})
		}
		p.fields = append(p.fields, fp)
	}
	return p
}

// hiddenPointer returns the name of the first embedded pointer to an unexported
// struct on the way to the field at path, or "". reflect cannot set such a
// pointer: encoding/json refuses the body, and binding a parameter panics.
func hiddenPointer(t reflect.Type, path []int) string {
	for _, i := range path[:len(path)-1] {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		f := t.Field(i)
		if f.Type.Kind() == reflect.Pointer && !f.IsExported() {
			return f.Name
		}
		t = f.Type
	}
	return ""
}

// nestedStruct returns the struct type reached through pointers, slices,
// arrays and maps, or nil. Types that serialize as text (time.Time, UUIDs)
// are leaves.
func nestedStruct(t reflect.Type) reflect.Type {
	if endless(t) {
		return nil
	}
	for {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			t = t.Elem()
			continue
		case reflect.Struct:
			if isTextType(t) || t == reflect.TypeFor[multipart.FileHeader]() {
				return nil
			}
			return t
		}
		return nil
	}
}

type kindClass int

const (
	kindOther kindClass = iota
	kindString
	kindNumber
	kindList
)

func classOf(t reflect.Type) kindClass {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return kindString
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return kindNumber
	case reflect.Slice, reflect.Array, reflect.Map:
		return kindList
	}
	return kindOther
}

// wireClass is classOf for what travels in JSON, which decides the rules the
// generators can write: none for a type with its own JSON (json.RawMessage),
// nor for one that is not a string in Go but travels as text (an enum with
// MarshalText). The server checks those rules on the Go value.
func wireClass(t reflect.Type) kindClass {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	class := classOf(t)
	if isCustomJSON(t) || t == jsonNumberType || (class != kindString && isTextType(t)) {
		return kindOther
	}
	return class
}

// emptyIsMissing says how "required" shows in a schema, besides the field
// being there: the server reads an empty string, list or map as missing.
// (Behind a pointer, only null is missing: "" is a value.) It is the kind of
// what travels, or reflect.Invalid when there is nothing to check.
//
// Outside JSON an empty text is not sent at all, so there a pointer changes
// nothing.
func emptyIsMissing(f reflect.StructField) reflect.Kind {
	t := f.Type
	if src, _ := paramSource(f); src != "" || formName(f) != "" {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
	}
	switch {
	case isCustomJSON(t), t == jsonNumberType:
		return reflect.Invalid
	case t.Kind() != reflect.String && t.Kind() != reflect.Slice && t.Kind() != reflect.Map:
		return reflect.Invalid
	case isTextType(t), isBytes(t):
		return reflect.String // net.IP, []byte: a list in Go, text in JSON
	}
	return t.Kind()
}

// parseRules parses the `validate` tag of a field. A rule that makes no sense
// for the field's type panics (startup), it is never ignored silently.
// splitRules splits a `validate` tag into its rules at the commas. A regular
// expression may contain commas itself ({1,3}), so pattern= takes everything
// up to the end of the tag and must be the last rule.
func splitRules(tag string) []string {
	var parts []string
	for tag != "" {
		if rest := strings.TrimLeft(tag, " "); strings.HasPrefix(rest, "pattern=") {
			parts = append(parts, rest)
			break
		}
		part, rest, _ := strings.Cut(tag, ",")
		tag = rest
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

// ruleAfterComma finds a rule written after the pattern, as tags written
// before pattern took the rest of the tag did ("pattern=^a$,max=5").
var ruleAfterComma = regexp.MustCompile(`,\s*(required|omitempty|email|url|uuid|date|(min|max|len|gt|gte|lt|lte|oneof)=[^,]*)\s*$`)

func parseRules(owner reflect.Type, f reflect.StructField) (required bool, rules []rule) {
	tag := f.Tag.Get("validate")
	if tag == "" || tag == "-" {
		return false, nil
	}
	class := classOf(f.Type)
	for _, part := range splitRules(tag) {
		name, arg, hasArg := strings.Cut(part, "=")
		fail := func(msg string) {
			panic(fmt.Sprintf("aemeath: field %s.%s: validate:%q: %s", owner.Name(), f.Name, part, msg))
		}
		needArg := func() {
			if !hasArg || arg == "" {
				fail("the rule needs a value, for example " + name + "=3")
			}
		}
		noArg := func() {
			if hasArg {
				fail("the rule does not take a value")
			}
		}
		onlyFor := func(ok bool, what string) {
			if !ok {
				fail("is only supported on " + what + ", not on " + f.Type.String())
			}
		}
		r := rule{name: name, arg: arg}

		switch name {
		case "required":
			noArg()
			required = true
			continue
		case "min", "max", "len":
			needArg()
			onlyFor(class != kindOther, "strings, numbers, slices and maps")
			n, err := strconv.ParseFloat(arg, 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				fail("the value must be a number")
			}
			if name == "len" {
				onlyFor(class == kindString || class == kindList, "strings, slices and maps")
			}
			if class != kindNumber && (n < 0 || n != math.Trunc(n)) {
				fail("the value must be a non-negative integer")
			}
			r.num = n
			r.exact = exactRat(arg, n)
		case "gt", "gte", "lt", "lte":
			needArg()
			onlyFor(class == kindNumber, "numbers")
			n, err := strconv.ParseFloat(arg, 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				fail("the value must be a number")
			}
			r.num = n
			r.exact = exactRat(arg, n)
		case "oneof":
			needArg()
			onlyFor(class == kindString || class == kindNumber, "strings and numbers")
			r.set = strings.Fields(arg)
			if len(r.set) == 0 {
				fail("the rule needs at least one value")
			}
			if class == kindNumber {
				for _, s := range r.set {
					n, err := strconv.ParseFloat(s, 64)
					if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
						fail("every value must be a finite number, got " + strconv.Quote(s))
					}
					r.nums = append(r.nums, n)
					r.exactSet = append(r.exactSet, exactRat(s, n))
				}
			}
		case "email", "url", "uuid", "date":
			noArg()
			onlyFor(class == kindString, "strings")
		case "pattern":
			needArg()
			onlyFor(class == kindString, "strings")
			if m := ruleAfterComma.FindString(arg); m != "" {
				fail("pattern takes the rest of the tag, so it must be the last rule; move " + strings.TrimLeft(m, ", ") + " before it")
			}
			re, err := regexp.Compile(arg)
			if err != nil {
				fail("invalid regular expression: " + err.Error())
			}
			r.re = re
		default:
			fail("unknown rule; supported rules: " + supportedRules)
		}
		rules = append(rules, r)
	}
	why := unsatisfiable(rules, class)
	if why == "" && hasRule(rules, "oneof") && len(oneofAllowed(f.Type, rules)) == 0 {
		why = "every oneof value breaks another rule"
	}
	if why != "" {
		panic(fmt.Sprintf("aemeath: field %s.%s: validate:%q: no value can pass these rules (%s)", owner.Name(), f.Name, tag, why))
	}
	return required, rules
}

// oneofAllowed returns the indexes of the oneof values that also pass the
// other rules of a field of type t: the values the server can accept. The
// generators list only those (oneof=a bbbbbb,max=5 allows "a"), and a field
// with none is refused at registration.
func oneofAllowed(t reflect.Type, rules []rule) []int {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var one rule
	for _, r := range rules {
		if r.name == "oneof" {
			one = r
		}
	}
	var allowed []int
values:
	for i, s := range one.set {
		v := reflect.New(t).Elem()
		if one.nums != nil {
			s = numText(one.nums[i], one.exactSet[i]) // "1e3" as 1000, which an int reads
		}
		if setField(v, s) != nil {
			continue // 2.5 for an int: never sent
		}
		for _, r := range rules {
			if r.name != "oneof" && r.check(v) != "" {
				continue values
			}
		}
		allowed = append(allowed, i)
	}
	return allowed
}

// unsatisfiable explains why no value can pass rules together (min above
// max, gt=5 with lt=5, oneof values all outside the bounds), or returns "".
// For numbers min and max mean gte and lte; for strings, slices and maps they
// bound the length, as len does.
func unsatisfiable(rules []rule, class kindClass) string {
	lo, hi := math.Inf(-1), math.Inf(1)
	loOpen, hiOpen := false, false
	var oneof *rule
	for i, r := range rules {
		if r.needsExact() {
			return "" // beyond 2^53 two different bounds look equal here
		}
		switch r.name {
		case "min", "gte":
			if r.num > lo { // equal: gt, if it was that, is the stricter one
				lo, loOpen = r.num, false
			}
		case "gt":
			if r.num >= lo {
				lo, loOpen = r.num, true
			}
		case "max", "lte":
			if r.num < hi {
				hi, hiOpen = r.num, false
			}
		case "lt":
			if r.num <= hi {
				hi, hiOpen = r.num, true
			}
		case "len":
			if r.num > lo {
				lo, loOpen = r.num, false
			}
			if r.num < hi {
				hi, hiOpen = r.num, false
			}
		case "oneof":
			oneof = &rules[i]
		}
	}
	inside := func(x float64) bool {
		return (x > lo || (x == lo && !loOpen)) && (x < hi || (x == hi && !hiOpen))
	}
	if lo > hi || (lo == hi && (loOpen || hiOpen)) {
		return "the lower bound is not below the upper one"
	}
	if oneof != nil {
		for i, o := range oneof.set {
			x := float64(utf8.RuneCountInString(o))
			if class == kindNumber {
				x = oneof.nums[i]
			}
			if inside(x) {
				return ""
			}
		}
		return "every oneof value breaks another rule"
	}
	return ""
}

// isAbsent decides whether a field counts as "not sent", based on its type.
func isAbsent(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		return v.IsNil()
	case reflect.String:
		return v.Len() == 0
	case reflect.Slice, reflect.Map:
		return v.IsNil() || v.Len() == 0
	}
	return v.IsZero()
}

func deref(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// numText is a rule's number written as a plain decimal for the generated
// code and documents: exact when the rule kept the exact value (a large
// integer), whatever spelling the tag used ("007", "+5", "1e3").
func numText(f float64, exact *big.Rat) string {
	switch {
	case exact == nil:
		return num(f)
	case exact.IsInt():
		return exact.Num().String()
	default: // a fraction from the tag, written with up to 30 decimal places
		return strings.TrimRight(exact.FloatString(30), "0")
	}
}

// check returns an error message, or "" when the value satisfies the rule.
func (r rule) check(v reflect.Value) string {
	switch v.Kind() {
	case reflect.String:
		s := v.String()
		n := float64(utf8.RuneCountInString(s))
		switch r.name {
		case "min":
			if n < r.num {
				return "must be at least " + num(r.num) + " characters"
			}
		case "max":
			if n > r.num {
				return "must be at most " + num(r.num) + " characters"
			}
		case "len":
			if n != r.num {
				return "must be exactly " + num(r.num) + " characters"
			}
		case "oneof":
			for _, o := range r.set {
				if s == o {
					return ""
				}
			}
			return "must be one of: " + strings.Join(r.set, ", ")
		case "email":
			if !validEmail(s) {
				return "must be a valid email address"
			}
		case "url":
			if !validURL(s) {
				return "must be a valid http(s) URL"
			}
		case "uuid":
			if !validUUID(s) {
				return "must be a valid UUID"
			}
		case "date":
			if !validDate(s) {
				return "must be a date that exists, as YYYY-MM-DD"
			}
		case "pattern":
			if !r.re.MatchString(s) {
				return "has an invalid format"
			}
		}
	case reflect.Slice, reflect.Array, reflect.Map:
		n := float64(v.Len())
		switch r.name {
		case "min":
			if n < r.num {
				return "must contain at least " + num(r.num) + " items"
			}
		case "max":
			if n > r.num {
				return "must contain at most " + num(r.num) + " items"
			}
		case "len":
			if n != r.num {
				return "must contain exactly " + num(r.num) + " items"
			}
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		x := v.Int()
		if x <= -exactFloatLimit || x >= exactFloatLimit || r.needsExact() {
			return r.checkInteger(new(big.Rat).SetInt64(x))
		}
		return r.checkNumber(float64(x))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		x := v.Uint()
		if x >= exactFloatLimit || r.needsExact() {
			return r.checkInteger(new(big.Rat).SetUint64(x))
		}
		return r.checkNumber(float64(x))
	case reflect.Float32:
		// The number as it is written: 0.1 is 0.10000000149... here, which is
		// more than max=0.1 and none of oneof=0.1 0.2.
		x, err := strconv.ParseFloat(strconv.FormatFloat(v.Float(), 'g', -1, 32), 64)
		if err != nil {
			x = v.Float()
		}
		return r.checkNumber(x)
	case reflect.Float64:
		return r.checkNumber(v.Float())
	}
	return ""
}

// isTooLong reports whether v is a text of more than 4 KiB that max or len
// refuses. Shorter ones get every error at once.
func isTooLong(v reflect.Value, rules []rule) bool {
	if v.Kind() != reflect.String || v.Len() <= 4<<10 {
		return false
	}
	for _, r := range rules {
		if (r.name == "max" || r.name == "len") && float64(utf8.RuneCountInString(v.String())) > r.num {
			return true
		}
	}
	return false
}

// isPattern reports whether the rule matches a text against a regular
// expression, which takes time with its length.
func (r rule) isPattern() bool {
	switch r.name {
	case "email", "url", "uuid", "date", "pattern":
		return true
	}
	return false
}

// needsExact reports whether a bound of the rule is beyond what float64
// holds exactly.
func (r rule) needsExact() bool {
	if r.exact != nil {
		return true
	}
	for _, e := range r.exactSet {
		if e != nil {
			return true
		}
	}
	return false
}

// checkInteger is checkNumber for an integer that float64 cannot hold
// exactly, or a bound that it cannot: compared as exact numbers, so
// max=9007199254740992 refuses 9007199254740993.
func (r rule) checkInteger(x *big.Rat) string {
	bound, shown := r.exact, r.arg
	if bound == nil {
		bound, shown = new(big.Rat).SetFloat64(r.num), num(r.num)
	}
	switch r.name {
	case "min", "gte":
		if x.Cmp(bound) < 0 {
			return "must be at least " + shown
		}
	case "max", "lte":
		if x.Cmp(bound) > 0 {
			return "must be at most " + shown
		}
	case "gt":
		if x.Cmp(bound) <= 0 {
			return "must be greater than " + shown
		}
	case "lt":
		if x.Cmp(bound) >= 0 {
			return "must be less than " + shown
		}
	case "oneof":
		for i, o := range r.nums {
			e := r.exactSet[i]
			if e == nil {
				e = new(big.Rat).SetFloat64(o)
			}
			if x.Cmp(e) == 0 {
				return ""
			}
		}
		return "must be one of: " + strings.Join(r.set, ", ")
	}
	return ""
}

func (r rule) checkNumber(x float64) string {
	// NaN compares false with everything, so without this it would pass
	// min, max, gt and lt (a float read with json:",string" can be "NaN").
	if math.IsNaN(x) && r.name != "oneof" {
		return "must be a number"
	}
	switch r.name {
	case "min", "gte":
		if x < r.num {
			return "must be at least " + num(r.num)
		}
	case "max", "lte":
		if x > r.num {
			return "must be at most " + num(r.num)
		}
	case "gt":
		if x <= r.num {
			return "must be greater than " + num(r.num)
		}
	case "lt":
		if x >= r.num {
			return "must be less than " + num(r.num)
		}
	case "oneof":
		for _, o := range r.nums {
			if x == o {
				return ""
			}
		}
		return "must be one of: " + strings.Join(r.set, ", ")
	}
	return ""
}

// validate checks v (a struct value) against the plan and appends every
// failure to errs.
//
// sent is the decoded JSON body at this level (a map[string]any), or nil when
// the value did not come from JSON (forms, query strings). Rules run when a
// value was provided:
//
//   - in JSON, a key that is present with a non-null value is provided, even
//     when it is empty: {"website": ""} fails `url`, {"tags": []} fails
//     `min=1`. A missing key or null is not provided.
//   - elsewhere (forms, query, headers), an empty value counts as not sent,
//     because an HTML form always submits its empty inputs. A zero is not
//     empty: ?page=0 fails `min=1`. zeros lists the fields sent that way.
//
// Decoding the body a second time to learn its keys costs as much as the first
// decode, so the caller may pass sent as nil together with a non-nil needSent.
// Validation then runs without that knowledge and sets *needSent as soon as a
// rule is skipped only because the keys are unknown; most bodies never reach
// that point, and the caller decodes and validates again only when it happens.
// In the second run needSent is nil, so there is no third run.
func (p *typePlan) validate(v reflect.Value, at *fieldPath, sent any, zeros [][]int, errs *[]FieldError, limit int, needSent *bool) {
	keys, _ := sent.(map[string]any)
	for _, fp := range p.fields {
		if errorsFull(*errs, limit) {
			return // the validation error limit is reached: the rest is not looked at
		}
		fv, ok := fieldByPath(v, fp.path, false)
		if !ok { // a nil embedded pointer on the way: the field was not sent
			if fp.required || (fp.jsonKey != "" && needsValue(fp.field.Type, fp.nested, map[*typePlan]bool{})) {
				*errs = append(*errs, FieldError{Field: at.name(fp.name), Rule: "required", Message: "is required"})
			}
			continue
		}
		var sentValue any
		if keys != nil && fp.jsonKey != "" {
			sentValue = keys[fp.jsonKey]
		}
		if needSent != nil && *needSent {
			return // the caller is going to decode the body and start over
		}
		empty := isAbsent(fv)
		if fp.required && empty {
			*errs = append(*errs, FieldError{Field: at.name(fp.name), Rule: "required", Message: "is required"})
			continue
		}
		if !empty || sentValue != nil || sentAsZero(zeros, fp.path) {
			if target := deref(fv); target.IsValid() {
				tooLong := isTooLong(target, fp.rules)
				for _, r := range fp.rules {
					if tooLong && r.isPattern() {
						continue // max or len refuses it; a megabyte can take seconds to match
					}
					if msg := r.check(target); msg != "" {
						*errs = append(*errs, FieldError{Field: at.name(fp.name), Rule: r.name, Param: r.arg, Message: msg})
					}
				}
			}
		} else if needSent != nil && len(fp.rules) > 0 && fp.jsonKey != "" {
			// The value is empty: whether these rules apply depends on whether
			// the key was sent, which this run does not know.
			*needSent = true
			return
		}
		if fp.nested != nil {
			fp.nested.validateNested(fv, &fieldPath{up: at, field: fp.name}, sentValue, errs, limit, needSent)
			if needSent != nil && *needSent {
				return
			}
		}
	}
}

// sentAsZero reports whether the field at path is one of zeros.
func sentAsZero(zeros [][]int, path []int) bool {
	for _, z := range zeros {
		if slices.Equal(z, path) {
			return true
		}
	}
	return false
}

// fieldPath is where validation is in the input: a field, an item or a map key
// of the place up. Its name is put together only for an error. Written out on
// the way down, the names of a deep tree took gigabytes: each level holds
// those of all the levels above it.
type fieldPath struct {
	up    *fieldPath
	field string // the field, or the key of a map
	index int
	kind  pathKind
}

type pathKind uint8

const (
	pathField pathKind = iota
	pathIndex
	pathKey
)

// maxFieldName is the most bytes a name in an error has. Its keys come from the
// client, and a long one was sent back once for every error.
const maxFieldName = 1024

// name is the name of the field last at p (nil: the input itself), as errors
// have it: address.lines[2].text or prices[eur].amount. The middle of a very
// long one is left out.
func (p *fieldPath) name(last string) string {
	if p == nil {
		return last
	}
	// From the end, and no more than is kept of it, then from the start.
	parts := []string{"." + last}
	for ; p != nil; p = p.up {
		switch p.kind {
		case pathIndex:
			parts = append(parts, "["+strconv.Itoa(p.index)+"]")
		case pathKey:
			parts = append(parts, "]", p.field, "[")
		default:
			parts = append(parts, p.field)
			if p.up != nil {
				parts = append(parts, ".")
			}
		}
	}
	size := 0
	for _, s := range parts {
		size += len(s)
	}
	const half = (maxFieldName - len("...")) / 2
	var b strings.Builder
	b.Grow(min(size, maxFieldName))
	if size <= maxFieldName {
		for _, s := range slices.Backward(parts) {
			b.WriteString(s)
		}
		return b.String()
	}
	for _, s := range slices.Backward(parts) {
		if room := half - b.Len(); len(s) > room {
			b.WriteString(cutText(s, room))
			break
		}
		b.WriteString(s)
	}
	var end []string
	for room := half; room > 0 && len(parts) > 0; parts = parts[1:] {
		s := parts[0]
		if len(s) > room {
			from := len(s) - room
			for from < len(s) && !utf8.RuneStart(s[from]) {
				from++
			}
			s = s[from:]
			room = 0
		}
		end = append(end, s)
		room -= len(s)
	}
	b.WriteString("...")
	for _, s := range slices.Backward(end) {
		b.WriteString(s)
	}
	return b.String()
}

// cutText is s up to n bytes, whole characters only.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// validateNested descends into structs reached through pointers, slices and
// maps, keeping the matching part of the JSON body alongside.
func (p *typePlan) validateNested(v reflect.Value, at *fieldPath, sent any, errs *[]FieldError, limit int, needSent *bool) {
	v = deref(v)
	if !v.IsValid() {
		return
	}
	var empty reflect.Value // see nullAsEmpty
	switch v.Kind() {
	case reflect.Struct:
		p.validate(v, at, sent, nil, errs, limit, needSent)
	case reflect.Slice, reflect.Array:
		items, _ := sent.([]any)
		for i := 0; i < v.Len(); i++ {
			var item any
			if i < len(items) {
				item = items[i]
			}
			e := v.Index(i)
			if v.Kind() == reflect.Slice { // an array is filled up with nil
				e = nullAsEmpty(e, &empty)
			}
			p.validateNested(e, &fieldPath{up: at, index: i, kind: pathIndex}, item, errs, limit, needSent)
			if (needSent != nil && *needSent) || errorsFull(*errs, limit) {
				return
			}
		}
	case reflect.Map:
		entries, _ := sent.(map[string]any)
		// Each key is turned into its text once, then sorted by that text, so
		// errors come in a stable order. (Formatting inside the comparison cost
		// two fmt.Sprint calls per comparison: 118 MB for a 1 MiB body.)
		type entry struct {
			name string
			key  reflect.Value
		}
		list := make([]entry, 0, v.Len())
		for it := v.MapRange(); it.Next(); {
			list = append(list, entry{mapKeyName(it.Key()), it.Key()})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].name < list[j].name })
		for _, e := range list {
			p.validateNested(nullAsEmpty(v.MapIndex(e.key), &empty), &fieldPath{up: at, field: e.name, kind: pathKey}, entries[e.name], errs, limit, needSent)
			if (needSent != nil && *needSent) || errorsFull(*errs, limit) {
				return
			}
		}
	}
}

// nullAsEmpty is v, or an empty struct for a nil pointer to one: null as an item
// is checked like {}, or its required fields would not be asked for. One empty
// struct, kept in empty, serves all items of a list.
func nullAsEmpty(v reflect.Value, empty *reflect.Value) reflect.Value {
	if v.Kind() != reflect.Pointer || deref(v).IsValid() {
		return v
	}
	if !empty.IsValid() {
		t := v.Type()
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return v
		}
		*empty = reflect.New(t).Elem()
	}
	return *empty
}

// mapKeyName is a map key as encoding/json writes it: string kinds as they
// are, then encoding.TextMarshaler, then integers in decimal.
func mapKeyName(k reflect.Value) string {
	if k.Kind() == reflect.String {
		return k.String()
	}
	if tm, ok := k.Interface().(encoding.TextMarshaler); ok {
		if b, err := tm.MarshalText(); err == nil {
			return string(b)
		}
	}
	switch k.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(k.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(k.Uint(), 10)
	}
	return fmt.Sprint(k.Interface())
}

// hasRules reports whether the plan, or a plan nested in it, has a rule that
// depends on whether a value was sent. Only then is the body decoded a second
// time to learn which keys it has.
func (p *typePlan) hasRules(seen map[*typePlan]bool) bool {
	if p == nil || seen[p] {
		return false
	}
	seen[p] = true
	for _, fp := range p.fields {
		if len(fp.rules) > 0 || fp.nested.hasRules(seen) {
			return true
		}
	}
	return false
}

// requiredNeedsPointer reports whether a non-pointer field of this type
// cannot distinguish "not sent" from "sent as the zero value".
func requiredNeedsPointer(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.String, reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface:
		return false
	}
	return true
}

// inputRequired reports whether a client must send the field. That is the
// case for `validate:"required"`, and for a non-pointer struct that contains a
// required field somewhere inside (the server validates it even when omitted).
func inputRequired(f reflect.StructField) bool {
	if hasRequired(f) {
		return true
	}
	return typeNeedsValue(f.Type)
}

// typeNeedsValue reports whether an input without a value of type t is always
// refused, because t is a struct with a required field in it.
func typeNeedsValue(t reflect.Type) bool {
	nt := nestedStruct(t)
	if nt == nil {
		return false
	}
	planMu.Lock()
	defer planMu.Unlock()
	return needsValue(t, buildPlan(planKey{nt, true}), map[*typePlan]bool{})
}

// neededItems is the number of elements an input array must have: all of
// them when each has a required field, because a missing element is checked as
// an empty one. Otherwise it is 0.
func neededItems(t reflect.Type, input bool) int {
	if !input || t.Kind() != reflect.Array || !typeNeedsValue(t) {
		return 0
	}
	return t.Len()
}

// needsValue is typeNeedsValue for a type whose nested plan is known. A struct
// behind a pointer, slice or map is optional; one in the field itself, or in
// an array ([2]Address), is always there and always checked.
func needsValue(t reflect.Type, nested *typePlan, seen map[*typePlan]bool) bool {
	for t.Kind() == reflect.Array && t.Len() > 0 {
		t = t.Elem()
	}
	return t.Kind() == reflect.Struct && !isTextType(t) && planHasRequired(nested, seen)
}

func planHasRequired(p *typePlan, seen map[*typePlan]bool) bool {
	if p == nil || seen[p] {
		return false
	}
	seen[p] = true
	for _, fp := range p.fields {
		if fp.required {
			return true
		}
		if needsValue(fp.field.Type, fp.nested, seen) {
			return true
		}
	}
	return false
}
