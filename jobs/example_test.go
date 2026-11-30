package jobs_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/jobs"
)

// A handler hands slow work (an e-mail, a report) to the runner and
// answers at once; the job runs in the background and a failing one is
// tried up to 3 times (WithRetries). Shutdown, which the app calls when it
// stops, waits for the jobs still running.
func ExampleFrom() {
	app := aemeath.New()
	runner := jobs.New()
	if err := app.RegisterPlugin(runner); err != nil {
		panic(err)
	}
	done := make(chan string, 1)
	aemeath.POST(app, "/signup", func(c *aemeath.Ctx, _ struct{}) (string, error) {
		err := jobs.From(c).Enqueue(jobs.Func(func(ctx context.Context) error {
			done <- "welcome e-mail sent"
			return nil
		}))
		return "signed up", err
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("POST", "/signup", nil))
	fmt.Println(rec.Code, strings.TrimSpace(rec.Body.String()))
	fmt.Println(<-done)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	fmt.Println(runner.Shutdown(ctx))
	// Output:
	// 200 "signed up"
	// welcome e-mail sent
	// <nil>
}
