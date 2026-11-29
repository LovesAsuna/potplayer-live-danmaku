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
)

type sessionLog struct {
	dir  string
	room int

	mu     sync.Mutex
	size   int
	closed bool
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

func (l *sessionLog) finish(assPath string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	_ = os.Remove(assPath)
	_ = os.Remove(l.dir) // An empty session directory disappears; an error log stays available.
}
