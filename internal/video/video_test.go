package video

import (
	"bytes"
	"compress/flate"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"potplayer-live-danmaku/internal/ass"
)

func TestLegacyDanmaku(t *testing.T) {
	const pool = `<i>
<d p="61.010,1,25,16711680">{\pos(8,9)}&amp;弹幕</d>
<d p="3.30,4,25,16777215">底部</d>
<d p="5,6,25,255">反向</d>
<d p="1,7,25,16777215">高级弹幕</d>
</i>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "deflate")
		z, _ := flate.NewWriter(w, flate.DefaultCompression)
		_, _ = z.Write([]byte(pool))
		_ = z.Close()
	}))
	defer server.Close()
	data, err := fetch(context.Background(), server.URL, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fetch(context.Background(), server.URL, 5); err == nil {
		t.Fatal("accepted a response over the decoded byte limit")
	}
	track, err := danmakuASS(data, ass.NewStyle("", 30, .8, .8, 6))
	if err != nil {
		t.Fatal(err)
	}
	for _, cue := range []string{
		`0:00:03.30,0:00:09.30,Video,,0,0,0,,{\an8\pos(640,652)}底部`,
		`0:00:05.00,0:00:11.00,Video,,0,0,0,,{\move(-68,6,1280,6,0,6000)\c&HFF0000&}反向`,
		`0:01:01.01,0:01:07.01,Video,,0,0,0,,{\move(1280,6,-476,6,0,6000)\c&H0000FF&}｛＼pos(8,9)｝&弹幕`,
	} {
		if !bytes.Contains(track, []byte(cue)) {
			t.Errorf("cue %q missing from %s", cue, track)
		}
	}
	if bytes.Count(track, []byte("Dialogue:")) != 3 {
		t.Fatalf("unexpected ASS cue count: %s", track)
	}
}

func TestDialogueSubtitles(t *testing.T) {
	track, err := subtitleSRT([]byte(`{"body":[
		{"from":61.01,"to":62.517,"content":"第二句"},
		{"from":0,"to":1.25,"content":"第一句\r\n\r\nSecond line"},
		{"from":2,"to":1,"content":"bad time"},
		{"to":3,"content":"missing time"}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := "\xef\xbb\xbf1\r\n00:00:00,000 --> 00:00:01,250\r\n第一句\r\nSecond line\r\n\r\n2\r\n00:01:01,010 --> 00:01:02,517\r\n第二句\r\n\r\n"
	if string(track) != want {
		t.Fatalf("unexpected SRT: %q", track)
	}
	if _, err := subtitleSRT([]byte(`{"body":[]}`)); err == nil {
		t.Fatal("accepted an empty subtitle track")
	}
}

func TestSubtitleURL(t *testing.T) {
	const source = "//aisubtitle.hdslb.com/bfs/ai_subtitle/prod/item?auth_key=a%2Bb%3D&x=2"
	if endpoint, err := subtitleURL(source); err != nil || endpoint != "https:"+source {
		t.Fatalf("changed the signed URL: %q %v", endpoint, err)
	}
	for _, raw := range strings.Fields(`
		https://aisubtitle.hdslb.com.example.net/bfs/subtitle/item.json
		https://user@aisubtitle.hdslb.com/bfs/subtitle/item.json
		https://aisubtitle.hdslb.com:443/bfs/subtitle/item.json
		https://aisubtitle.hdslb.com/unrelated
		file:///bfs/subtitle/item.json`) {
		if _, err := subtitleURL(raw); err == nil {
			t.Errorf("accepted unrelated URL %q", raw)
		}
	}
}
