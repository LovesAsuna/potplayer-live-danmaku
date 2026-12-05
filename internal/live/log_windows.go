package live

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	errorLogName    = "errors.log"
	maxErrorLogSize = 64 << 10
	infoLogName     = "info.log"
	oldInfoLogName  = "info.log.1"
	maxInfoLogSize  = 64 << 10
)

type sessionLog struct {
	dir  string
	room int

	mu       sync.Mutex
	size     int
	infoSize int
	closed   bool
}

// Callers supply diagnostic messages with no request URLs or response data.
func (l *sessionLog) record(message string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}

	line := fmt.Sprintf("%s room=%d %s\n", time.Now().Format(time.RFC3339), l.room, message)
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	reset := l.size+len(line) > maxErrorLogSize
	if reset {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	file, err := os.OpenFile(filepath.Join(l.dir, errorLogName), flags, 0600)
	if err != nil {
		return
	}
	defer file.Close()
	if reset {
		l.size = 0
	}
	written, _ := file.WriteString(line)
	l.size += written
}

// Keep the newest chunk and one previous chunk, without rewriting the log for each sample.
func (l *sessionLog) info(at time.Time, message string) {
	line := fmt.Sprintf("%s room=%d %s\n", at.Format(time.RFC3339Nano), l.room, message)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || len(line) > maxInfoLogSize {
		return
	}

	path := filepath.Join(l.dir, infoLogName)
	if l.infoSize+len(line) > maxInfoLogSize {
		if err := os.Rename(path, filepath.Join(l.dir, oldInfoLogName)); err != nil && !os.IsNotExist(err) {
			return // A reader may block rotation on Windows. Do not grow past the limit.
		}
		l.infoSize = 0
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	written, _ := file.WriteString(line)
	_ = file.Close()
	l.infoSize += written
}

func (l *sessionLog) finish(assPath string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	_ = os.Remove(assPath)
	_ = os.Remove(filepath.Join(l.dir, infoLogName))
	_ = os.Remove(filepath.Join(l.dir, oldInfoLogName))
	_ = os.Remove(l.dir) // An empty session directory disappears; an error log stays available.
}
