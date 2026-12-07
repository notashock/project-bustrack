package main

import "testing"

func TestMergeRides(t *testing.T) {
	p3, p5 := 3, 5
	t3, t5 := int64(100), int64(200)
	got := mergeRides([]rideFix{
		{route: "A", lat: 16.5000, lon: 80.6400, seen: 10, lastPos: &p3, lastAt: &t3},
		{route: "A", lat: 16.5010, lon: 80.6400, seen: 20, lastPos: &p5, lastAt: &t5}, // ~110 m away: same bus
		{route: "A", lat: 16.5200, lon: 80.6400, seen: 15},                            // 2 km on: another bus
		{route: "B", lat: 16.5001, lon: 80.6400, seen: 12},                            // same spot, other route
	})
	if len(got) != 3 {
		t.Fatalf("got %d vehicles: %+v", len(got), got)
	}
	v := got[0]
	if v.Riders != 2 || v.Seen != 20 || *v.LastPos != 5 || *v.LastAt != 200 || v.Lat < 16.5004 || v.Lat > 16.5006 {
		t.Errorf("merged vehicle %+v", v)
	}
	if got[1].Riders != 1 || got[2].Route != "B" {
		t.Errorf("unmerged %+v %+v", got[1], got[2])
	}
}
