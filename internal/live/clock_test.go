package live

import (
	"testing"
	"time"
)

func TestLiveClockContinuesPastCacheLengthAndHoldsDuringPause(t *testing.T) {
	start := time.Unix(100, 0)
	clock := liveClock{at: start, elapsed: 900 * time.Millisecond, playing: true}
	for _, tc := range []struct {
		atSeconds int
		playing   bool
		wantMS    int64
	}{
		{1, true, 1900},
		{599, true, 599900},
		{600, true, 600900},
		{625, true, 625900},
		{626, false, 626900},
		{640, false, 626900},
		{641, true, 626900},
		{642, true, 627900},
	} {
		if got := clock.sample(start.Add(time.Duration(tc.atSeconds)*time.Second), tc.playing); got != tc.wantMS {
			t.Errorf("at %ds (playing=%t): ASS time %d, want %d", tc.atSeconds, tc.playing, got, tc.wantMS)
		}
	}
}
