package aemeath_test

import (
	"math"
	"math/rand/v2"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

type roundParams struct {
	P   string           `path:"p"`
	N   int64            `path:"n"`
	S   string           `query:"s"`
	SP  *string          `query:"sp"`
	B   bool             `query:"b"`
	BP  *bool            `query:"bp"`
	I8  int8             `query:"i8"`
	I64 *int64           `query:"i64"`
	U64 *uint64          `query:"u64"`
	F32 *float32         `query:"f32"`
	F64 *float64         `query:"f64"`
	T   time.Time        `query:"t"`
	TP  *time.Time       `query:"tp"`
	IP  netip.Addr       `query:"ip"`
	D   time.Duration    `query:"d"`
	L   []string         `query:"l"`
	LI  []int            `query:"li"`
	LP  []*stringerName  `query:"lp"`
	LT  []time.Time      `query:"lt"`
	E   []stringerStatus `query:"e"`
	H   int              `header:"X-H"`
	HS  *stringerName    `header:"X-Hs"`
	C   string           `cookie:"c"`
	CI  *int             `cookie:"ci"`
}

// Whatever a typed client is given, the server reads the same.
func TestParametersArriveAsSent(t *testing.T) {
	app := aemeath.New()
	get := aemeath.GET(app, "/r/{p}/{n}", func(_ *aemeath.Ctx, in roundParams) (roundParams, error) { return in, nil })
	srv := httptest.NewServer(app)
	defer srv.Close()
	c := aemeath.NewClient(srv.URL)
	seed := uint64(time.Now().UnixNano())
	r := rand.New(rand.NewPCG(seed, 1))
	text := func(chars string) string {
		all := []rune(chars)
		s := make([]rune, 1+r.IntN(6))
		for i := range s {
			s[i] = all[r.IntN(len(all))]
		}
		return string(s)
	}
	const anything, printable = "aZ09 %+&=/?#;,\"'\\{}[]<>|^~é漢😀\n\r\t:@!$()*.-_", "aZ09%+&=/?#:@!$()*.-_"
	when := func() time.Time { return time.Unix(r.Int64N(4e9), r.Int64N(1e9)).UTC() }
	ints := []int64{0, 1, -1, math.MaxInt64, math.MinInt64, 1 << 53, 1<<53 + 1, 42}
	floats := []float64{0, 1, -1.5, 1e21, 1e-7, math.MaxFloat64, math.SmallestNonzeroFloat64, 0.1, 1e20, 123456789.125}
	for range 1500 {
		in := roundParams{P: "p" + text(anything), N: ints[1+r.IntN(len(ints)-1)], H: r.IntN(9) - 4, C: text(printable), D: time.Duration(ints[r.IntN(len(ints))]), B: r.IntN(2) == 0, I8: int8(r.IntN(256) - 128),
			L: []string{}, LI: []int{}, LP: []*stringerName{}, LT: []time.Time{}, E: []stringerStatus{}} // an answer has [] for nil
		if r.IntN(2) == 0 {
			s, b, i, u, f, g, w, n, ci := text(anything), r.IntN(2) == 0, ints[r.IntN(len(ints))], r.Uint64(), float32(floats[r.IntN(3)]), floats[r.IntN(len(floats))], when(), stringerName(text(printable)), r.IntN(3)
			in.S, in.SP, in.BP, in.I64, in.U64, in.F32, in.F64, in.TP, in.T, in.HS, in.CI = text(anything), &s, &b, &i, &u, &f, &g, &w, when(), &n, &ci
			in.IP = netip.AddrFrom4([4]byte{1, 2, 3, byte(r.IntN(256))})
			for range r.IntN(4) {
				n := stringerName(text(anything))
				in.L, in.LI, in.LP, in.LT, in.E = append(in.L, text(anything)), append(in.LI, r.IntN(5)-2), append(in.LP, &n), append(in.LT, when()), append(in.E, stringerStatus(r.IntN(3)))
			}
		}
		out, err := get.Call(t.Context(), c, in)
		if err != nil || !reflect.DeepEqual(out, in) {
			t.Fatalf("seed %d: %v\n%#v, want\n%#v", seed, err, out, in)
		}
	}
}

// A value that would make another address of it does not leave the client.
func TestAPathValueThatIsAnotherAddress(t *testing.T) {
	app := aemeath.New()
	aemeath.GET(app, "/u/", func(*aemeath.Ctx, struct{}) (string, error) { return "all of them", nil })
	one := aemeath.GET(app, "/u/{id}", func(_ *aemeath.Ctx, in struct {
		ID string `path:"id"`
	}) (string, error) {
		return in.ID, nil
	})
	rest := aemeath.GET(app, "/files/{path...}", func(_ *aemeath.Ctx, in struct {
		Path string `path:"path"`
	}) (string, error) {
		return in.Path, nil
	})
	srv := httptest.NewServer(app)
	defer srv.Close()
	c := aemeath.NewClient(srv.URL)
	for id, ok := range map[string]bool{"": false, ".": false, "..": false, "/": false, "/a": true, "a/": true, "//": true, "...": true, "%2F": true, "a/../b": true, " ": true} {
		got, err := one.Call(t.Context(), c, struct {
			ID string `path:"id"`
		}{id})
		if (err == nil) != ok || err == nil && got != id {
			t.Errorf("%q: %q %v", id, got, err)
		}
	}
	for _, path := range []string{"", "a", "a/b", "/", "a//b"} {
		got, err := rest.Call(t.Context(), c, struct {
			Path string `path:"path"`
		}{path})
		if err != nil || got != path {
			t.Errorf("rest %q: %q %v", path, got, err)
		}
	}
}
