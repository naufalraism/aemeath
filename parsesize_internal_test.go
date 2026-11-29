package aemeath

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

// A maxsize too large for an int64 wrapped around to a negative number, and
// a negative maximum means no limit at all: `maxsize:"9999999999GB"` turned
// the check off. Such a size is refused.
func TestParseSizeRefusesASizeThatOverflows(t *testing.T) {
	for _, s := range []string{"9999999999GB", "9223372036854775807KB", "8589934592GB", "9223372036854775808"} {
		if n, err := parseSize(s); err == nil {
			t.Errorf("parseSize(%q) = %d, want an error", s, n)
		}
	}
	for s, want := range map[string]int64{"8589934591GB": 8589934591 << 30, "9223372036854775807": math.MaxInt64, "5MB": 5 << 20, "0": 0} {
		if n, err := parseSize(s); err != nil || n != want {
			t.Errorf("parseSize(%q) = %d, %v; want %d", s, n, err, want)
		}
	}
	msg := panicMessage(func() {
		checkFormTags(reflect.TypeFor[struct{}](), reflect.StructField{Name: "F", Type: fileHeaderPtrType, Tag: `form:"f" maxsize:"9999999999GB"`})
	})
	if !strings.Contains(msg, "maxsize") {
		t.Errorf("an overflowing maxsize at registration: panic %q", msg)
	}
}
