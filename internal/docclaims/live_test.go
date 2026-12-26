package docclaims

import (
	"bufio"
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/csrf"
	"github.com/naufalraism/aemeath/session"
)

// docs/guide/realtime.md, "Tell every open page that something changed".
type hub struct {
	mu   sync.Mutex
	open map[chan string]string // one channel per open page, and whose page it is
}

func newHub() *hub { return &hub{open: map[chan string]string{}} }

// send tells the pages of one user what changed; "" means everybody.
func (h *hub) send(user, what string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, owner := range h.open {
		if user == "" || user == owner {
			select {
			case ch <- what:
			default: // this page is behind: do not make the others wait for it
				h.drop(ch) // it reconnects and loads everything again
			}
		}
	}
}

// disconnect ends the streams of a user: call it after a logout.
func (h *hub) disconnect(user string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, owner := range h.open {
		if user == owner {
			h.drop(ch)
		}
	}
}

// drop ends one stream; h.mu is held.
func (h *hub) drop(ch chan string) {
	if _, ok := h.open[ch]; ok {
		delete(h.open, ch)
		close(ch)
	}
}

func (h *hub) events(c *aemeath.Ctx) error {
	sse, err := c.SSE()
	if err != nil {
		return err
	}
	ch := make(chan string, 16)
	h.mu.Lock()
	h.open[ch] = session.From(c).String("user")
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.drop(ch); h.mu.Unlock() }()
	for {
		select {
		case <-c.Context().Done(): // the page was closed, or the server is stopping
			return nil
		case what, ok := <-ch:
			if !ok || sse.Send("changed", what) != nil {
				return nil
			}
		}
	}
}

type page struct {
	t      *testing.T
	client *http.Client
	url    string
}

func newPage(t *testing.T, url, user string) *page {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	p := &page{t, &http.Client{Jar: jar}, url}
	if user != "" {
		p.post("/login?user=" + user)
	}
	return p
}

func (p *page) post(path string) {
	p.t.Helper()
	res, err := p.client.Post(p.url+path, "application/json", strings.NewReader("{}"))
	if err != nil {
		p.t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 {
		p.t.Fatalf("%s: %d", path, res.StatusCode)
	}
}

// events opens the stream and returns the lines with data; the channel is
// closed when the server ends the stream.
func (p *page) events(ctx context.Context) (int, <-chan string) {
	p.t.Helper()
	req, _ := http.NewRequestWithContext(ctx, "GET", p.url+"/api/events", nil)
	res, err := p.client.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	out := make(chan string, 64)
	go func() {
		defer close(out)
		defer func() { _ = res.Body.Close() }()
		for s := bufio.NewScanner(res.Body); s.Scan(); {
			if data, ok := strings.CutPrefix(s.Text(), "data: "); ok {
				out <- data
			}
		}
	}()
	return res.StatusCode, out
}

func TestDocsHub(t *testing.T) {
	live := newHub()
	app := aemeath.New()
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}),
		func(next aemeath.HandlerFunc) aemeath.HandlerFunc {
			return func(c *aemeath.Ctx) error {
				if session.From(c).String("user") != "" {
					c.MarkAuthenticated()
				}
				return next(c)
			}
		})
	app.Handle("GET", "/api/events", live.events, aemeath.RequireAuth())
	app.Handle("POST", "/login", func(c *aemeath.Ctx) error {
		return session.From(c).Login(c.Context(), "user", c.R.URL.Query().Get("user"))
	})
	app.Handle("POST", "/logout", func(c *aemeath.Ctx) error {
		user := session.From(c).String("user")
		session.From(c).Destroy()
		live.disconnect(user)
		return nil
	})
	server := httptest.NewServer(app)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	waitOpen := func(n int) {
		t.Helper()
		for ; ; time.Sleep(time.Millisecond) {
			live.mu.Lock()
			got := len(live.open)
			live.mu.Unlock()
			if got == n {
				return
			}
			if ctx.Err() != nil {
				t.Fatalf("%d open streams, want %d", got, n)
			}
		}
	}

	if code, _ := newPage(t, server.URL, "").events(ctx); code != 401 {
		t.Fatalf("a page without a login: %d, want 401", code)
	}
	annPage, bobPage := newPage(t, server.URL, "ann"), newPage(t, server.URL, "bob")
	_, ann := annPage.events(ctx)
	bobCtx, bobLeaves := context.WithCancel(ctx)
	_, bob := bobPage.events(bobCtx)
	waitOpen(2)

	live.send("bob", "private")
	live.send("", "tasks")
	if got := <-ann; got != `"tasks"` {
		t.Errorf("ann got %s, want only what is for everybody", got)
	}
	if got := <-bob; got != `"private"` {
		t.Errorf("bob got %s first", got)
	}
	annPage.post("/logout")
	if got, open := <-ann; open {
		t.Errorf("after the logout the stream still sent %s", got)
	}
	if code, _ := annPage.events(ctx); code != 401 {
		t.Errorf("reconnecting after the logout: %d, want 401", code)
	}
	waitOpen(1)
	bobLeaves()
	waitOpen(0)

	// A page that does not read is dropped and does not hold the others up.
	slow := make(chan string, 1)
	live.mu.Lock()
	live.open[slow] = "slow"
	live.mu.Unlock()
	live.send("", "a")
	live.send("", "b")
	waitOpen(0)
}

// docs/guide/auth.md, "CSRF": after a restart a page's token is old, and a
// new one makes the login work.
func TestDocsTokenAfterRestart(t *testing.T) {
	var app *aemeath.App
	start := func() {
		app = aemeath.New()
		app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), Insecure: true}), csrf.Middleware(csrf.Config{}))
		app.Handle("GET", "/csrf", func(c *aemeath.Ctx) error { return c.Text(200, csrf.Token(c)) })
		app.Handle("POST", "/login", func(c *aemeath.Ctx) error { return session.From(c).Login(c.Context(), "user", "ann") })
	}
	start()
	cookies := map[string]*http.Cookie{}
	do := func(method, path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		for _, ck := range cookies {
			r.AddCookie(ck)
		}
		r.Header.Set("X-CSRF-Token", token)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		for _, ck := range w.Result().Cookies() {
			cookies[ck.Name] = ck
		}
		return w
	}
	token := do("GET", "/csrf", "").Body.String()
	start() // the server restarts, the page stays open
	if w := do("POST", "/login", token); w.Code != 403 || !strings.Contains(w.Body.String(), "csrf: missing or invalid token") {
		t.Fatalf("old token: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/login", do("GET", "/csrf", "").Body.String()); w.Code != 200 {
		t.Fatalf("new token: %d %s", w.Code, w.Body)
	}
}

// docs/guide/middleware.md: behind Vite's proxy on your own computer, trusting
// only that computer gives each phone its own limit, also when it makes
// addresses up. With PrivateNetworks a phone on the Wi-Fi gets past the limit.
func TestDocsViteProxyAddress(t *testing.T) {
	second := func(forwarded [2]string, trusted ...string) int {
		app := aemeath.New()
		app.Use(aemeath.RealIP(trusted...), aemeath.RateLimiter(1, time.Minute))
		app.Handle("GET", "/", func(c *aemeath.Ctx) error { return nil })
		code := 0
		for _, address := range forwarded {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = "127.0.0.1:5000"
			r.Header.Set("X-Forwarded-For", address)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			code = w.Code
		}
		return code
	}
	phones := [2]string{"192.168.1.20", "192.168.1.21"}
	forged := [2]string{"10.0.0.1, 192.168.1.20", "10.0.0.2, 192.168.1.20"} // the proxy adds the real one at the end
	if code := second(phones, "127.0.0.1", "::1"); code != 200 {
		t.Errorf("the second phone: %d, want its own limit", code)
	}
	if code := second(forged, "127.0.0.1", "::1"); code != 429 {
		t.Errorf("one phone with made-up addresses: %d, want 429", code)
	}
	if code := second(forged, aemeath.PrivateNetworks()...); code != 200 {
		t.Errorf("with PrivateNetworks: %d; the warning in the guide is out of date", code)
	}
}
