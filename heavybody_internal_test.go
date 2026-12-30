package aemeath

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestGrowthOf(t *testing.T) {
	if strconv.IntSize == 32 {
		t.Skip("the sizes are those of 64 bits")
	}
	type big struct{ A [100]int64 }
	type tree struct {
		Name string
		Kids []tree
	}
	type loop struct{ Next *loop }
	size := int64(reflect.TypeFor[tree]().Size())
	for _, tt := range []struct {
		in   any
		want growth
	}{
		{struct{ Name string }{}, growth{}},
		{struct{ Raw []byte }{}, growth{}},
		{struct{ IDs []int64 }{}, growth{8, 0}},
		{struct{ L []big }{}, growth{800, 0}},
		{struct{ L []*big }{}, growth{808, 800}},
		{struct{ L []struct{ P *big } }{}, growth{8, 800}},
		{struct{ L [][]big }{}, growth{800, 0}},
		{struct{ M map[string]big }{}, growth{8, 816}},
		{struct{ P *struct{ L []big } }{}, growth{800, 24}},
		{struct{ X any }{}, growth{anySize, anySize}},
		{tree{}, growth{size, 0}},
		{loop{}, growth{0, 8}},
		{[]big{}, growth{800, 0}},
	} {
		if got := growthOf(reflect.TypeOf(tt.in)); got != tt.want {
			t.Errorf("%T: %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestCountValues(t *testing.T) {
	for _, tt := range []struct {
		body                  string
		opened, listed, named int
	}{
		{``, 0, 0, 0},
		{`{}`, 1, 0, 0},
		{`[{},{}]`, 3, 0, 0},
		{`[1,null,"a"]`, 1, 3, 0},
		{`{"a":1,"b":[2,3],"c":null}`, 2, 2, 2},
		{`{"a":"]}[{,\\\",","b":"\\\\"}`, 1, 0, 2},
		{` [ 1 , { "a" : [ ] } ] `, 3, 1, 0},
		{`]],"x`, 0, 0, 0}, // not JSON
		{`1,2`, 0, 0, 1},   // nor this
	} {
		if o, l, n := countValues([]byte(tt.body)); o != tt.opened || l != tt.listed || n != tt.named {
			t.Errorf("%s: %d %d %d", tt.body, o, l, n)
		}
	}
	if o, _, _ := countValues([]byte(strings.Repeat("[", 3*maxJSONDepth))); o != 3*maxJSONDepth {
		t.Errorf("deeper than JSON may be: %d", o)
	}
}

// Whatever the type and the body: one that does not wait takes little, and
// what is expected of one that waits is not far below what it takes.
func TestDecodedSizeIsNotFarOff(t *testing.T) {
	type big struct{ A [100]int64 }
	type wide struct {
		A, B, C, D, E, F *big
		S                string
		L                []big
		M                map[string]big
		X                any
	}
	type tree struct {
		R []tree
		P *tree
		A [60]int64
	}
	types := []any{[]big{}, []*big{}, []wide{}, map[string]big{}, map[string]*wide{}, tree{}, []tree{}, wide{}, []any{}, []int64{}, []string{}, map[string]int{}, [][]big{}}
	list := func(s string) string {
		return "[" + strings.TrimSuffix(strings.Repeat(s+",", 400_000/(len(s)+1)), ",") + "]"
	}
	keys := func(v string) string {
		var b strings.Builder
		for i := 0; b.Len() < 400_000; i++ {
			fmt.Fprintf(&b, `,"%x":%s`, i, v)
		}
		return "{" + b.String()[1:] + "}"
	}
	deep := strings.Repeat(`{"R":[`, 4900) + strings.Repeat(`]}`, 4900)
	left := strings.Repeat(`{"P":`, 9000) + "null" + strings.Repeat(`}`, 9000)
	all := `{"A":{},"B":0,"C":{},"D":"","E":[],"F":{}}`
	bodies := []string{
		list("{}"), list("null"), list("0"), list(`""`), list("[]"), list("[{}]"), list("[0,0]"), list(all),
		list(`{"L":[{}],"M":{"":{}},"X":[[]]}`), list(`{"M":{"a":0,"b":0}}`),
		keys("{}"), keys("0"), keys("null"), keys("[]"), keys(all),
		list(deep), deep, list(left), left, `{"R":` + list("{}") + `}`, `{"L":` + list("0") + `}`, `{"M":` + keys("0") + `}`, `{"X":` + list("[]") + `}`,
	}
	for _, v := range types {
		typ := reflect.TypeOf(v)
		for _, body := range bodies {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_ = json.Unmarshal([]byte(body), reflect.New(typ).Interface())
			runtime.ReadMemStats(&after)
			took := int64(after.TotalAlloc - before.TotalAlloc)
			size := decodedSize([]byte(body), growthOf(typ))
			// A list grows by copying, which takes a few times its size.
			if limit := 6 * max(size, heavyBody, heavyGrowth*int64(len(body))); took > limit {
				t.Errorf("%v from %.40s: took %d MB, expected %d MB", typ, body, took>>20, size>>20)
			}
		}
	}
}

// A body whose size is in what the client sent never waits, however long.
func TestOrdinaryBodiesDoNotWait(t *testing.T) {
	type row struct {
		SKU   string  `json:"sku"`
		Qty   int     `json:"qty"`
		Price float64 `json:"price"`
		Note  *string `json:"note"`
		Tags  []string
	}
	body := `[` + strings.TrimSuffix(strings.Repeat(`{"sku":"ABC-1","qty":2,"price":10.5,"note":"ok","Tags":["a","b"]},`, 300_000), ",") + `]`
	if size := decodedSize([]byte(body), growthOf(reflect.TypeFor[[]row]())); size != 0 {
		t.Errorf("%d MB of rows wait: %d MB", len(body)>>20, size>>20)
	}
}

// Heavy bodies are decoded a few at a time, all of them are answered, and
// a light one does not wait for them.
func TestHeavyBodiesTakeTurns(t *testing.T) {
	type item struct{ A [100]int64 }
	var inside atomic.Int64
	type input struct {
		Items []item `json:"items"`
	}
	app := New()
	POST(app, "/", func(_ *Ctx, in input) (int, error) { return len(in.Items), nil })
	heavy := `{"items":[` + strings.TrimSuffix(strings.Repeat("{},", 50_000), ",") + `]}` // 40 MB
	send := func(body string) (int, string) {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}

	giveBack, err := heavyBodies.take(t.Context(), decodeRoom)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if code, body := send(heavy); code != http.StatusOK || body != "50000" {
				t.Errorf("a heavy body: %d %.80s", code, body)
			}
			inside.Add(1)
		})
	}
	for {
		heavyBodies.mu.Lock()
		n := len(heavyBodies.waiting)
		heavyBodies.mu.Unlock()
		if n == 6 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if code, body := send(`{"items":[{},{}]}`); code != http.StatusOK || body != "2" {
		t.Errorf("a light body: %d %s", code, body)
	}
	if inside.Load() != 0 {
		t.Error("a heavy body did not wait")
	}
	giveBack()
	wg.Wait()
	// Neither an invalid body nor a refused one keeps its room.
	send(heavy[:len(heavy)-2])
	send(strings.Replace(heavy, "{}", `"x"`, 1))
	if heavyBodies.free != decodeRoom || len(heavyBodies.waiting) != 0 {
		t.Errorf("free %d, waiting %d", heavyBodies.free, len(heavyBodies.waiting))
	}
}

func TestRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &room{free: decodeRoom}
		all, _ := r.take(t.Context(), 100*decodeRoom) // more than there is: takes all
		if r.free != 0 {
			t.Fatalf("free: %d", r.free)
		}
		ctx, cancel := context.WithCancel(t.Context())
		var order []string
		var mu sync.Mutex
		wait := func(name string, ctx context.Context, n int64) {
			go func() {
				back, err := r.take(ctx, n)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					order = append(order, name+" left")
					return
				}
				order = append(order, name)
				back()
			}()
			synctest.Wait()
		}
		wait("a", ctx, decodeRoom)
		wait("b", t.Context(), 10)
		cancel()
		synctest.Wait()
		wait("c", t.Context(), 10)
		if len(order) != 1 || order[0] != "a left" {
			t.Fatalf("while all is taken: %v", order)
		}
		all()
		synctest.Wait()
		if len(order) != 3 || r.free != decodeRoom || len(r.waiting) != 0 {
			t.Errorf("%v, free %d, waiting %d", order, r.free, len(r.waiting))
		}

		// One that waits at the front keeps later ones behind it, and its
		// leaving lets them in at once.
		half, _ := r.take(t.Context(), decodeRoom/2)
		ctx, cancel = context.WithCancel(t.Context())
		order = nil
		wait("big", ctx, decodeRoom)
		wait("small", t.Context(), 10)
		if len(order) != 0 {
			t.Errorf("a later one went first: %v", order)
		}
		cancel()
		synctest.Wait()
		if len(order) != 2 {
			t.Errorf("after the big one left: %v", order)
		}
		half()
		if r.free != decodeRoom {
			t.Errorf("free: %d", r.free)
		}
	})
}

// Whoever gives up takes nothing along: not the place of another one, and not
// the room it was given in the same moment.
func TestRoomOfOneThatLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &room{free: decodeRoom}
		back, _ := r.take(t.Context(), decodeRoom)
		first := make(chan func(), 1)
		go func() { got, _ := r.take(t.Context(), 10); first <- got }()
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		go func() { _, _ = r.take(ctx, decodeRoom) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if len(first) != 0 || len(r.waiting) != 1 || r.waiting[0].n != 10 || r.free != 0 {
			t.Fatalf("after the second left: %d waiting, free %d", len(r.waiting), r.free)
		}
		back()
		(<-first)()
		back, _ = r.take(t.Context(), decodeRoom)
		go func() { got, _ := r.take(t.Context(), decodeRoom); first <- got }()
		synctest.Wait()
		back() // exactly what the next one waits for
		synctest.Wait()
		if len(first) != 1 {
			t.Fatal("one that needs all the room waits although all is free")
		}
		(<-first)()
		for range 200 {
			back, _ := r.take(t.Context(), decodeRoom)
			ctx, cancel := context.WithCancel(t.Context())
			go func() {
				if got, err := r.take(ctx, decodeRoom); err == nil {
					got()
				}
			}()
			synctest.Wait()
			cancel()
			back() // before the one that leaves is out of the queue, most times
			synctest.Wait()
			if r.free != decodeRoom || len(r.waiting) != 0 {
				t.Fatalf("free %d, waiting %d", r.free, len(r.waiting))
			}
		}
	})
}

// A body with rules may be decoded a second time, into an any: that counts,
// also when its own type is small. And one whose client left while it waited
// is not handled any more.
func TestABodyThatIsDecodedTwiceCountsTwice(t *testing.T) {
	type small struct {
		L []struct{ A int8 } `json:"l"`
	}
	type ruled struct {
		L []struct{ A int8 } `json:"l" validate:"max=1000000"`
	}
	app := New()
	app.SetLogger(slog.New(slog.DiscardHandler))
	handled := 0
	POST(app, "/small", func(*Ctx, small) (string, error) { handled++; return "", nil })
	POST(app, "/ruled", func(*Ctx, ruled) (string, error) { handled++; return "", nil })
	back, err := heavyBodies.take(t.Context(), decodeRoom)
	if err != nil {
		t.Fatal(err)
	}
	defer back()
	body := `{"l":[` + strings.TrimSuffix(strings.Repeat("{},", 200_000), ",") + `]}`
	for path, want := range map[string]int{"/small": 1, "/ruled": 0} {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		handled = 0
		r := httptest.NewRequest("POST", path, strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if handled != want || (want == 0) != (w.Code >= 400) {
			t.Errorf("%s: handled %d times, want %d; %d %s", path, handled, want, w.Code, w.Body)
		}
	}
}
