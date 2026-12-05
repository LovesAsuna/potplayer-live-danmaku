package live

import "potplayer-live-danmaku/internal/ass"

// Each lane tracks its most recent cue. If a new cue cannot catch that
// predecessor, it also cannot catch any earlier cue still to its left.
func placeScroll(lanes []ass.Cue, cue *ass.Cue, step int) (firstFree int64, placed bool) {
	firstFree = cue.End
	stay := cue.End - cue.Start
	for i, previous := range lanes {
		if previous.End > cue.Start {
			ready := previous.Start + ass.ScrollGap(previous.Width, cue.Width, stay)
			if ready > cue.Start {
				firstFree = min(firstFree, ready)
				continue
			}
		}
		cue.Y = 6 + i*step
		lanes[i] = *cue
		return cue.Start, true
	}
	return firstFree, false
}
