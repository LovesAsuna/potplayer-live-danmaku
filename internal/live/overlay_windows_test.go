package live

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"potplayer-live-danmaku/internal/ass"
)

func TestCompressedChat(t *testing.T) {
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	_, _ = z.Write(packet(5, []byte(`{"cmd":"DANMU_MSG:4:0:2:2:2:0","info":[[],"测试弹幕"]}`)))
	_ = z.Close()
	data := packet(5, compressed.Bytes())
	binary.BigEndian.PutUint16(data[6:], 2)
	var text string
	if err := unpack(data, func(op uint32, body []byte) error {
		if op == 5 {
			text = chatText(body)
		}
		return nil
	}); err != nil || text != "测试弹幕" {
		t.Fatalf("unexpected decode: %q, %v", text, err)
	}
	if err := unpack(data[:15], func(uint32, []byte) error { return nil }); err == nil {
		t.Fatal("accepted a truncated frame")
	}
}

func TestASSUpdate(t *testing.T) {
	file := filepath.Join(t.TempDir(), "live.ass")
	c := ass.Cue{Start: 61010, End: 67010, Text: ass.Text("{\\pos(1,2)}\n弹幕", 100), Y: 24, Width: 300, Color: 0xffffff}
	payload := ass.Render("header\r\n", "Live", []ass.Cue{c})
	if !strings.Contains(string(payload), `0:01:01.01,0:01:07.01,Live,,0,0,0,,{\move(1280,24,-300,24,0,6000)}｛＼pos(1,2)｝ 弹幕`) {
		t.Fatalf("unexpected native cue: %q", payload)
	}
	if err := updateASS(file, payload, 0); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = updateASS(file, []byte("header\r\n"), len(payload)); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("information about the watched file identity changed")
	}
	read, err := os.ReadFile(file)
	if err != nil || strings.TrimSpace(string(read)) != "header" {
		t.Fatalf("stale cue: %q, %v", read, err)
	}
}
