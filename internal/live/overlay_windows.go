package live

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"potplayer-live-danmaku/internal/ass"
)

var (
	user32        = syscall.NewLazyDLL("user32.dll")
	kernel32      = syscall.NewLazyDLL("kernel32.dll")
	enumWindows   = user32.NewProc("EnumWindows")
	getPID        = user32.NewProc("GetWindowThreadProcessId")
	getWindowText = user32.NewProc("GetWindowTextW")
	getClassName  = user32.NewProc("GetClassNameW")
	sendMessage   = user32.NewProc("SendMessageTimeoutW")
	postMessage   = user32.NewProc("PostMessageW")
	getProp       = user32.NewProc("GetPropW")
	setProp       = user32.NewProc("SetPropW")
	removeProp    = user32.NewProc("RemovePropW")
	globalAlloc   = kernel32.NewProc("GlobalAlloc")
	globalLock    = kernel32.NewProc("GlobalLock")
	globalUnlock  = kernel32.NewProc("GlobalUnlock")
	globalFree    = kernel32.NewProc("GlobalFree")
	moveMemory    = kernel32.NewProc("RtlMoveMemory")
)

func windowString(f *syscall.LazyProc, hwnd uintptr) string {
	var b [1024]uint16
	f.Call(hwnd, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b[:])
}

func playerMessage(hwnd, op uintptr) int64 {
	var result uintptr
	ok, _, _ := sendMessage.Call(hwnd, 0x0400, op, 0, 2, 250, uintptr(unsafe.Pointer(&result)))
	if ok == 0 {
		return -1
	}
	return int64(result)
}

func isRoom(hwnd uintptr, pid uint32, title string) bool {
	var owner uint32
	getPID.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
	if owner != pid {
		return false
	}
	return strings.TrimSuffix(windowString(getWindowText, hwnd), " - PotPlayer") == title
}

func findPlayer(pid uint32, title string) (uintptr, liveClock) {
	var target uintptr
	var clock liveClock
	walk := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if isRoom(hwnd, pid, title) && windowString(getClassName, hwnd) == "PotPlayer64" && playerMessage(hwnd, 0x5006) == 2 {
			if pos := playerMessage(hwnd, 0x5004); pos >= 500 {
				target = hwnd
				clock = liveClock{at: time.Now(), elapsed: time.Duration(pos) * time.Millisecond, playing: true}
				return 0
			}
		}
		return 1
	})
	// NewCallback allocates a permanent slot, so reuse it for all polls.
	for i := 0; i < 90; i++ {
		enumWindows.Call(walk, 0)
		if target != 0 {
			return target, clock
		}
		time.Sleep(500 * time.Millisecond)
	}
	return 0, clock
}

func attachASS(hwnd uintptr, filename string) error {
	// Give PotPlayer the native file drop once; it watches the subtitle itself thereafter.
	u, err := syscall.UTF16FromString(filename)
	if err != nil {
		return err
	}
	b := make([]byte, 20+2*(len(u)+1))
	binary.LittleEndian.PutUint32(b, 20)
	binary.LittleEndian.PutUint32(b[16:], 1)
	for i, ch := range u {
		binary.LittleEndian.PutUint16(b[20+2*i:], ch)
	}
	h, _, err := globalAlloc.Call(0x42, uintptr(len(b))) // GMEM_MOVEABLE | GMEM_ZEROINIT
	if h == 0 {
		return fmt.Errorf("GlobalAlloc: %w", err)
	}
	p, _, err := globalLock.Call(h)
	if p == 0 {
		globalFree.Call(h)
		return fmt.Errorf("GlobalLock: %w", err)
	}
	moveMemory.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	globalUnlock.Call(h)
	ok, _, err := postMessage.Call(hwnd, 0x0233, h, 0) // WM_DROPFILES; the receiver frees the handle
	if ok == 0 {
		globalFree.Call(h)
		return fmt.Errorf("PostMessage(WM_DROPFILES): %w", err)
	}
	return nil
}

func updateASS(path string, b []byte, size int) error {
	// Atomic rename changes the watched file object. Keep its identity and overwrite stale bytes in one write.
	if len(b) < size {
		b = append(b, bytes.Repeat([]byte{'\n'}, size-len(b))...)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(b)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

type laneStall struct {
	since    time.Time
	firstPos int64
	dropped  int
	reported bool
}

func (s *laneStall) recordBlocked(at time.Time, dropped int, pos, firstFree, stay int64, report func(string)) {
	if dropped == 0 || s.reported {
		return
	}
	if s.since.IsZero() {
		s.since, s.firstPos = at, pos
	}
	s.dropped += dropped
	elapsed := at.Sub(s.since)
	if elapsed < 2*time.Duration(stay)*time.Millisecond {
		return // Ordinary bursts can fill every lane for one cue's duration.
	}
	s.reported = true
	report(fmt.Sprintf("ASS stalled: all lanes occupied; dropped=%d blocked_for=%s position_ms=%d first_blocked_position_ms=%d first_lane_free_ms=%d", s.dropped, elapsed.Round(time.Second), pos, s.firstPos, firstFree))
}

func Run(pid uint32, title string, room int, style ass.Style) {
	dir, err := os.MkdirTemp("", "pot-bili-danmaku-")
	if err != nil {
		return
	}
	file := filepath.Join(dir, "Bilibili 直播弹幕.ass")
	log := sessionLog{dir: dir, room: room}
	defer log.finish(file)

	hwnd, clock := findPlayer(pid, title)
	if hwnd == 0 {
		log.record(fmt.Sprintf("find PotPlayer window: timed out waiting for playback (pid=%d)", pid))
		return
	}
	overlay(hwnd, pid, title, room, style, file, &log, clock)
}

func overlay(hwnd uintptr, pid uint32, title string, room int, style ass.Style, file string, log *sessionLog, clock liveClock) {
	prop, _ := syscall.UTF16PtrFromString("PotPlayer.BilibiliLiveDanmaku.Session")
	generation := uintptr(os.Getpid())
	if ok, _, err := setProp.Call(hwnd, uintptr(unsafe.Pointer(prop)), generation); ok == 0 {
		log.record(fmt.Sprintf("register PotPlayer window: %v", err))
		return
	}
	defer func() {
		if cur, _, _ := getProp.Call(hwnd, uintptr(unsafe.Pointer(prop))); cur == generation {
			removeProp.Call(hwnd, uintptr(unsafe.Pointer(prop)))
		}
	}()
	header := style.Header("Live")
	step := style.FontSize + 8
	lanes := make([]ass.Cue, max(1, int(ass.Height*style.Area)/step))
	// ASS event timestamps resolve to centiseconds. Schedule on that grid
	// so the rendered movement lasts exactly as long as the spacing assumes.
	stay := style.Stay / 10 * 10
	cues := make([]ass.Cue, 0, len(lanes))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	messages := make(chan string, 128)
	go subscribe(ctx, room, messages, log.record)
	infoSamples := make(chan liveInfo, 1)
	go sampleLiveInfo(ctx, hwnd, infoSamples, log)
	var info liveInfo
	ticker := time.NewTicker(650 * time.Millisecond)
	defer ticker.Stop()
	lastGood := time.Now()
	var attached, attachError bool
	var size int
	var stall laneStall
	for range ticker.C {
		cur, _, _ := getProp.Call(hwnd, uintptr(unsafe.Pointer(prop)))
		if cur != generation {
			return
		}
		state := playerMessage(hwnd, 0x5006)
		sameRoom := isRoom(hwnd, pid, title)
		at := time.Now()
		now := clock.sample(at, sameRoom && state == 2)
		if sameRoom && (state != info.state || at.Sub(info.at) >= infoInterval) {
			snapshot := info
			snapshot.at, snapshot.state, snapshot.clockMS = at, state, now
			select {
			case infoSamples <- snapshot:
				info.at, info.state = at, state
			default: // Diagnostics must not block subtitle generation.
			}
		}
		if !sameRoom || state != 2 {
			stall = laneStall{}
		}
		if !sameRoom || state < 1 {
			if time.Since(lastGood) > 4*time.Second {
				if sameRoom && state < 0 {
					log.record("read PotPlayer playback state: player stopped responding")
				}
				return
			}
			continue
		}
		lastGood = at
		start := (now + 1009) / 10 * 10 // allow the subtitle watcher at least 1s to reload
		changed := false
		dropped := 0
		firstFree := start + stay
	batch:
		for i := 0; i < cap(messages); i++ {
			select {
			case text := <-messages:
				info.received++
				if state != 2 {
					continue
				}
				text = ass.Text(text, 100)
				if text == "" {
					continue
				}
				cue := ass.Cue{Start: start, End: start + stay, Text: text, Color: 0xffffff, Width: utf8.RuneCountInString(text) * (style.FontSize + 4)}
				if ready, placed := placeScroll(lanes, &cue, step); placed {
					cues = append(cues, cue)
					changed = true
				} else {
					dropped++
					info.laneDrops++
					firstFree = min(firstFree, ready)
				}
			default:
				break batch
			}
		}
		if !changed && (attached || len(cues) == 0) {
			if dropped > 0 {
				stall.recordBlocked(at, dropped, now, firstFree, stay, log.record)
			}
			continue
		}
		// Keep only this live moment; do not accumulate chat history in the temporary file.
		first := 0
		for first < len(cues) && cues[first].End <= now {
			first++
		}
		cues = append(cues[:0], cues[first:]...)
		data := ass.Render(header, "Live", cues)
		if err := updateASS(file, data, size); err != nil {
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				err = pathErr.Err
			}
			log.record(fmt.Sprintf("write ASS file: %v", err))
			return
		}
		size = max(size, len(data))
		info.assAt = time.Now()
		info.cueCount = len(cues)
		if len(cues) > 0 {
			last := cues[len(cues)-1]
			info.firstStart, info.lastStart, info.lastEnd = cues[0].Start, last.Start, last.End
		}
		stall = laneStall{}
		if !attached {
			err := attachASS(hwnd, file)
			attached = err == nil
			info.assPosted = attached
			if err != nil && !attachError {
				log.record(fmt.Sprintf("attach ASS to PotPlayer: %v", err))
			}
			attachError = !attached
		}
	}
}
