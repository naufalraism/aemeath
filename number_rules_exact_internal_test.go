package aemeath

import (
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// Every rule for numbers agrees with exact arithmetic, for every type, at and
// next to every bound.
func TestNumberRulesAreExact(t *testing.T) {
	bounds := []string{"0", "1", "-1", "0.1", "-0.5", "1.5", "127", "128", "-128", "255", "256", "2147483647", "4294967295", "9007199254740991", "9007199254740992", "9007199254740993", "-9007199254740993", "9223372036854775807", "9223372036854775808", "-9223372036854775808", "18446744073709551615", "18446744073709551616", "1e3", "1e19", "0.30000000000000004", "16777217"}
	holds := map[string]func(c int) bool{
		"min": func(c int) bool { return c >= 0 }, "gte": func(c int) bool { return c >= 0 }, "max": func(c int) bool { return c <= 0 }, "lte": func(c int) bool { return c <= 0 },
		"gt": func(c int) bool { return c > 0 }, "lt": func(c int) bool { return c < 0 }, "oneof": func(c int) bool { return c == 0 },
	}
	checked, refused := 0, 0
	for _, typ := range []reflect.Type{
		reflect.TypeFor[int8](), reflect.TypeFor[int16](), reflect.TypeFor[int32](), reflect.TypeFor[int64](), reflect.TypeFor[int](),
		reflect.TypeFor[uint8](), reflect.TypeFor[uint16](), reflect.TypeFor[uint32](), reflect.TypeFor[uint64](), reflect.TypeFor[uint](),
		reflect.TypeFor[float32](), reflect.TypeFor[float64](),
	} {
		var values []reflect.Value
		for _, b := range bounds {
			r, _ := new(big.Rat).SetString(b)
			for _, d := range []*big.Rat{big.NewRat(-1, 1), new(big.Rat), big.NewRat(1, 1), big.NewRat(1, 2)} {
				x := new(big.Rat).Add(r, d)
				v := reflect.New(typ).Elem()
				switch {
				case typ.Kind() >= reflect.Float32 && typ.Kind() <= reflect.Float64:
					f, _ := x.Float64()
					v.SetFloat(f)
					if !math.IsInf(v.Float(), 0) {
						values = append(values, v)
					}
				case !x.IsInt():
				case typ.Kind() >= reflect.Uint && typ.Kind() <= reflect.Uint64:
					if x.Num().IsUint64() && !v.OverflowUint(x.Num().Uint64()) {
						v.SetUint(x.Num().Uint64())
						values = append(values, v)
					}
				default:
					if x.Num().IsInt64() && !v.OverflowInt(x.Num().Int64()) {
						v.SetInt(x.Num().Int64())
						values = append(values, v)
					}
				}
			}
		}
		for rule, ok := range holds {
			for _, b := range bounds {
				st := reflect.StructOf([]reflect.StructField{{Name: "V", Type: typ, Tag: reflect.StructTag(fmt.Sprintf(`json:"v" validate:"%s=%s"`, rule, b))}})
				var plan *typePlan
				func() {
					defer func() {
						if p := recover(); p != nil { // a rule that no value, or none of this type, can pass
							refused++
						}
					}()
					plan = planFor(st)
				}()
				if plan == nil {
					continue
				}
				bound, _ := new(big.Rat).SetString(b)
				if typ.Kind() == reflect.Float32 || typ.Kind() == reflect.Float64 {
					f, _ := bound.Float64() // the bound of a float is one
					bound.SetFloat64(f)
				}
				for _, v := range values {
					var x *big.Rat
					switch {
					case v.CanInt():
						x = new(big.Rat).SetInt64(v.Int())
					case v.CanUint():
						x = new(big.Rat).SetUint64(v.Uint())
					case v.Kind() == reflect.Float32: // as it is written
						x, _ = new(big.Rat).SetString(strconv.FormatFloat(v.Float(), 'g', -1, 32))
						f, _ := x.Float64()
						x.SetFloat64(f)
					default:
						x = new(big.Rat).SetFloat64(v.Float())
					}
					in := reflect.New(st).Elem()
					in.Field(0).Set(v)
					var errs []FieldError
					plan.validate(in, nil, map[string]any{"v": 1.0}, nil, &errs, 100, nil)
					checked++
					if want := ok(x.Cmp(bound)); (len(errs) == 0) != want {
						t.Errorf("%s %s=%s: %v passes: %v, want %v (%v)", typ, rule, b, v, len(errs) == 0, want, errs)
					}
					if len(errs) > 0 && !strings.HasPrefix(errs[0].Message, "must be ") {
						t.Errorf("%s %s=%s: %+v", typ, rule, b, errs)
					}
				}
			}
		}
	}
	if checked < 50000 || refused == 0 {
		t.Errorf("%d checked, %d rules refused", checked, refused)
	}
	t.Logf("%d checked, %d rules refused at registration", checked, refused)
}
