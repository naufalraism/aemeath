package session_test

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

// A number that does not fit reads as 0. As a json.Number it read as the
// largest int, so two users with such ids were the same user.
func TestIntOfANumberThatDoesNotFit(t *testing.T) {
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}))
	app.Handle("GET", "/", func(c *aemeath.Ctx) error {
		for n, want := range map[json.Number]int{
			"42": 42, "-7": -7, json.Number(strconv.Itoa(math.MaxInt)): math.MaxInt,
			"9223372036854775808": 0, "99999999999999999999": 0, "-99999999999999999999": 0, "1.5": 0, "": 0,
		} {
			session.From(c).Set("id", n)
			if got := session.From(c).Int("id"); got != want {
				t.Errorf("Int of json.Number(%q) = %d, want %d", n, got, want)
			}
		}
		return nil
	})
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
}
