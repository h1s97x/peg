package main

import (
	"fmt"
	"os"
	"sync"
	"time"
)

type Logger struct {
	path string
	mu   sync.Mutex
}

func NewLogger(path string) *Logger {
	return &Logger{path: path}
}

func (l *Logger) Log(ip, hostname, slug string) {
	if l.path == "" {
		return
	}

	entry := fmt.Sprintf("%s -- %s -- %s (%s)\n",
		slug,
		time.Now().Format("Mon Jan  2 15:04:05 2006"),
		ip,
		hostname,
	)

	l.mu.Lock()
	defer l.mu.Unlock()

	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	defer f.Close()

	f.WriteString(entry)
}
