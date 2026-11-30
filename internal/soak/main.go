// Command soak runs an Aemeath server under steady, mixed load for a long
// time (1 to 2 hours) and records, once a minute, what would show a leak:
// the live heap after a garbage collection, the number of goroutines, and
// (on Linux) open file descriptors. A server without leaks levels off after
// the warm-up; one with a leak keeps climbing.
//
//	go run ./internal/soak -duration 90m -out soak.csv
//
// It ends with "RESULT: PASS" or "RESULT: FAIL" (exit status 1).
//
// Sessions live 2 minutes, so the first minutes fill the session store: the
// verdict ignores the first third of the run.
//
// The load mixes the paths most likely to leak: new sessions (memory store,
// short TTL so old ones expire), CSRF tokens, typed JSON with validation
// errors, gzip responses, panics that Recover turns into 500, rate-limited
// clients, metrics and tracing (to a local collector), background jobs,
// WebSocket connections opened and closed, and clients that give up in the
// middle of a request.
package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/csrf"
	"github.com/naufalraism/aemeath/jobs"
	"github.com/naufalraism/aemeath/metrics"
	"github.com/naufalraism/aemeath/session"
	"github.com/naufalraism/aemeath/tracing"
	"github.com/naufalraism/aemeath/ws"
)

type itemIn struct {
	Name  string   `json:"name" validate:"required,min=2,max=40"`
	Price int64    `json:"price" validate:"gte=0,lte=1000000"`
	Tags  []string `json:"tags" validate:"max=5"`
}

type itemOut struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Price int64  `json:"price"`
	Blob  string `json:"blob"`
}

func server(collector string, done *atomic.Int64) (*aemeath.App, *jobs.Runner, *tracing.Tracer) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	app := aemeath.New()
	app.SetLogger(quiet)
	reg := metrics.New()
	tr := tracing.New(tracing.Config{ServiceName: "soak", Endpoint: collector, Logger: quiet})
	runner := jobs.New()
	runner.Start()
	app.Use(aemeath.SlogLogger(quiet), aemeath.Recover(), aemeath.RequestID(), aemeath.SecurityHeaders(), reg.Middleware(), tr.Middleware(), aemeath.Gzip())
	app.Use(session.Middleware(session.Config{Store: session.NewMemoryStore(), TTL: 2 * time.Minute, Insecure: true}))
	// CSRF guards the browser pages; /items is a JSON API for clients without
	// a session cookie, as in a real app (behind CSRF every POST was a 403,
	// so binding, validation and jobs never ran).
	web := app.Group("/web", csrf.Middleware(csrf.Config{}))
	app.Handle("GET", "/metrics", func(c *aemeath.Ctx) error { return c.Text(200, reg.Render()) })

	var id atomic.Int64
	aemeath.POST(app, "/items", func(c *aemeath.Ctx, in itemIn) (itemOut, error) {
		_ = runner.Enqueue(jobs.Func(func(ctx context.Context) error { done.Add(1); return nil }))
		return itemOut{ID: id.Add(1), Name: in.Name, Price: in.Price, Blob: string(bytes.Repeat([]byte("x"), 4096))}, nil
	})
	web.Handle("GET", "/page", func(c *aemeath.Ctx) error {
		session.From(c).Set("visits", session.From(c).Int("visits")+1)
		return c.Text(200, csrf.Token(c))
	})
	app.Handle("GET", "/boom", func(c *aemeath.Ctx) error { panic("soak: planned panic") })
	app.Handle("GET", "/slow", func(c *aemeath.Ctx) error {
		select {
		case <-time.After(2 * time.Second):
			return c.Text(200, "late")
		case <-c.Context().Done():
			return nil
		}
	})
	limited := app.Group("/limited", aemeath.RateLimiter(5, time.Second))
	limited.Handle("GET", "/x", func(c *aemeath.Ctx) error { return c.Text(200, "ok") })
	app.Handle("GET", "/ws", func(c *aemeath.Ctx) error {
		conn, err := ws.Upgrade(c)
		if err != nil {
			return nil
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			typ, msg, err := conn.Read(c.Context())
			if err != nil {
				return nil
			}
			if err := conn.Write(c.Context(), typ, msg); err != nil {
				return nil
			}
		}
	})
	return app, runner, tr
}

// quiet stops the load while a sample is taken: each client holds a read
// lock for one request, and the sampler takes the write lock. Measured in
// the middle of the load, the live heap includes whatever the requests in
// flight hold (a gzip writer is about 1 MB), which swings a sample by 10 MB
// and once read as a leak.
var quiet sync.RWMutex

func load(ctx context.Context, base string, workers int, reqs *atomic.Int64) {
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewPCG(uint64(w), 99))
			client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 4}, Timeout: 10 * time.Second}
			defer client.CloseIdleConnections()
			for ctx.Err() == nil {
				quiet.RLock()
				reqs.Add(1)
				switch k := r.IntN(100); {
				case k < 35:
					body := `{"name":"item` + strconv.Itoa(r.IntN(1000)) + `","price":` + strconv.Itoa(r.IntN(2000000)-100) + `,"tags":["a","b"]}`
					req, _ := http.NewRequestWithContext(ctx, "POST", base+"/items", bytes.NewBufferString(body))
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Accept-Encoding", "gzip")
					req.Header.Set("Origin", base)
					do(client, req)
				case k < 60:
					req, _ := http.NewRequestWithContext(ctx, "GET", base+"/web/page", nil) // new session each time
					do(client, req)
				case k < 65:
					req, _ := http.NewRequestWithContext(ctx, "GET", base+"/boom", nil)
					do(client, req)
				case k < 75:
					req, _ := http.NewRequestWithContext(ctx, "GET", base+"/limited/x", nil)
					do(client, req)
				case k < 80:
					req, _ := http.NewRequestWithContext(ctx, "GET", base+"/metrics", nil)
					do(client, req)
				case k < 85:
					cctx, cancel := context.WithTimeout(ctx, time.Duration(50+r.IntN(200))*time.Millisecond)
					req, _ := http.NewRequestWithContext(cctx, "GET", base+"/slow", nil) // gives up early
					do(client, req)
					cancel()
				case k < 90:
					req, _ := http.NewRequestWithContext(ctx, "GET", base+"/missing/"+strconv.Itoa(r.IntN(1e6)), nil)
					do(client, req)
				default:
					cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
					conn, _, err := websocket.Dial(cctx, "ws"+base[len("http"):]+"/ws", nil)
					if err == nil {
						for range 3 {
							_ = conn.Write(cctx, websocket.MessageText, []byte("ping"))
							_, _, _ = conn.Read(cctx)
						}
						_ = conn.Close(websocket.StatusNormalClosure, "")
					}
					cancel()
				}
				quiet.RUnlock()
			}
		}()
	}
	wg.Wait()
}

func do(c *http.Client, req *http.Request) {
	res, err := c.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
}

func openFiles() int {
	if runtime.GOOS != "linux" {
		return -1
	}
	es, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	return len(es)
}

func main() {
	duration := flag.Duration("duration", 90*time.Minute, "how long to run")
	every := flag.Duration("every", time.Minute, "how often to record")
	workers := flag.Int("workers", 16, "concurrent clients")
	out := flag.String("out", "soak.csv", "CSV file for the samples")
	flag.Parse()

	collector := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
	})}
	cl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go func() { _ = collector.Serve(cl) }()

	var jobsDone atomic.Int64
	app, runner, tr := server("http://"+cl.Addr().String(), &jobsDone)
	srv := app.NewServer("127.0.0.1:0")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go func() { _ = srv.Serve(ln) }()
	base := "http://" + ln.Addr().String()

	f, err := os.Create(*out)
	if err != nil {
		panic(err)
	}
	w := csv.NewWriter(f)
	_ = w.Write([]string{"minute", "requests", "jobs_done", "heap_live_mib", "heap_sys_mib", "goroutines", "open_files"})

	ctx, cancel := context.WithTimeout(context.Background(), *duration)
	defer cancel()
	// The load outlives the sampling by one interval, so the last sample
	// (taken as the deadline passes) still sees it running.
	loadCtx, stopLoad := context.WithTimeout(context.Background(), *duration+*every)
	defer stopLoad()
	var reqs atomic.Int64
	go load(loadCtx, base, *workers, &reqs)

	fmt.Printf("soak: %v, %d clients, a sample every %v into %s\n", *duration, *workers, *every, *out)
	type sample struct{ heap, gr float64 }
	var samples []sample
	tick := time.NewTicker(*every)
	defer tick.Stop()
	start := time.Now()
	record := func() {
		quiet.Lock()
		time.Sleep(200 * time.Millisecond) // let queued jobs and closing connections finish
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		s := sample{float64(m.HeapAlloc) / (1 << 20), float64(runtime.NumGoroutine())}
		samples = append(samples, s)
		row := []string{fmt.Sprintf("%.1f", time.Since(start).Minutes()), strconv.FormatInt(reqs.Load(), 10), strconv.FormatInt(jobsDone.Load(), 10),
			fmt.Sprintf("%.1f", s.heap), fmt.Sprintf("%.1f", float64(m.HeapSys)/(1<<20)), fmt.Sprintf("%.0f", s.gr), strconv.Itoa(openFiles())}
		_ = w.Write(row)
		w.Flush()
		fmt.Printf("%4s min  %9s req  heap %6s MiB  goroutines %5s  files %s\n", row[0], row[1], row[3], row[5], row[6])

		quiet.Unlock()
	}
	for running := true; running; {
		select {
		case <-tick.C:
			record()
		case <-ctx.Done():
			running = false // the samples end while the load still runs
		}
	}
	stopLoad()

	sctx, scancel := context.WithTimeout(context.Background(), 10*time.Second)
	_ = srv.Shutdown(sctx)
	_ = runner.Shutdown(sctx)
	_ = tr.Shutdown(sctx)
	scancel()
	_ = f.Close()

	// Verdict: after the first third (warm-up), compare the middle third with
	// the last third. A leak shows as steady growth from one to the other.
	n := len(samples)
	if n < 6 || *duration < 10*time.Minute {
		fmt.Println("no verdict: run at least 10m with 6 samples or more (sessions take 2 minutes to reach their steady count)")
		return
	}
	avg := func(ss []sample) (h, g float64) {
		for _, s := range ss {
			h, g = h+s.heap, g+s.gr
		}
		return h / float64(len(ss)), g / float64(len(ss))
	}
	mh, mg := avg(samples[n/3 : 2*n/3])
	lh, lg := avg(samples[2*n/3:])
	heapOK := lh <= mh*1.10+1 // 10% (and 1 MiB of noise) at most
	grOK := lg <= mg*1.10+5
	fmt.Printf("\nlive heap: middle third %.1f MiB, last third %.1f MiB (%+.1f%%) -> %s\n", mh, lh, (lh/mh-1)*100, verdict(heapOK))
	// A slow leak can stay under 10% between thirds and still be steady
	// growth: fit a line through everything after the warm-up and fail when
	// it rises clearly (t > 3) by more than 10% of the mean over the run.
	heaps := make([]float64, 0, n)
	for _, s := range samples[n/3:] {
		heaps = append(heaps, s.heap)
	}
	slope, t, mean := trend(heaps)
	rise := slope * float64(len(heaps)-1)
	trendOK := t <= 3 || rise <= mean*0.10
	perHour := slope * float64(time.Hour) / float64(*every)
	fmt.Printf("live heap trend after the warm-up: %+.1f MiB per hour (t = %.1f) -> %s\n", perHour, t, verdict(trendOK))
	heapOK = heapOK && trendOK
	fmt.Printf("goroutines: middle third %.0f, last third %.0f -> %s\n", mg, lg, verdict(grOK))
	if heapOK && grOK {
		fmt.Println("RESULT: PASS (flat)")
	} else {
		fmt.Println("RESULT: FAIL (still growing); the samples are in", *out)
		os.Exit(1)
	}
}

// trend fits y = a + b·i by least squares and returns the slope b per
// sample, its t statistic (b over its standard error) and the mean of y.
func trend(y []float64) (slope, t, mean float64) {
	n := float64(len(y))
	if n < 3 {
		return 0, 0, 0
	}
	mx := (n - 1) / 2
	for _, v := range y {
		mean += v
	}
	mean /= n
	var sxx, sxy float64
	for i, v := range y {
		dx := float64(i) - mx
		sxx += dx * dx
		sxy += dx * (v - mean)
	}
	slope = sxy / sxx
	var sse float64
	for i, v := range y {
		e := v - (mean + slope*(float64(i)-mx))
		sse += e * e
	}
	se := math.Sqrt(sse / (n - 2) / sxx)
	if se == 0 {
		if slope > 0 {
			return slope, math.Inf(1), mean
		}
		return slope, 0, mean
	}
	return slope, slope / se, mean
}

func verdict(ok bool) string {
	if ok {
		return "flat"
	}
	return "GROWING"
}
