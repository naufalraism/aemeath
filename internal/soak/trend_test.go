package main

import (
	"encoding/csv"
	"math"
	"os"
	"strconv"
	"testing"
)

func TestTrendOfALine(t *testing.T) {
	slope, tv, mean := trend([]float64{10, 12, 14, 16, 18})
	if slope != 2 || mean != 14 || !math.IsInf(tv, 1) {
		t.Fatalf("slope %v t %v mean %v", slope, tv, mean)
	}
	if slope, tv, _ := trend([]float64{5, 6, 5, 6, 5, 6}); math.Abs(slope) > 0.1 || tv > 3 {
		t.Fatalf("flat noise: slope %v t %v", slope, tv)
	}
}

// The 90-minute laptop run of 30 November 2026 passed the old check
// (+5.5% between thirds) while its heap rose 5.4 MiB per hour, t = 3.8.
func TestTrendCatchesTheSlowRiseOfTheLaptopRun(t *testing.T) {
	f, err := os.Open("testdata/laptop-2026-11-30.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var heap []float64
	for _, r := range rows[1 : len(rows)-1] { // the last row was taken after the load stopped
		v, _ := strconv.ParseFloat(r[3], 64)
		heap = append(heap, v)
	}
	y := heap[len(heap)/3:]
	slope, tv, mean := trend(y)
	rise := slope * float64(len(y)-1)
	if tv <= 3 || rise <= mean*0.10 {
		t.Fatalf("slope %.3f MiB/min, t %.1f, rise %.1f of mean %.1f: not flagged", slope, tv, rise, mean)
	}
}
