package aemeath

import (
	"net/http"
	"path"
	"strings"
)

// SPA serves a single-page app (React, Vue, Svelte, ...) built into dir under
// the URL prefix, usually "/". It is Static, except that a page of the app
// that is not a file, such as /tasks/7, gets index.html, and the app draws it.
// With Static, reloading such a page is a 404:
//
//	app.SPA("/", "web/dist")
//
// Only a browser opening a page gets index.html (the request accepts
// text/html). A script, a picture or an API route that does not exist stays a
// 404, so a typing error in a fetch does not come back as HTML.
//
// index.html is sent with Cache-Control: no-cache, so after a deploy browsers
// ask for the new one, which names the new scripts.
func (a *App) SPA(prefix, dir string) {
	files := noListingFS{rootDir(dir)}
	a.serveDir(prefix, spaHandler(files, noSniff(http.FileServer(files))))
}

// assetExt are the endings of files a page loads or a crawler asks for. The
// system's list of types is not used: on some, /user/ann@example.com ends in
// a known one.
var assetExt = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".map": true, ".json": true, ".wasm": true,
	".txt": true, ".xml": true, ".webmanifest": true, ".pdf": true, ".zip": true,
	".ico": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true, ".webp": true, ".avif": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".mp4": true, ".webm": true, ".mp3": true,
}

func spaHandler(files noListingFS, static http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Clean("/" + r.URL.Path)
		if f, err := files.Open(name); err == nil {
			st, err := f.Stat()
			_ = f.Close()
			if err == nil && (st.IsDir() || path.Base(name) == "index.html") {
				w.Header().Set("Cache-Control", "no-cache")
			}
			static.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept")
		if hidden(name) || assetExt[strings.ToLower(path.Ext(name))] || !strings.Contains(r.Header.Get("Accept"), "text/html") {
			static.ServeHTTP(w, r) // 404
			return
		}
		index, err := files.Open("/index.html")
		if err != nil {
			static.ServeHTTP(w, r) // 404: not built yet
			return
		}
		defer func() { _ = index.Close() }()
		st, err := index.Stat()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", st.ModTime(), index)
	})
}
