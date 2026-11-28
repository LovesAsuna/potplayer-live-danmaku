package video

import (
	"encoding/xml"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"potplayer-live-danmaku/internal/ass"
)

func milliseconds(seconds float64) (int64, bool) {
	if math.IsNaN(seconds) || seconds < 0 || seconds > 7*24*60*60 {
		return 0, false
	}
	return int64(math.Round(seconds * 1000)), true
}

type comment struct {
	start int64
	mode  int
	color uint32
	text  string
}

func danmakuASS(data []byte, style ass.Style) ([]byte, error) {
	var pool struct {
		XMLName xml.Name `xml:"i"`
		Entries []struct {
			Params string `xml:"p,attr"`
			Text   string `xml:",chardata"`
		} `xml:"d"`
	}
	if err := xml.Unmarshal(data, &pool); err != nil {
		return nil, err
	}
	comments := make([]comment, 0, len(pool.Entries))
	for _, entry := range pool.Entries {
		fields := strings.SplitN(entry.Params, ",", 5)
		if len(fields) < 4 {
			continue
		}
		seconds, timeErr := strconv.ParseFloat(fields[0], 64)
		mode, modeErr := strconv.Atoi(fields[1])
		color, colorErr := strconv.ParseUint(fields[3], 10, 24)
		start, validTime := milliseconds(seconds)
		if timeErr != nil || !validTime || modeErr != nil || mode < 1 || mode > 6 || colorErr != nil {
			continue
		}
		if text := ass.Text(entry.Text, 300); text != "" {
			bgr := (color&0xff)<<16 | color&0xff00 | color>>16
			comments = append(comments, comment{start, mode, uint32(bgr), text})
		}
	}
	sort.SliceStable(comments, func(i, j int) bool { return comments[i].start < comments[j].start })
	step := style.FontSize + 8
	lanes := make([]ass.Cue, ass.Height/step)
	visibleLanes := max(1, int(ass.Height*style.Area)/step)
	cues := make([]ass.Cue, 0, len(comments))
	for _, c := range comments {
		cue := ass.Cue{
			Start: c.start, End: c.start + style.Stay, Text: c.text, Color: c.color,
			Width:   utf8.RuneCountInString(c.text) * (style.FontSize + 4),
			Still:   c.mode == 4 || c.mode == 5,
			Reverse: c.mode == 6,
		}
		for i := 0; i < visibleLanes; i++ {
			lane := i
			if c.mode == 4 {
				lane = len(lanes) - 1 - i
			}
			if !canShare(lanes[lane], cue, style.Stay) {
				continue
			}
			cue.Y = 6 + lane*step
			lanes[lane] = cue
			cues = append(cues, cue)
			break
		}
	}
	if len(cues) == 0 {
		return nil, fmt.Errorf("no supported danmaku cues")
	}
	return ass.Render(style.Header("Video"), "Video", cues), nil
}

func canShare(previous, next ass.Cue, stay int64) bool {
	if previous.End <= next.Start {
		return true
	}
	if previous.Still || next.Still || previous.Reverse != next.Reverse {
		return false
	}
	// Check the gap when the next cue enters and again as the previous cue leaves.
	const margin = 12
	elapsed := next.Start - previous.Start
	return elapsed*int64(ass.Width+previous.Width) >= stay*int64(previous.Width+margin) &&
		elapsed*int64(ass.Width+next.Width) >= stay*int64(next.Width+margin)
}
