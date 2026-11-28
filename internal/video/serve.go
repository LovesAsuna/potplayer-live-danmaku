package video

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"potplayer-live-danmaku/internal/ass"
)

type track struct {
	kind string
	load func(context.Context) ([]byte, error)
	once sync.Once
	data []byte
	err  error
}

// Serve publishes only the tracks for this playback; it never accepts an upstream URL from HTTP.
func Serve(out io.WriteCloser, cid uint64, urls []string, style ass.Style) error {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	prefix := "/" + hex.EncodeToString(token[:]) + "/"
	tracks := map[string]*track{
		prefix + "danmaku.ass": {kind: "text/x-ssa", load: func(ctx context.Context) ([]byte, error) {
			return Danmaku(ctx, cid, style)
		}},
	}
	for i, source := range urls {
		if _, err := subtitleURL(source); err != nil {
			continue
		}
		tracks[prefix+strconv.Itoa(i)+".srt"] = &track{kind: "application/x-subrip", load: func(ctx context.Context) ([]byte, error) {
			return Subtitle(ctx, source)
		}}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	addr := listener.Addr().String()
	if _, err = fmt.Fprintln(out, "http://"+addr+prefix); err != nil {
		return err
	}
	_ = out.Close()

	// PotPlayer fetches the subtitle bodies when opening the media, then keeps the tracks itself.
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var mu sync.Mutex
	var finish sync.Once
	fetched := make(map[string]bool, len(tracks))
	server := &http.Server{
		ReadHeaderTimeout: 2 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       2 * time.Second,
		MaxHeaderBytes:    8 << 10,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t := tracks[r.URL.Path]
			if r.Host != addr || r.URL.RawQuery != "" || t == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
				http.NotFound(w, r)
				return
			}
			t.once.Do(func() { t.data, t.err = t.load(ctx) })
			if t.err != nil {
				http.NotFound(w, r)
			} else {
				w.Header().Set("Content-Type", t.kind+"; charset=utf-8")
				w.Header().Set("Content-Length", strconv.Itoa(len(t.data)))
				if r.Method == http.MethodGet {
					_, _ = w.Write(t.data)
				}
			}
			if r.Method == http.MethodGet {
				mu.Lock()
				fetched[r.URL.Path] = true
				if len(fetched) == len(tracks) {
					// Allow immediate reopen and retry requests after the initial download.
					finish.Do(func() { time.AfterFunc(15*time.Second, cancel) })
				}
				mu.Unlock()
			}
		}),
	}
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()
	if err = server.Serve(listener); err == http.ErrServerClosed {
		return nil
	}
	return err
}
