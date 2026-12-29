package aemeath

import (
	"context"
	"reflect"
	"sync"
)

// A JSON body can be small and what it decodes into large: "{}," is three
// bytes, and an element of a list of structs may take hundreds. A body of
// 1 MiB made 380 MB of a list of orders, and eight of them at once 1.4 GB,
// before a rule such as max=100 could refuse it. So bodies that could grow
// that much are decoded and validated a few at a time: they wait for room, and
// none is refused. Others, which is nearly all of them, never wait.

const (
	// heavyBody is the size, as estimated by decodedSize, from which a body
	// may wait for room.
	heavyBody = 8 << 20
	// heavyGrowth is how many times its own size a heavy body grows. One that
	// takes memory in proportion to what the client sent never waits.
	heavyGrowth = 8
	// decodeRoom is how much heavy bodies take together. A body that alone is
	// estimated above it takes all of it.
	decodeRoom = 64 << 20
)

// growth says what one JSON value can take when it is decoded into a type:
// the most of any value in a list (element), and of any in a map or behind a
// pointer (field).
type growth struct{ element, field int64 }

// decodedSize estimates what the values of a body take when it is decoded. It
// is 0 for a body that is not heavy.
func decodedSize(body []byte, g growth) int64 {
	least := max(heavyBody, heavyGrowth*int64(len(body)))
	largest := max(g.element, g.field)
	if largest == 0 || int64(len(body))*largest < least {
		return 0 // most bodies: nothing to count
	}
	opened, listed, named := countValues(body)
	if size := int64(opened)*largest + int64(listed)*g.element + int64(named)*g.field; size >= least {
		return size
	}
	return 0
}

// countValues counts what decoding may allocate for: the objects and lists,
// and the other values, in lists and in objects. A value of the wrong type
// counts too: encoding/json reads on after it.
func countValues(body []byte) (opened, listed, named int) {
	var lists []bool // of the open brackets, whether each is a list
	value := false   // there is a value here that is not counted yet
	count := func() {
		switch {
		case !value:
		case len(lists) > 0 && lists[len(lists)-1]:
			listed++
		default:
			named++
		}
		value = false
	}
	for i := 0; i < len(body); i++ {
		switch c := body[i]; c {
		case '{', '[':
			opened++
			value = false
			if len(lists) < maxJSONDepth {
				lists = append(lists, c == '[')
			}
		case '}', ']':
			count()
			if len(lists) > 0 {
				lists = lists[:len(lists)-1]
			}
		case ',':
			count()
		case ' ', '\t', '\r', '\n', ':':
		default:
			value = true
			if c == '"' {
				for i++; i < len(body) && body[i] != '"'; i++ {
					if body[i] == '\\' {
						i++
					}
				}
			}
		}
	}
	return opened, listed, named
}

// maxJSONDepth is how deep encoding/json reads; deeper bodies are refused.
const maxJSONDepth = 10_000

// growthOf returns the growth of a type.
func growthOf(t reflect.Type) growth {
	var g growth
	g.add(t, map[reflect.Type]bool{})
	return g
}

func (g *growth) add(t reflect.Type, seen map[reflect.Type]bool) {
	if seen[t] || isBytes(t) {
		return
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Interface: // may hold lists and objects of its own
		g.element, g.field = max(g.element, anySize), max(g.field, anySize)
	case reflect.Pointer:
		g.field = max(g.field, withTarget(t.Elem()))
		g.add(t.Elem(), seen)
	case reflect.Map:
		g.field = max(g.field, int64(t.Key().Size())+withTarget(t.Elem()))
		g.add(t.Elem(), seen)
	case reflect.Slice, reflect.Array:
		g.element = max(g.element, withTarget(t.Elem()))
		g.add(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			g.add(t.Field(i).Type, seen)
		}
	}
}

// withTarget is the size of a value of type t and, for a pointer, of what it
// points to: any value but null makes both.
func withTarget(t reflect.Type) int64 {
	size := int64(t.Size())
	if t.Kind() == reflect.Pointer {
		size += int64(t.Elem().Size())
	}
	return size
}

// anySize is about what {} takes in an any: the interface and an empty map.
const anySize = 64

// room is a semaphore that callers take different amounts of, in the order
// they came.
type room struct {
	mu      sync.Mutex
	free    int64
	waiting []*roomWait
}

type roomWait struct {
	n     int64
	ready chan struct{}
}

var heavyBodies = &room{free: decodeRoom}

// take waits until there is room for n and returns the function that gives it
// back, or the error of ctx.
func (r *room) take(ctx context.Context, n int64) (func(), error) {
	n = min(n, decodeRoom)
	r.mu.Lock()
	if len(r.waiting) == 0 && r.free >= n {
		r.free -= n
		r.mu.Unlock()
		return func() { r.give(n) }, nil
	}
	w := &roomWait{n: n, ready: make(chan struct{})}
	r.waiting = append(r.waiting, w)
	r.mu.Unlock()
	select {
	case <-w.ready:
		return func() { r.give(n) }, nil
	case <-ctx.Done():
	}
	r.mu.Lock()
	for i, other := range r.waiting {
		if other == w {
			r.waiting = append(r.waiting[:i], r.waiting[i+1:]...)
			r.mu.Unlock()
			r.give(0) // whoever waited behind this one may fit now
			return nil, ctx.Err()
		}
	}
	r.mu.Unlock()
	r.give(n) // it got the room at the same moment
	return nil, ctx.Err()
}

func (r *room) give(n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.free += n
	for len(r.waiting) > 0 && r.free >= r.waiting[0].n {
		w := r.waiting[0]
		r.waiting = r.waiting[1:]
		r.free -= w.n
		close(w.ready)
	}
}
