package aemeath

import (
	"fmt"
	"path"
	"strings"
	"sync"
)

// Group is a set of routes that share a path prefix and middlewares.
//
// Register a group's middlewares and options before creating sub-groups: a
// sub-group copies them when it is created, and changing them later panics.
type Group struct {
	app    *App
	prefix string
	mws    []Middleware
	opts   []RouteOption

	hasRoutes, hasGroups bool // Options and Use panic when they come too late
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
	g.hasGroups = true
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
//
// Call it before the group has routes or sub-groups; it panics afterwards.
// Those would not get the options, so a RequireAuth written one line too low
// would leave them open without a word.
func (g *Group) Options(opts ...RouteOption) {
	if g.hasRoutes || g.hasGroups {
		panic(fmt.Sprintf("aemeath: group %q: call Options before the group's routes and sub-groups; the ones registered already would not get the options (with RequireAuth they would stay open)", g.prefix))
	}
	g.opts = append(g.opts, opts...)
}

// Use adds middlewares to the group, for its earlier routes too. Call it
// before the group has sub-groups: they copy the middlewares when they are
// made, so it panics afterwards.
func (g *Group) Use(m ...Middleware) {
	g.app.mustNotBeServing("Group.Use")
	if g.hasGroups {
		panic(fmt.Sprintf("aemeath: group %q: call Use before its sub-groups; the ones made already would not get the middleware (a login check would not protect them)", g.prefix))
	}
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
	g.hasRoutes = true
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
