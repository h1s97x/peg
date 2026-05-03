package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"sync"
	"time"
)

type Logger struct {
	path   string
	file   *os.File
	writer *bufio.Writer
	mu     sync.Mutex
}

func NewLogger(path string) *Logger {
	l := &Logger{path: path}
	if path == "" {
		return l
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return l
	}

	l.file = f
	l.writer = bufio.NewWriter(f)
	return l
}

func (l *Logger) Status(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	log.Print(msg)
}

func (l *Logger) Error(format string, args ...interface{}) {
	msg := fmt.Sprintf(format, args...)
	log.Print(msg)
}

func (l *Logger) Log(ip, slug string) {
	entry := fmt.Sprintf("%s -- %s -- %s",
		slug,
		time.Now().Format("Mon Jan  2 15:04:05 2006"),
		ip,
	)

	log.Print(entry)

	if l.writer != nil {
		l.mu.Lock()
		l.writer.WriteString(entry + "\n")
		l.writer.Flush()
		l.mu.Unlock()
	}
}

func (l *Logger) Close() {
	if l.writer != nil {
		l.writer.Flush()
	}
	if l.file != nil {
		l.file.Close()
	}
}
