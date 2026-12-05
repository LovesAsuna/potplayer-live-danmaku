package live

import (
	"testing"

	"potplayer-live-danmaku/internal/ass"
)

func TestPlaceScrollReusesRows(t *testing.T) {
	const stay = 15000
	lanes := make([]ass.Cue, 2)
	for _, tc := range []struct {
		start int64
		y     int // -1 means neither row has space
		ready int64
	}{
		{1000, 6, 1000},
		{1000, 44, 1000},
		{1000, -1, 1526},
		{1520, -1, 1526},
		{1650, 6, 1650},
		{1650, 44, 1650},
		{2300, 6, 2300},
	} {
		cue := ass.Cue{Start: tc.start, End: tc.start + stay, Width: 34}
		ready, placed := placeScroll(lanes, &cue, 38)
		if placed != (tc.y >= 0) || placed && cue.Y != tc.y || ready != tc.ready {
			t.Fatalf("start=%d: placed=%t y=%d ready=%d; want y=%d ready=%d", tc.start, placed, cue.Y, ready, tc.y, tc.ready)
		}
	}
}

func TestPlaceScrollAvoidsOverlapAndCatchUp(t *testing.T) {
	const stay = 15000
	for _, tc := range []struct {
		name       string
		prev, next int
	}{
		{"previous still entering", 340, 34},
		{"next would catch up", 34, 340},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := ass.Cue{Start: 1000, End: 1000 + stay, Width: tc.prev}
			lanes := []ass.Cue{previous}
			cue := ass.Cue{Start: 4250, End: 4250 + stay, Width: tc.next}
			if ready, placed := placeScroll(lanes, &cue, 38); placed || ready != 4260 || lanes[0] != previous {
				t.Fatalf("placed=%t ready=%d; want blocked until 4260 without replacing predecessor", placed, ready)
			}
			cue.Start += 10
			cue.End += 10
			if _, placed := placeScroll(lanes, &cue, 38); !placed || cue.Y != 6 || cue.Start >= previous.End {
				t.Fatal("expected both cues to scroll on the same row before the first ends")
			}
		})
	}
}
