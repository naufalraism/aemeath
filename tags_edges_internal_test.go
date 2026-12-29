package aemeath

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
)

// The JSON name the generators and messages use is the one encoding/json
// uses, for tags a program should not have but may.
func TestJSONNamesAgreeWithEncodingJSON(t *testing.T) {
	for _, tag := range []string{
		"", ",", "a", "a,omitempty", ",omitempty", "a b", "a\tb", "price€", "é", "9", "_", "a-b", "-,", "a.b", "a\x00b", "a\x7fb",
		`a\b`, `a'b`, "a`b", `a"b`, `9'b`, `_'b`, `é'b`, `é9_x'b`, `'b`, `\`, `a'b,omitempty`, `-'b`, "a\xffb", "\xff", `a\xff`, "a\xff'b", " a", "a ", "日本", "x²'y", "x½'y",
	} {
		st := reflect.StructOf([]reflect.StructField{{Name: "Field", Type: reflect.TypeFor[int](), Tag: reflect.StructTag("json:" + strconv.Quote(tag))}})
		b, err := json.Marshal(reflect.New(st).Elem().Interface())
		if err != nil {
			t.Logf("%q: %v", tag, err) // refused by this version
			continue
		}
		var m map[string]int
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if len(m) == 0 && string(b) == "{}" { // omitempty
			v := reflect.New(st).Elem()
			v.Field(0).SetInt(1)
			b, _ = json.Marshal(v.Interface())
			_ = json.Unmarshal(b, &m)
		}
		if _, ok := m[jsonName(st.Field(0))]; !ok || len(m) != 1 {
			t.Errorf("tag %q: encoding/json writes %s, we say %q", tag, b, jsonName(st.Field(0)))
		}
	}
}

// A tag that reflect cannot read to its end is found, and only that.
func TestTagsThatCannotBeRead(t *testing.T) {
	for tag, want := range map[string]string{
		"": "", " ": "", `json:"a"`: "", `json:"a" validate:"required"`: "", `  json:"a"   validate:"required"  `: "", `json:"a"validate:"required"`: "",
		`json:"a\"b" validate:"x"`: "", `other:"\d" validate:"x"`: "", `json:"a" validate:"\\d"`: "",
		`validate:"\d"`: "validate", `json:"a" validate:"^\d$"`: "validate", `json:"a`: "json", `json:"a\"`: "json", `json:"a" validate:`: "validate", `json:"a" validate:"`: "validate",
		`validate: "x"`: "validate", `json:a`: "json", `json: "a" validate:"x"`: "json", `x validate:"required" json:"b"`: "validate", `x json:"b" validate:"required"`: "json",
		`: validate:"x"`: "validate", `"a" validate:"x"`: "validate", "a\x7f:\"b\" validate:\"x\"": "validate", "\tvalidate:\"x\"": "validate", `x y`: "", `x`: "", `x:`: "", `x:"`: "", `x:"y`: "",
		`x:"y validate:"z"`: "validate", `é:"y" validate:"z"`: "", `x:'y' validate:"z"`: "validate",
	} {
		got, why := badTagKey(reflect.StructTag(tag))
		if got != want || (why != "") != (want != "") {
			t.Errorf("%s: %q (%s), want %q", tag, got, why, want)
		}
		// What reflect finds decides: a tag called good loses no key.
		if got == "" {
			for _, k := range frameworkTagKeys {
				if _, ok := reflect.StructTag(tag).Lookup(k); !ok && len(tag) > 0 && containsKey(tag, k) {
					t.Errorf("%s: reflect does not see %s", tag, k)
				}
			}
		}
	}
}

func containsKey(tag, k string) bool {
	for i := 0; i+len(k)+2 <= len(tag); i++ {
		if tag[i:i+len(k)+2] == k+`:"` && (i == 0 || tag[i-1] == ' ' || tag[i-1] == '"') {
			return true
		}
	}
	return false
}

// A quote that is not closed swallows the next key: `json:"name
// validate:"required"` had a field that is not required, without a word.
func TestAnUnclosedQuoteDoesNotDropTheRules(t *testing.T) {
	for tag, key := range map[string]string{
		`json:"name validate:"required"`: "validate", `gorm:"size:10 validate:"required"`: "validate", `path:"id json:"x" validate:"min=1"`: "json",
		`json:"name validate:""`: "validate", `validate:"required json:"x"`: "json", `gorm:"a form:"f" y:"z"`: "form",
		`description:"what validate: means"`: "", `gorm:"a xvalidate:"b"`: "",
	} {
		st := reflect.StructOf([]reflect.StructField{{Name: "Name", Type: reflect.TypeFor[string](), Tag: reflect.StructTag(tag)}})
		if got, _ := badTagKey(st.Field(0).Tag); got != key {
			t.Errorf("%s: %q, want %q", tag, got, key)
		}
	}
	st := reflect.StructOf([]reflect.StructField{{Name: "Name", Type: reflect.TypeFor[string](), Tag: `json:"name validate:"required"`}})
	defer func() {
		if recover() == nil {
			t.Error("a route with it is registered, and the name is not required")
		}
	}()
	checkTagSyntax(st, st.Field(0))
}
