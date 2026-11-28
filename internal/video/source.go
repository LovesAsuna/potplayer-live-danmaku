package video

import (
	"compress/flate"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"potplayer-live-danmaku/internal/ass"
)

var client = &http.Client{
	Timeout: 6 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func fetch(ctx context.Context, endpoint string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://www.bilibili.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Bilibili returned HTTP %d", resp.StatusCode)
	}
	var body io.Reader = resp.Body
	// The legacy danmaku endpoint sends raw DEFLATE even when Go requests gzip.
	if resp.Header.Get("Content-Encoding") == "deflate" {
		compressed := flate.NewReader(resp.Body)
		defer compressed.Close()
		body = compressed
	}
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, fmt.Errorf("Bilibili response exceeds %d bytes", limit)
	}
	return data, err
}

func Danmaku(ctx context.Context, cid uint64, style ass.Style) ([]byte, error) {
	data, err := fetch(ctx, "https://comment.bilibili.com/"+strconv.FormatUint(cid, 10)+".xml", 8<<20)
	if err != nil {
		return nil, err
	}
	return danmakuASS(data, style)
}

func Subtitle(ctx context.Context, rawURL string) ([]byte, error) {
	endpoint, err := subtitleURL(rawURL)
	if err != nil {
		return nil, err
	}
	data, err := fetch(ctx, endpoint, 4<<20)
	if err != nil {
		return nil, err
	}
	return subtitleSRT(data)
}

func subtitleURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || u.Host == "" || u.Host != u.Hostname() {
		return "", fmt.Errorf("invalid subtitle URL")
	}
	host := strings.ToLower(u.Hostname())
	if (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") ||
		!(strings.HasSuffix(host, ".hdslb.com") || strings.HasSuffix(host, ".bilivideo.com") || host == "api.bilibili.com") ||
		!(strings.HasPrefix(u.Path, "/bfs/subtitle/") || strings.HasPrefix(u.Path, "/bfs/ai_subtitle/") ||
			host == "api.bilibili.com" && u.Path == "/x/player/subtitle") {
		return "", fmt.Errorf("unsupported Bilibili subtitle URL")
	}
	u.Scheme = "https"
	u.Fragment = ""
	return u.String(), nil
}
