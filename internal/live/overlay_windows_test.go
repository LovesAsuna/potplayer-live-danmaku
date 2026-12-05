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
	"time"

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
		for i := 0; i < 80; i++ {
			log.info(time.Unix(int64(i), 0).UTC(), strings.Repeat("i", 1024))
		}
		if failed {
			for range 80 {
				log.record(strings.Repeat("x", 1024))
			}
			log.record("write ASS file: access denied")
		}
		log.finish(assPath)
		log.record("late network error after session ended")
		log.info(time.Now(), "late diagnostic sample")
		for _, path := range []string{assPath, filepath.Join(dir, infoLogName), filepath.Join(dir, oldInfoLogName)} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("temporary file %s was not removed: %v", path, err)
			}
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

func TestSessionInfoLogRotates(t *testing.T) {
	dir := t.TempDir()
	log := sessionLog{dir: dir, room: 42}
	stamp := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	for _, chunk := range []struct{ fill, marker string }{
		{"a", "oldest"}, {"b", "previous"}, {"c", "latest"},
	} {
		log.info(stamp, chunk.marker+" "+strings.Repeat(chunk.fill, maxInfoLogSize/2))
	}
	for name, want := range map[string]string{infoLogName: "latest", oldInfoLogName: "previous"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if len(data) > maxInfoLogSize || !strings.HasPrefix(string(data), "2026-12-06T00:00:00Z room=42 "+want+" ") {
			t.Fatalf("%s has wrong generation or exceeds its size limit (%d bytes)", name, len(data))
		}
	}
}

func TestLaneStallReportsBlockedMessagesOnce(t *testing.T) {
	firstDrop := time.Unix(100, 0)
	var stall laneStall
	var reports []string
	report := func(message string) { reports = append(reports, message) }
	stall.recordBlocked(firstDrop, 2, 4000, 20000, 15000, report)
	stall.recordBlocked(firstDrop.Add(15*time.Second), 1, 4300, 20000, 15000, report)
	stall.recordBlocked(firstDrop.Add(30*time.Second), 0, 4500, 20000, 15000, report)
	if len(reports) != 0 {
		t.Fatal("ordinary congestion or a quiet room reported as stalled")
	}
	stall.recordBlocked(firstDrop.Add(31*time.Second), 3, 4300, 20000, 15000, report)
	stall.recordBlocked(firstDrop.Add(32*time.Second), 1, 4300, 20000, 15000, report)
	if len(reports) != 1 || !strings.Contains(reports[0], "dropped=6 blocked_for=31s position_ms=4300 first_blocked_position_ms=4000 first_lane_free_ms=20000") {
		t.Fatalf("unexpected lane stall reports: %v", reports)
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
