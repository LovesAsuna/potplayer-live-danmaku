package live

import (
	"context"
	"fmt"
	"time"
)

const infoInterval = 5 * time.Second

type liveInfo struct {
	at                    time.Time
	state, clockMS        int64
	assAt                 time.Time
	firstStart, lastStart int64
	lastEnd               int64
	cueCount              int
	assPosted             bool
	received, laneDrops   uint64
}

// Probe the cache on a separate goroutine. These values are for comparison
// only: PotPlayer's cache-relative position is not the ASS renderer clock.
func sampleLiveInfo(ctx context.Context, hwnd uintptr, samples <-chan liveInfo, log *sessionLog) {
	for {
		select {
		case <-ctx.Done():
			return
		case s := <-samples:
			if ctx.Err() != nil {
				return
			}
			cachePos := playerMessage(hwnd, 0x5004)
			cacheLength := playerMessage(hwnd, 0x5002)
			if ctx.Err() != nil {
				return
			}
			age := int64(-1)
			if !s.assAt.IsZero() {
				age = s.at.Sub(s.assAt).Milliseconds()
			}
			log.info(s.at, fmt.Sprintf("state=%d helper_ms=%d cache_pos_ms=%d cache_length_ms=%d cache_probe_lag_ms=%d received=%d lane_drops=%d ass_posted=%t ass_cues=%d ass_age_ms=%d ass_first_start_ms=%d ass_last_start_ms=%d ass_last_end_ms=%d",
				s.state, s.clockMS, cachePos, cacheLength, time.Since(s.at).Milliseconds(), s.received, s.laneDrops, s.assPosted, s.cueCount, age, s.firstStart, s.lastStart, s.lastEnd))
		}
	}
}
