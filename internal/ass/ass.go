package ass

import (
	"fmt"
	"math"
	"strings"
	"unicode"
)

const (
	Width  = 1280
	Height = 720
)

const header = "\xef\xbb\xbf[Script Info]\r\nScriptType: v4.00+\r\nPlayResX: %d\r\nPlayResY: %d\r\nScaledBorderAndShadow: yes\r\n\r\n[V4+ Styles]\r\n" +
	"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\r\n" +
	"Style: %s,%s,%d,&H%02XFFFFFF,&H%02XFFFFFF,&H%02X101010,&HFF000000,0,0,0,0,100,100,0,0,1,1.5,0,7,0,0,0,1\r\n\r\n" +
	"[Events]\r\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\r\n"

type Style struct {
	font     string
	FontSize int
	Area     float64
	Stay     int64
	alpha    int
}

func NewStyle(font string, size, opacity, area, stay float64) Style {
	font = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == ',' || unicode.IsControl(r) {
			return -1
		}
		return r
	}, font))
	if font == "" {
		font = "Microsoft YaHei"
	}
	return Style{
		font:     font,
		FontSize: int(number(size, 12, 100, 30)),
		Area:     number(area, .1, .95, .8),
		Stay:     int64(number(stay, 4, 30, 15) * 1000),
		alpha:    int(math.Round(255 * (1 - number(opacity, 0, 1, .8)))),
	}
}

func number(n, lo, hi, fallback float64) float64 {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return fallback
	}
	return max(lo, min(hi, n))
}

func (s Style) Header(name string) string {
	return fmt.Sprintf(header, Width, Height, name, s.font, s.FontSize, s.alpha, s.alpha, s.alpha)
}

type Cue struct {
	Start, End int64
	Text       string
	Y, Width   int
	Reverse    bool
	Still      bool
	Color      uint32 // ASS BGR, white uses the style default
}

// ScrollGap returns the minimum start-time separation for two scrolling cues
// moving in the same direction with the same duration, using their layout widths.
func ScrollGap(previousWidth, nextWidth int, duration int64) int64 {
	const margin = 12
	// The gap varies linearly until the first cue leaves. At entry the
	// previous width controls spacing; at exit the next width controls it.
	width := int64(max(previousWidth, nextWidth))
	distance := Width + width
	return (duration*(width+margin) + distance - 1) / distance
}

func Text(s string, limit int) string {
	// Prevent incoming text from becoming ASS markup or another event line.
	out := make([]rune, 0, min(len(s), limit))
	for _, c := range s {
		switch c {
		case '{':
			c = '｛'
		case '}':
			c = '｝'
		case '\\':
			c = '＼'
		default:
			if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
				c = ' '
			}
		}
		out = append(out, c)
		if len(out) == limit {
			break
		}
	}
	return strings.TrimSpace(string(out))
}

func timestamp(ms int64) string {
	return fmt.Sprintf("%d:%02d:%02d.%02d", ms/3600000, ms/60000%60, ms/1000%60, ms/10%100)
}

func Render(header, style string, cues []Cue) []byte {
	var b strings.Builder
	b.WriteString(header)
	for _, c := range cues {
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,%s,,0,0,0,,{", timestamp(c.Start), timestamp(c.End), style)
		if c.Still {
			fmt.Fprintf(&b, `\an8\pos(%d,%d)`, Width/2, c.Y)
		} else {
			from, to := Width, -c.Width
			if c.Reverse {
				from, to = to, from
			}
			fmt.Fprintf(&b, `\move(%d,%d,%d,%d,0,%d)`, from, c.Y, to, c.Y, c.End-c.Start)
		}
		if c.Color != 0xffffff {
			fmt.Fprintf(&b, `\c&H%06X&`, c.Color)
		}
		b.WriteString("}" + c.Text + "\r\n")
	}
	return []byte(b.String())
}
