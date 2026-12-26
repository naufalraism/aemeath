package aemeath

import (
	"path"
	"strings"
	"sync"
)

// Group is a set of routes that share a path prefix and middlewares.
//
// Register a group's middlewares before creating sub-groups: a sub-group
// takes a snapshot of its parent's middlewares when it is created.
type Group struct {
	app    *App
	prefix string
	mws    []Middleware
	opts   []RouteOption
}

func cleanPrefix(p string) string {
	if strings.Trim(p, "/") == "" {
		return ""
	}
	// Repeated slashes are collapsed: "/api//" used to leave "/api/", which
	// turned the group's "/" route into a catch-all for everything below it.
	return path.Clean("/" + p)
}

// Group creates a route group with a common prefix and optional middlewares.
func (a *App) Group(prefix string, mws ...Middleware) *Group {
	return &Group{
		app:    a,
		prefix: cleanPrefix(prefix),
		mws:    append([]Middleware(nil), mws...),
	}
}

// Group creates a sub-group that inherits this group's prefix and middlewares.
func (g *Group) Group(prefix string, mws ...Middleware) *Group {
	// Copy into a fresh slice so sibling groups never share a backing array.
	combined := make([]Middleware, 0, len(g.mws)+len(mws))
	combined = append(combined, g.mws...)
	combined = append(combined, mws...)
	return &Group{
		app:    g.app,
		prefix: g.prefix + cleanPrefix(prefix),
		mws:    combined,
		opts:   append([]RouteOption(nil), g.opts...),
	}
}

// Options sets route options (for example Tags or RequireAuth) that apply to
// every typed route registered in this group afterwards. RequireAuth applies
// to its plain routes (Handle, EnableDocs, EnableClient) too. Sub-groups
// created later inherit them, and options passed to a single route win.
func (g *Group) Options(opts ...RouteOption) {
	g.opts = append(g.opts, opts...)
}

// Use adds middlewares to the group.
func (g *Group) Use(m ...Middleware) {
	g.app.mustNotBeServing("Group.Use")
	g.mws = append(g.mws, m...)
}

func (g *Group) wrap(h HandlerFunc) HandlerFunc {
	for i := len(g.mws) - 1; i >= 0; i-- {
		h = g.mws[i](h)
	}
	return h
}

// fullPath joins the group prefix and a route path. A path of "/" maps to the
// group prefix itself (an exact match, not a catch-all subtree).
func (g *Group) fullPath(route string) string {
	p := strings.Trim(route, "/")
	if p == "" {
		if g.prefix == "" {
			return "/{$}"
		}
		return g.prefix
	}
	full := path.Clean(g.prefix + "/" + p) // "//x" joins as "/x"
	if strings.HasSuffix(route, "/") {
		full += "/" // a trailing slash keeps its meaning: the subtree below it
	}
	return full
}

// Handle registers a plain route inside the group. It takes RequireAuth, as
// App.Handle does, and gets it from the group's Options too.
func (g *Group) Handle(method, path string, h HandlerFunc, opts ...RouteOption) {
	h = plainOptions(method, g.fullPath(path), h, opts)
	if newRouteConfig(g.opts).secure {
		h = requireAuth(h) // inside the group's middlewares: one of them may log in
	}
	var once sync.Once
	var wrapped HandlerFunc
	g.app.Handle(method, g.fullPath(path), func(c *Ctx) error {
		once.Do(func() { wrapped = g.wrap(h) })
		return wrapped(c)
	})
}
