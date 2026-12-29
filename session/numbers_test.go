package session_test

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

func TestIntAtTheEdges(t *testing.T) {
	type own int
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		s := session.From(c)
		for _, x := range []struct {
			v    any
			want int
		}{
			{int64(math.MaxInt), math.MaxInt}, {int64(math.MinInt), math.MinInt}, {uint64(math.MaxInt), math.MaxInt}, {uint64(math.MaxInt) + 1, 0}, {uint64(math.MaxUint64), 0},
			{float64(math.MinInt), math.MinInt}, {float64(math.MaxInt), 0}, {-float64(math.MaxInt) * 2, 0}, {1.5, 0}, {math.NaN(), 0}, {math.Inf(1), 0}, {math.Inf(-1), 0}, {7.0, 7}, {-7.0, -7},
			{int8(-3), -3}, {uint8(200), 200}, {json.Number("12"), 12}, {json.Number("99999999999999999999"), 0}, {json.Number("1.5"), 0}, {"7", 0}, {nil, 0}, {true, 0}, {own(3), 0},
		} {
			s.Set("n", x.v)
			if got := s.Int("n"); got != x.want {
				t.Errorf("%T(%v): %d, want %d", x.v, x.v, got, x.want)
			}
		}
		s.Set("n", 1)
		if s.Int("missing") != 0 {
			t.Error("missing")
		}
		return nil
	})
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
}
