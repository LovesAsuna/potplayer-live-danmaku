package live

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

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

func TestSessionErrorLog(t *testing.T) {
	for _, failed := range []bool{false, true} {
		dir := t.TempDir()
		log := sessionLog{dir: dir, room: 42}
		assPath := filepath.Join(dir, "live.ass")
		if err := os.WriteFile(assPath, []byte("temporary subtitle"), 0600); err != nil {
			t.Fatal(err)
		}
		if failed {
			for range 80 {
				log.record(strings.Repeat("x", 1024))
			}
			log.record("write ASS file: access denied")
		}
		log.finish(assPath)
		log.record("late network error after session ended")
		if _, err := os.Stat(assPath); !os.IsNotExist(err) {
			t.Fatalf("temporary ASS was not removed: %v", err)
		}
		if !failed {
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("clean session directory was not removed: %v", err)
			}
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, errorLogName))
		if err != nil {
			t.Fatal(err)
		}
		if len(data) > maxErrorLogSize || !strings.Contains(string(data), "room=42 write ASS file: access denied") || strings.Contains(string(data), "late network error") {
			t.Fatalf("unexpected retained log (%d bytes)", len(data))
		}
	}
}

func TestConnectionErrorsExcludeRequestAndResponseData(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&url.Error{Op: "Get", URL: "https://example.invalid/?token=private", Err: errors.New("private response")}, "network I/O error"},
		{&websocket.CloseError{Code: 1008, Text: "private close text"}, "WebSocket closed (code 1008)"},
	} {
		if got := connectionError(tc.err).Error(); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
