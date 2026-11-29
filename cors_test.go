package aemeath_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

func TestCORSMiddleware(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.CORS())

	app.Handle("GET", "/test", func(c *aemeath.Ctx) error {
		return c.JSON(200, map[string]string{"ok": "yes"})
	})

	// 1. Preflight (OPTIONS)
	req := httptest.NewRequest("OPTIONS", "/test", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "GET")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("preflight allow-origin = %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 2. Regular request with an Origin header
	req = httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("request allow-origin = %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

// Only a preflight (OPTIONS with Access-Control-Request-Method) is answered
// by CORS itself. A plain OPTIONS request from an allowed origin used to be
// answered 204 too, so an OPTIONS handler of the app never ran.
func TestCORSLeavesAPlainOptionsRequestToTheHandler(t *testing.T) {
	app := aemeath.New()
	app.Use(aemeath.CORS(aemeath.CORSConfig{AllowOrigins: []string{"https://app.example.com"}}))
	app.Handle("OPTIONS", "/files", func(c *aemeath.Ctx) error {
		c.W.Header().Set("Allow", "GET, PUT, OPTIONS")
		return c.JSON(200, map[string]string{"from": "handler"})
	})

	req := httptest.NewRequest("OPTIONS", "/files", nil)
	req.Header.Set("Origin", "https://app.example.com")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Allow") != "GET, PUT, OPTIONS" {
		t.Errorf("plain OPTIONS: %d %q, want the handler's 200", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Error("the handler's response lacks the CORS headers")
	}
	if rec.Header().Get("Access-Control-Allow-Methods") != "" {
		t.Error("a plain OPTIONS got the preflight headers")
	}

	// Neither is any other method that happens to carry the header.
	app.Handle("GET", "/files", func(c *aemeath.Ctx) error { return c.JSON(200, "list") })
	get := httptest.NewRequest("GET", "/files", nil)
	get.Header.Set("Origin", "https://app.example.com")
	get.Header.Set("Access-Control-Request-Method", "PUT")
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, get)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "list") {
		t.Errorf("GET with Access-Control-Request-Method: %d %q, want the handler's 200", rec.Code, rec.Body.String())
	}

	// A real preflight is still answered by CORS.
	req.Header.Set("Access-Control-Request-Method", "PUT")
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Methods") == "" {
		t.Errorf("preflight: %d, Allow-Methods %q", rec.Code, rec.Header().Get("Access-Control-Allow-Methods"))
	}
}
