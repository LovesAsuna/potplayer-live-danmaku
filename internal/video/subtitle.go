package video

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

func srtTime(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func subtitleSRT(data []byte) ([]byte, error) {
	var subtitle struct {
		Body []struct {
			From    *float64 `json:"from"`
			To      *float64 `json:"to"`
			Content string   `json:"content"`
		} `json:"body"`
	}
	if err := json.Unmarshal(data, &subtitle); err != nil {
		return nil, err
	}
	sort.SliceStable(subtitle.Body, func(i, j int) bool {
		from, other := subtitle.Body[i].From, subtitle.Body[j].From
		return from != nil && (other == nil || *from < *other)
	})
	var result strings.Builder
	result.WriteString("\xef\xbb\xbf")
	count := 0
	for _, item := range subtitle.Body {
		if item.From == nil || item.To == nil {
			continue
		}
		start, validStart := milliseconds(*item.From)
		end, validEnd := milliseconds(*item.To)
		if !validStart || !validEnd || end <= start {
			continue
		}
		text := strings.ReplaceAll(item.Content, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "\n")
		lines := make([]string, 0, 2)
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return ' '
				}
				return r
			}, line))
			// Blank lines would terminate the SRT cue.
			if line != "" {
				lines = append(lines, line)
			}
		}
		if len(lines) == 0 {
			continue
		}
		count++
		fmt.Fprintf(&result, "%d\r\n%s --> %s\r\n%s\r\n\r\n", count, srtTime(start), srtTime(end), strings.Join(lines, "\r\n"))
	}
	if count == 0 {
		return nil, fmt.Errorf("no dialogue subtitle cues")
	}
	return []byte(result.String()), nil
}
