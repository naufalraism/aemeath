package docclaims

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db"
	"github.com/naufalraism/aemeath/db/sqlite"
	"github.com/naufalraism/aemeath/password"
	"github.com/naufalraism/aemeath/session"
)

// docs/guide/auth.md, "Who may see which row": RequireAuth lets any user read
// any row, and the owner in the query stops that.
func TestDocsOwnerInTheQuery(t *testing.T) {
	type Note struct {
		ID      uint   `gorm:"primaryKey" json:"id"`
		OwnerID int    `json:"-"`
		Text    string `json:"text"`
	}
	type NoteID struct {
		ID uint `path:"id"`
	}
	database, err := sqlite.Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.DB.AutoMigrate(&Note{}); err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&Note{OwnerID: 1, Text: "ann's"}).Error; err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	if err := app.RegisterPlugin(database); err != nil {
		t.Fatal(err)
	}
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore()}), func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
		return func(c *aemeath.Ctx) error {
			if session.From(c).Int("user_id") > 0 {
				c.MarkAuthenticated()
			}
			return next(c)
		}
	})
	app.Handle("GET", "/login/{id}", func(c *aemeath.Ctx) error {
		return session.From(c).Login(c.Context(), "user_id", int(c.Param("id")[0]-'0'))
	})
	aemeath.GET(app, "/only-login/{id}", func(c *aemeath.Ctx, in NoteID) (Note, error) {
		var note Note
		err := db.From(c).First(&note, in.ID).Error
		return note, err
	}, aemeath.RequireAuth())
	aemeath.GET(app, "/notes/{id}", func(c *aemeath.Ctx, in NoteID) (Note, error) {
		var note Note
		err := db.From(c).Where("id = ? AND owner_id = ?", in.ID, session.From(c).Int("user_id")).First(&note).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return note, aemeath.NotFound("note not found")
		}
		return note, err
	}, aemeath.RequireAuth())

	get := func(path string, cookies []*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		for _, ck := range cookies {
			r.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	ann, bob := get("/login/1", nil).Result().Cookies(), get("/login/2", nil).Result().Cookies()
	for _, tc := range []struct {
		path    string
		cookies []*http.Cookie
		want    int
	}{
		{"/notes/1", nil, 401},
		{"/notes/1", ann, 200},
		{"/notes/1", bob, 404},
		{"/only-login/1", bob, 200}, // the hole the guide warns about
	} {
		if got := get(tc.path, tc.cookies).Code; got != tc.want {
			t.Errorf("%s: status %d, want %d", tc.path, got, tc.want)
		}
	}
}

// docs/guide/auth.md, "Passwords": the login of the guide.
func TestDocsPasswordLogin(t *testing.T) {
	type User struct {
		ID           uint
		Email        string
		Name         string
		PasswordHash string
	}
	type LoginIn struct {
		Email    string `json:"email" validate:"required,email"`
		Password string `json:"password" validate:"required,max=72"`
	}
	database, err := sqlite.Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.DB.AutoMigrate(&User{}); err != nil {
		t.Fatal(err)
	}
	hash, err := password.Hash("long-enough")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Create(&User{Email: "ann@example.com", Name: "Ann", PasswordHash: hash}).Error; err != nil {
		t.Fatal(err)
	}
	app := aemeath.New()
	if err := app.RegisterPlugin(database); err != nil {
		t.Fatal(err)
	}
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore()}))
	login := app.Group("/login", aemeath.RateLimiter(5, time.Minute))
	aemeath.POST(login, "/", func(c *aemeath.Ctx, in LoginIn) (string, error) {
		var user User
		if err := db.From(c).Where("email = ?", in.Email).Limit(1).Find(&user).Error; err != nil {
			return "", err
		}
		ok, err := password.Check(user.PasswordHash, in.Password)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", aemeath.Unauthorized("wrong email or password")
		}
		return user.Name, session.From(c).Login(c.Context(), "user_id", user.ID)
	})
	post := func(email, plain string) (int, string) {
		r := httptest.NewRequest("POST", "/login", strings.NewReader(`{"email":"`+email+`","password":"`+plain+`"}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if code, body := post("ann@example.com", "long-enough"); code != 200 || body != `"Ann"` {
		t.Errorf("right password: %d %s", code, body)
	}
	wrongCode, wrong := post("ann@example.com", "something-else")
	noneCode, none := post("bob@example.com", "something-else")
	if wrongCode != 401 || noneCode != 401 || wrong != none {
		t.Errorf("a wrong password (%d %s) and an unknown email (%d %s) must look the same", wrongCode, wrong, noneCode, none)
	}
}

// docs/guide/middleware.md, "Static files": dotfiles are refused, backups are not.
func TestDocsStaticServesBackups(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".env", ".env.bak", "env.bak", "backup.sql"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := aemeath.New()
	app.Static("/public", dir)
	for name, want := range map[string]int{".env": 404, ".env.bak": 404, "env.bak": 200, "backup.sql": 200} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/public/"+name, nil))
		if w.Code != want {
			t.Errorf("%s: status %d, want %d", name, w.Code, want)
		}
	}
}
