package cache

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/naufalraism/aemeath/internal/exactjson"
)

// SessionStore keeps sessions in Redis, so they survive restarts and are shared
// by every instance of your application. It implements session.Store.
//
// Values are stored as JSON, so numbers read back as float64 (whole ones
// over 2^53 as int64); session.Int handles that. Store only JSON-friendly values (strings, numbers, bools, maps, slices).
type SessionStore struct {
	client *redis.Client
	prefix string
	turns  turns
}

// NewSessionStore creates a store that keys sessions as prefix+id (default prefix "sess:").
func NewSessionStore(p *Plugin, prefix string) *SessionStore {
	if prefix == "" {
		prefix = "sess:"
	}
	return &SessionStore{client: p.Client, prefix: prefix}
}

// Load implements session.Store.
func (s *SessionStore) Load(ctx context.Context, id string) (map[string]any, bool, error) {
	raw, err := s.client.Get(ctx, s.prefix+id).Bytes()
	if err == redis.Nil {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	data, err := exactjson.Object(raw)
	if err != nil {
		return nil, false, nil // a corrupt entry counts as no session
	}
	return data, true, nil
}

// Save implements session.Store.
func (s *SessionStore) Save(ctx context.Context, id string, data map[string]any, ttl time.Duration) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return s.client.Set(ctx, s.prefix+id, raw, ttl).Err()
}

// Update implements session.Updater with SET ... XX: it saves only a
// session that is still stored, in one command.
func (s *SessionStore) Update(ctx context.Context, id string, data map[string]any, ttl time.Duration) (bool, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return false, err
	}
	return s.client.SetXX(ctx, s.prefix+id, raw, ttl).Result()
}

// saveIfSame stores a session only when it still is what was read before:
// 1 stored, 0 changed by another request, -1 not stored any more.
const saveIfSame = `local now = redis.call("GET", KEYS[1])
if not now then return -1 end
if now ~= ARGV[1] then return 0 end
redis.call("SET", KEYS[1], ARGV[2], "PX", ARGV[3])
return 1`

// modifyTries is how often Modify starts again when another server saves the
// same session first. The requests of this server take turns.
const modifyTries = 100

// turns lets the requests of one session go one after the other.
type turns struct {
	mu sync.Mutex
	m  map[string]*turn
}

type turn struct {
	free chan struct{} // holds one value while nobody has the turn
	n    int           // how many have it or wait for it
}

// turnWait is how long a request waits for its turn. One that waited longer
// goes on without: Redis does not answer then, and requests that wait for it
// one after the other would take as many times longer.
const turnWait = 2 * time.Second

// take waits for the turn of key and returns the function that passes it on.
func (t *turns) take(ctx context.Context, key string) (func(), error) {
	t.mu.Lock()
	if t.m == nil {
		t.m = map[string]*turn{}
	}
	e := t.m[key]
	if e == nil {
		e = &turn{free: make(chan struct{}, 1)}
		e.free <- struct{}{}
		t.m[key] = e
	}
	e.n++
	t.mu.Unlock()
	leave := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if e.n--; e.n == 0 {
			delete(t.m, key)
		}
	}
	select {
	case <-e.free:
		return func() { e.free <- struct{}{}; leave() }, nil
	case <-time.After(turnWait):
		leave()
		return func() {}, nil
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}

// Modify implements session.Modifier: it reads the session, and stores it with
// the change only if nobody stored another one in between; else it starts
// again. A server that does not allow scripts gets Update instead, which can
// undo the change of a request that finishes in the same moment.
func (s *SessionStore) Modify(ctx context.Context, id string, change func(data map[string]any), ttl time.Duration) (bool, error) {
	key := s.prefix + id
	pass, err := s.turns.take(ctx, key)
	if err != nil {
		return false, err
	}
	defer pass()
	for try := 1; ; try++ {
		old, err := s.client.Get(ctx, key).Bytes()
		if err == redis.Nil {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		data, err := exactjson.Object(old)
		if err != nil {
			return false, nil // a corrupt entry counts as no session
		}
		if data == nil {
			data = map[string]any{} // saved without data
		}
		change(data)
		raw, err := json.Marshal(data)
		if err != nil {
			return false, err
		}
		n, err := s.client.Eval(ctx, saveIfSame, []string{key}, old, raw, max(ttl.Milliseconds(), 1)).Int()
		if refused := redis.Error(nil); errors.As(err, &refused) {
			return s.Update(ctx, id, data, ttl)
		}
		if err != nil {
			return false, err
		}
		if n != 0 {
			return n == 1, nil
		}
		if try == modifyTries {
			return false, errors.New("cache: the session is changed by others all the time")
		}
		select { // the more often it lost, the longer it stays out of the way
		case <-time.After(rand.N(time.Duration(min(try, 20)) * time.Millisecond)):
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
}

// Delete implements session.Store.
func (s *SessionStore) Delete(ctx context.Context, id string) error {
	return s.client.Del(ctx, s.prefix+id).Err()
}
