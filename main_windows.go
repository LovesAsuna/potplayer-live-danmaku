package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"potplayer-live-danmaku/internal/ass"
	"potplayer-live-danmaku/internal/live"
	"potplayer-live-danmaku/internal/video"
)

func spawn(args []string, ready bool) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x8, HideWindow: true}
	if !ready {
		if cmd.Start() == nil {
			_ = cmd.Process.Release()
		}
		return
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	defer out.Close()
	if cmd.Start() != nil {
		return
	}
	line := make(chan string, 1)
	go func() {
		address, _ := bufio.NewReader(io.LimitReader(out, 256)).ReadString('\n')
		line <- strings.TrimSpace(address)
	}()
	select {
	case address := <-line:
		if address != "" {
			fmt.Fprint(os.Stdout, address)
			_ = cmd.Process.Release()
			return
		}
	case <-time.After(3 * time.Second):
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func main() {
	if len(os.Args) > 1 {
		// HostExecuteProgram waits for stdout, so long-lived work runs in a detached child.
		switch os.Args[1] {
		case "-spawn":
			spawn(append([]string{fmt.Sprintf("-pid=%d", os.Getppid())}, os.Args[2:]...), false)
			return
		case "-vod":
			spawn(append([]string{"-serve"}, os.Args[2:]...), true)
			return
		}
	}
	pid := flag.Uint("pid", 0, "PotPlayer process ID")
	room := flag.Int("room", 0, "Bilibili live room ID")
	titleArg := flag.String("title", "", "query-escaped media title")
	cid := flag.Uint64("cid", 0, "Bilibili video part ID for ASS conversion")
	subtitleArg := flag.String("subtitle", "", "query-escaped Bilibili subtitle URL for SRT conversion")
	fontArg := flag.String("font", "", "query-escaped font name")
	size := flag.Float64("size", 30, "ASS font size")
	opacity := flag.Float64("opacity", .8, "opacity")
	area := flag.Float64("area", .8, "vertical display area")
	stay := flag.Float64("stay", 15, "seconds across the screen")
	serve := flag.Bool("serve", false, "serve this video's subtitle tracks over loopback")
	var sources []string
	flag.Func("source", "query-escaped Bilibili dialogue track URL", func(raw string) error {
		source, _ := url.QueryUnescape(raw)
		sources = append(sources, source)
		return nil
	})
	flag.Parse()
	font, err := url.QueryUnescape(*fontArg)
	if err != nil {
		font = ""
	}
	style := ass.NewStyle(font, *size, *opacity, *area, *stay)
	var data []byte
	switch {
	case *serve && *cid > 0:
		_ = video.Serve(os.Stdout, *cid, sources, style)
		return
	case *cid > 0:
		data, err = video.Danmaku(context.Background(), *cid, style)
	case *subtitleArg != "":
		var endpoint string
		endpoint, err = url.QueryUnescape(*subtitleArg)
		if err == nil {
			data, err = video.Subtitle(context.Background(), endpoint)
		}
	default:
		title, err := url.QueryUnescape(*titleArg)
		if *pid > 0 && *room > 0 && err == nil && strings.TrimSpace(title) != "" {
			live.Run(uint32(*pid), title, *room, style)
		}
		return
	}
	if err != nil {
		// The request error can include a signed subtitle URL.
		if requestErr, ok := err.(*url.Error); ok {
			err = requestErr.Err
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_, _ = os.Stdout.Write(data)
}
