package live

import "time"

// PotPlayer's live position is relative to its rolling cache and can jump on
// seeks or stop advancing at the live edge. The external ASS renderer instead
// advances with elapsed play time, as observed on an HTTP-FLV test stream.
// Anchor the clock when opening the stream, then advance only while playing.
type liveClock struct {
	at      time.Time
	elapsed time.Duration
	playing bool
}

func (c *liveClock) sample(at time.Time, playing bool) int64 {
	if c.playing {
		c.elapsed += at.Sub(c.at)
	}
	c.at, c.playing = at, playing
	return c.elapsed.Milliseconds()
}
