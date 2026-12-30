package exactjson

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestObjectKeepsWholeNumbers(t *testing.T) {
	const in = `{"small":7,"neg":-7,"edge":9007199254740992,"over":9007199254740993,"under":-9007199254740993,"least":-9007199254740992,
		"max":9223372036854775807,"u":18446744073709551615,"huge":18446744073709551616,"frac":1.5,"exp":1e21,
		"list":[1,9007199254740993,{"id":9007199254740993}],"text":"9007199254740993","null":null}`
	got, err := Object([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"small": 7.0, "neg": -7.0, "edge": 9007199254740992.0, "over": int64(9007199254740993), "under": int64(-9007199254740993), "least": -9007199254740992.0,
		"max": int64(9223372036854775807), "u": uint64(18446744073709551615), "huge": json.Number("18446744073709551616"), "frac": 1.5, "exp": 1e21,
		"list": []any{1.0, int64(9007199254740993), map[string]any{"id": int64(9007199254740993)}}, "text": "9007199254740993", "null": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
	for _, bad := range []string{`{"n":1e999}`, `{"n":[1e999]}`, `{"n":{"m":1e999}}`, `[1]`, `{`} {
		if m, err := Object([]byte(bad)); err == nil {
			t.Errorf("%s: got %v, want an error", bad, m)
		}
	}
}

// Everything else is read as encoding/json reads it.
func FuzzObject(f *testing.F) {
	f.Add(`{"a":[1,-0,2.5e3,{"b":null}],"c":"x"}`)
	f.Add(`{"a":9007199254740993}`)
	f.Fuzz(func(t *testing.T, s string) {
		var std map[string]any
		stdErr := json.Unmarshal([]byte(s), &std)
		got, err := Object([]byte(s))
		if stdErr != nil {
			return // Read stops after the first value, so it accepts more
		}
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		// Turned into floats again, both are the same.
		raw, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var again map[string]any
		if err := json.Unmarshal(raw, &again); err != nil || !reflect.DeepEqual(again, std) {
			t.Errorf("%q: got %v, encoding/json %v (%v)", s, again, std, err)
		}
	})
}
