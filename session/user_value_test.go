package session_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/session"
)

type userID string

// Login with 7 and LogoutUser with "7" (an id read from a URL, say) ended
// nothing and returned no error: whoever stole the session stayed logged in.
func TestLogoutUserTakesTheIDAsNumberOrText(t *testing.T) {
	for _, tc := range []struct {
		login, logout any
		same          bool
	}{
		{7, "7", true}, {"7", 7, true}, {uint(7), int64(7), true}, {7, 7.0, true}, {userID("7"), 7, true}, {-3, "-3", true},
		{uint64(18446744073709551615), "18446744073709551615", true}, {0, "0", true}, {"ann", userID("ann"), true},
		{7, "8", false}, {7, "07", false}, {7, "7.0", false}, {7, " 7", false}, {0, "-0", false}, {"", 0, false}, {"ann", "Ann", false},
	} {
		store := session.NewMemoryStore()
		app := aemeath.New()
		app.Use(session.Middleware(session.Config{Store: store}))
		app.Handle("GET", "/login", func(c *aemeath.Ctx) error { return session.From(c).Login(c.Context(), "id", tc.login) })
		app.Handle("GET", "/me", func(c *aemeath.Ctx) error {
			_, in := session.From(c).Get("id")
			return c.Text(200, fmt.Sprint(in))
		})
		_, ck := call(app, "/login", nil)
		if err := session.LogoutUser(context.Background(), store, "id", tc.logout); err != nil {
			t.Fatal(err)
		}
		if w, _ := call(app, "/me", ck); w.Body.String() != fmt.Sprint(!tc.same) {
			t.Errorf("Login(%T %v), LogoutUser(%T %v): still logged in = %s", tc.login, tc.login, tc.logout, tc.logout, w.Body)
		}
	}
}
