package live

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/gorilla/websocket"
)

const (
	origin   = "https://live.bilibili.com"
	ua       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	maxFrame = 4 << 20
)

var client = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func getJSON(ctx context.Context, endpoint, guest string, data any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", origin+"/")
	if guest != "" {
		req.AddCookie(&http.Cookie{Name: "buvid3", Value: guest})
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(data)
}

func signedQuery(imgURL, subURL string, room int, now time.Time) (string, error) {
	basename := func(s string) string { b := path.Base(s); return strings.TrimSuffix(b, path.Ext(b)) }
	key := basename(imgURL) + basename(subURL)
	if len(key) != 64 {
		return "", errors.New("invalid WBI key")
	}
	order := [...]int{46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35, 27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13}
	var mix [len(order)]byte
	for i, j := range order {
		mix[i] = key[j]
	}
	q := url.Values{"id": {strconv.Itoa(room)}, "type": {"0"}, "wts": {strconv.FormatInt(now.Unix(), 10)}}.Encode()
	return fmt.Sprintf("%s&w_rid=%x", q, md5.Sum([]byte(q+string(mix[:])))), nil
}

func subscribe(ctx context.Context, room int, out chan<- string) {
	for ctx.Err() == nil {
		_ = subscribeOnce(ctx, room, out)
		select {
		case <-ctx.Done():
			return
		case <-time.After(12 * time.Second):
		}
	}
}

func subscribeOnce(ctx context.Context, room int, out chan<- string) error {
	var nav struct {
		Data struct {
			WBI struct {
				Img string `json:"img_url"`
				Sub string `json:"sub_url"`
			} `json:"wbi_img"`
		} `json:"data"`
	}
	if err := getJSON(ctx, "https://api.bilibili.com/x/web-interface/nav", "", &nav); err != nil {
		return err
	}
	q, err := signedQuery(nav.Data.WBI.Img, nav.Data.WBI.Sub, room, time.Now())
	if err != nil {
		return err
	}
	var finger struct {
		Data struct {
			Guest string `json:"b_3"`
		} `json:"data"`
	}
	if err = getJSON(ctx, "https://api.bilibili.com/x/frontend/finger/spi", "", &finger); err != nil {
		return err
	}
	guest := finger.Data.Guest
	if guest == "" {
		return errors.New("missing guest identity")
	}
	var info struct {
		Code int `json:"code"`
		Data struct {
			Token string `json:"token"`
			Hosts []struct {
				Name string `json:"host"`
				Port int    `json:"wss_port"`
			} `json:"host_list"`
		} `json:"data"`
	}
	if err = getJSON(ctx, "https://api.live.bilibili.com/xlive/web-room/v1/index/getDanmuInfo?"+q, guest, &info); err != nil {
		return err
	}
	if info.Code != 0 || info.Data.Token == "" {
		return fmt.Errorf("chat discovery rejected (%d)", info.Code)
	}
	intro, err := json.Marshal(map[string]any{"uid": 0, "roomid": room, "protover": 3, "buvid": guest, "platform": "web", "type": 2, "key": info.Data.Token})
	if err != nil {
		return err
	}
	dialer := websocket.Dialer{HandshakeTimeout: 4 * time.Second}
	for _, host := range info.Data.Hosts {
		if !strings.HasSuffix(host.Name, ".chat.bilibili.com") || host.Port < 1 || host.Port > 65535 {
			continue
		}
		u := url.URL{Scheme: "wss", Host: net.JoinHostPort(host.Name, strconv.Itoa(host.Port)), Path: "/sub"}
		conn, resp, err := dialer.DialContext(ctx, u.String(), http.Header{"Origin": {origin}, "User-Agent": {ua}})
		if err == nil {
			return readChat(ctx, conn, intro, out)
		}
		if resp != nil {
			resp.Body.Close()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return errors.New("no chat host connected")
}

func packet(op uint32, body []byte) []byte {
	b := make([]byte, 16+len(body))
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	binary.BigEndian.PutUint16(b[4:], 16)
	binary.BigEndian.PutUint16(b[6:], 1)
	binary.BigEndian.PutUint32(b[8:], op)
	binary.BigEndian.PutUint32(b[12:], 1)
	copy(b[16:], body)
	return b
}

func readChat(ctx context.Context, conn *websocket.Conn, intro []byte, out chan<- string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	conn.SetReadLimit(maxFrame)
	write := func(op uint32, b []byte) error {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteMessage(websocket.BinaryMessage, packet(op, b))
	}
	if err := write(7, intro); err != nil {
		return err
	}
	go func() {
		t := time.NewTicker(25 * time.Second)
		defer t.Stop()
		for {
			if write(2, []byte("[object Object]")) != nil {
				conn.Close()
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	authenticated := false
	for {
		deadline := 8 * time.Second
		if authenticated {
			deadline = 55 * time.Second
		}
		_ = conn.SetReadDeadline(time.Now().Add(deadline))
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		if kind != websocket.BinaryMessage {
			continue
		}
		if err = unpack(data, func(op uint32, body []byte) error {
			if op == 8 {
				var reply struct {
					Code *int `json:"code"`
				}
				if json.Unmarshal(body, &reply) != nil || reply.Code == nil || *reply.Code != 0 {
					return errors.New("chat subscription rejected")
				}
				authenticated = true
			}
			if op == 5 && authenticated {
				if text := chatText(body); text != "" {
					select {
					case out <- text:
					default:
					}
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
}

func chatText(b []byte) string {
	var event struct {
		Cmd  string            `json:"cmd"`
		Info []json.RawMessage `json:"info"`
	}
	if json.Unmarshal(b, &event) != nil || len(event.Info) < 2 {
		return ""
	}
	if event.Cmd != "DANMU_MSG" && !strings.HasPrefix(event.Cmd, "DANMU_MSG:") {
		return ""
	}
	var text string
	_ = json.Unmarshal(event.Info[1], &text)
	return text
}

func unpack(b []byte, visit func(uint32, []byte) error) error {
	budget := maxFrame
	return unpackWithBudget(b, 0, &budget, visit)
}

func unpackWithBudget(b []byte, depth int, budget *int, visit func(uint32, []byte) error) error {
	if depth > 3 {
		return errors.New("nested chat frame")
	}
	for len(b) > 0 {
		if len(b) < 16 {
			return io.ErrUnexpectedEOF
		}
		size, head := int(binary.BigEndian.Uint32(b)), int(binary.BigEndian.Uint16(b[4:]))
		if head < 16 || size < head || size > len(b) {
			return errors.New("invalid chat frame length")
		}
		body, op := b[head:size], binary.BigEndian.Uint32(b[8:])
		version := binary.BigEndian.Uint16(b[6:])
		switch version {
		case 0, 1:
			if err := visit(op, body); err != nil {
				return err
			}
		case 2, 3:
			var r io.Reader
			var z io.ReadCloser
			if version == 2 {
				var err error
				z, err = zlib.NewReader(bytes.NewReader(body))
				if err != nil {
					return err
				}
				r = z
			} else {
				r = brotli.NewReader(bytes.NewReader(body))
			}
			buf, err := io.ReadAll(io.LimitReader(r, int64(*budget)+1))
			if z != nil {
				_ = z.Close()
			}
			if err != nil {
				return err
			}
			*budget -= len(buf)
			if *budget < 0 {
				return errors.New("oversized chat frame")
			}
			if err = unpackWithBudget(buf, depth+1, budget, visit); err != nil {
				return err
			}
		}
		b = b[size:]
	}
	return nil
}
