package jobs_test

import (
	"math"
	"testing"
	"time"

	"github.com/naufalraism/aemeath/jobs"
)

func TestTheWaitsOfExponential(t *testing.T) {
	for _, c := range []struct {
		base    time.Duration
		attempt int
		want    time.Duration
	}{
		{time.Second, 1, time.Second}, {time.Second, 2, 2 * time.Second}, {time.Second, 6, 32 * time.Second}, {time.Second, 7, time.Minute},
		{time.Second, 0, time.Second}, {time.Second, -5, time.Second}, {time.Second, 20, time.Minute}, {time.Second, 21, time.Minute}, {time.Second, 1000, time.Minute},
		{1, 20, 1 << 19}, {1, 21, time.Minute}, // 21 and later always wait the longest
		{15 * time.Second, 3, time.Minute}, {time.Minute, 1, time.Minute}, {time.Minute + 1, 1, time.Minute},
		{math.MaxInt64, 2, time.Minute}, {1 << 62, 3, time.Minute}, // overflows
		{0, 5, 0}, {-1, 5, 0},
	} {
		if got := jobs.Exponential(c.base)(c.attempt); got != c.want {
			t.Errorf("Exponential(%v)(%d) = %v, want %v", c.base, c.attempt, got, c.want)
		}
	}
}
