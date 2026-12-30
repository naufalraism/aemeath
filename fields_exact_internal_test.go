package aemeath

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// What the framework thinks a type has in JSON, in cases no other test looked
// at. The judge is encoding/json where it can be asked.

type (
	exValueJSON   struct{ A, B int }
	exPointerJSON struct{ A, B int }
	exReadsJSON   struct{ A, B int }
	exByteJSON    uint8
	exByteText    uint8
	exByte        uint8
	exName        string
	exInner       struct{ X int }
	ExInner       struct{ X int }
	ExMid         struct{ ExInner }
	ExSelf        struct {
		*ExSelf
		Own int
	}
	exMenu  []exMenu
	exRound []exOther
	exOther []exOther
)

func (exValueJSON) MarshalJSON() ([]byte, error)    { return []byte("1"), nil }
func (*exPointerJSON) MarshalJSON() ([]byte, error) { return []byte("1"), nil }
func (*exReadsJSON) UnmarshalJSON([]byte) error     { return nil }
func (exByteJSON) MarshalJSON() ([]byte, error)     { return []byte("1"), nil }
func (exByteText) MarshalText() ([]byte, error)     { return []byte("a"), nil }

func names(t reflect.Type) string {
	var out []string
	for _, f := range flatFields(t) {
		n := jsonName(f.StructField)
		if jsonSkipped(f.StructField) {
			n = "(" + n + ")"
		}
		if promotedViaPointer(f.StructField) {
			n = "*" + n
		}
		out = append(out, n)
	}
	return strings.Join(out, " ")
}

func TestTheFieldsOfAType(t *testing.T) {
	type base struct {
		Name string
	}
	type other struct {
		Name string
	}
	type skippedOuter struct {
		base
		Name string `json:"-" query:"q"`
	}
	type named struct {
		N string `json:"name"`
	}
	type hiddenOuter struct {
		named
		name string
	}
	type third struct{ base }
	type fourth struct {
		third
		other
	}
	_ = hiddenOuter{}.name
	for _, c := range []struct {
		v    any
		want string
	}{
		{struct {
			base
			other
		}{}, ""}, // a tie: neither travels
		{skippedOuter{}, "Name (Name)"},
		{hiddenOuter{}, "name"},
		{fourth{}, "Name"},
		{struct {
			*ExMid
			Z int
		}{}, "*X Z"},
		{struct {
			ExMid `json:"-"`
			Z     int
		}{}, "(X) Z"},
		{struct {
			exName
			Z int
		}{}, "Z"},
		{struct{ time.Duration }{}, "Duration"},
	} {
		if got := names(reflect.TypeOf(c.v)); got != c.want {
			t.Errorf("%T: %q, want %q", c.v, got, c.want)
		}
		if strings.ContainsAny(c.want, "*(") {
			continue
		}
		b, err := json.Marshal(c.v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if len(m) != len(strings.Fields(c.want)) {
			t.Errorf("%T: encoding/json writes %s", c.v, b)
		}
	}
	// A type that embeds itself has an end.
	if got := names(reflect.TypeFor[ExSelf]()); !strings.HasSuffix(got, "Own") || len(got) > 200 {
		t.Errorf("%q", got)
	}
}

func TestWhichTypesHaveTheirOwnJSON(t *testing.T) {
	for typ, want := range map[reflect.Type]bool{
		reflect.TypeFor[exValueJSON](): true, reflect.TypeFor[exPointerJSON](): true, reflect.TypeFor[exReadsJSON](): true,
		reflect.TypeFor[json.RawMessage](): true, reflect.TypeFor[exInner](): false, reflect.TypeFor[exByteText](): false,
	} {
		if got := isCustomJSON(typ); got != want {
			t.Errorf("isCustomJSON(%s) = %v", typ, got)
		}
	}
	for typ, want := range map[reflect.Type]bool{
		reflect.TypeFor[[]byte](): true, reflect.TypeFor[[]exByte](): true, reflect.TypeFor[[]exByteJSON](): false, reflect.TypeFor[[]exByteText](): false,
		reflect.TypeFor[[]int8](): false, reflect.TypeFor[[3]byte](): false,
	} {
		if got := isBytes(typ); got != want {
			t.Errorf("isBytes(%s) = %v", typ, got)
		}
		b, _ := json.Marshal(reflect.MakeSlice(reflect.SliceOf(reflect.TypeFor[int]()), 1, 1).Interface())
		if typ.Kind() == reflect.Slice {
			b, _ = json.Marshal(reflect.MakeSlice(typ, 1, 1).Interface())
		}
		if got := b[0] == '"'; got != want {
			t.Errorf("encoding/json writes %s as %s", typ, b)
		}
	}
	for typ, want := range map[reflect.Type]bool{
		reflect.TypeFor[exMenu](): true, reflect.TypeFor[exRound](): false, reflect.TypeFor[exOther](): true, reflect.TypeFor[[]exMenu](): false, reflect.TypeFor[[]int](): false,
	} {
		if got := madeOfItself(typ); got != want {
			t.Errorf("madeOfItself(%s) = %v", typ, got)
		}
	}
}

// A type that cannot travel is found wherever it is, and one that can is not
// taken for one.
func TestTypesThatCannotTravelAreFound(t *testing.T) {
	type a struct {
		N string
	}
	type b struct {
		N string
	}
	type twice struct {
		a
		b
	}
	type custom struct {
		exValueJSON
		a
		b
	}
	type quotedText struct {
		S string `json:"s,string"`
	}
	type skips struct {
		quotedText `json:"-"`
		Z          int
	}
	check := func(typ reflect.Type) string {
		return panicMessage(func() { checkJSONNames(typ, map[reflect.Type]bool{}) })
	}
	for typ, want := range map[reflect.Type]string{
		reflect.TypeFor[twice]():                         `"N"`,
		reflect.TypeFor[*twice]():                        `"N"`,
		reflect.TypeFor[[]twice]():                       `"N"`,
		reflect.TypeFor[[2]twice]():                      `"N"`,
		reflect.TypeFor[map[string]twice]():              `"N"`,
		reflect.TypeFor[struct{ F map[string]*twice }](): `"N"`,
		reflect.TypeFor[custom]():                        "",
		reflect.TypeFor[quotedText]():                    "string option",
		reflect.TypeFor[skips]():                         "",
		reflect.TypeFor[time.Time]():                     "",
	} {
		if msg := check(typ); (msg == "") != (want == "") || !strings.Contains(msg, want) {
			t.Errorf("%s: %q, want %q", typ, msg, want)
		}
	}
	for typ, bad := range map[reflect.Type]bool{
		reflect.TypeFor[map[string]exValueJSON]():                  false,
		reflect.TypeFor[map[string]exPointerJSON]():                true,
		reflect.TypeFor[map[string]*exPointerJSON]():               false,
		reflect.TypeFor[map[string][]exPointerJSON]():              false,
		reflect.TypeFor[map[string][2]exPointerJSON]():             true,
		reflect.TypeFor[[2]exPointerJSON]():                        false,
		reflect.TypeFor[map[string]struct{ F exPointerJSON }]():    true,
		reflect.TypeFor[map[string]struct{ F [1]exPointerJSON }](): true,
		reflect.TypeFor[struct {
			A exPointerJSON
			M map[string]int
		}](): false,
		reflect.TypeFor[map[string]time.Time](): false,
	} {
		if msg := panicMessage(func() { checkMapValues(typ, true, map[reflect.Type]bool{}) }); (msg != "") != bad {
			t.Errorf("%s: %q", typ, msg)
		}
	}
}
