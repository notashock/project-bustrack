package main

import (
	"testing"
	"time"
)

func TestCleanPoints(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	now := start.Add(time.Hour)
	s := float64(start.Unix())
	in := []point{
		{s + 10, 16.5062, 80.6480, 12, 8}, // Vijayawada: kept
		{s + 20, 16.5070, 80.6490, 80, 8}, // accuracy 80 m: dropped
		{s + 30, 16.5080, 80.6500, 10, 9}, // ~200 m in 20 s from the first kept fix: kept
		{s + 40, 17.6868, 83.2185, 10, 9}, // Visakhapatnam 10 s later: impossible speed, dropped
		{s + 40, 16.5085, 80.6505, 10, 9}, // kept
		{s + 40, 16.5086, 80.6506, 10, 9}, // same second as previous: dropped
		{s - 3600, 16.50, 80.64, 10, 0},   // before the trip started: dropped
		{s + 7200, 16.51, 80.65, 10, 0},   // in the future: dropped
		{s + 50, 51.5, -0.12, 10, 0},      // outside India: dropped
	}
	got := cleanPoints(in, start, now)
	if len(got) != 3 || got[0][0] != s+10 || got[1][0] != s+30 || got[2][0] != s+40 {
		t.Fatalf("kept %v", got)
	}
	if d := haversineM(16.5062, 80.6480, 17.6868, 83.2185); d < 290_000 || d > 320_000 {
		t.Errorf("Vijayawada-Vizag = %.0f m", d)
	}
}
