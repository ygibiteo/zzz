// Package applog writes zzz's log: zzz.log in %AppData%\zzz\logs, at most 1 MB, with the two previous files kept
// (zzz.1.log, zzz.2.log). A repeated error is written once a minute with a count, so a loop can't fill the disk.
// Nothing here ever logs a UID or a password; callers must not pass them.
package applog

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	maxSize  = 1 << 20
	keep     = 2
	repeatOf = time.Minute
)

// File is a size-capped log file. It is safe for concurrent use.
type File struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

// Open opens (or creates) the log in dir and makes it the standard logger's output.
func Open(dir string) (*File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lf := &File{path: filepath.Join(dir, "zzz.log")}
	if err := lf.open(); err != nil {
		return nil, err
	}
	log.SetOutput(lf)
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	return lf, nil
}

func (l *File) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, info.Size()
	return nil
}

// Write appends to the log, starting a new file past 1 MB. Logging never fails the caller.
func (l *File) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return len(p), nil
	}
	if l.size+int64(len(p)) > maxSize {
		l.rotate()
	}
	n, _ := l.f.Write(p)
	l.size += int64(n)
	return len(p), nil
}

func (l *File) rotate() {
	l.f.Close()
	base := l.path[:len(l.path)-len(".log")]
	for i := keep; i >= 1; i-- {
		from := base + ".log"
		if i > 1 {
			from = fmt.Sprintf("%s.%d.log", base, i-1)
		}
		os.Rename(from, fmt.Sprintf("%s.%d.log", base, i))
	}
	if err := l.open(); err != nil {
		l.f = nil
	}
}

// Close closes the file.
func (l *File) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	return l.f.Close()
}

var (
	repeatMu sync.Mutex
	repeats  = map[string]*repeat{}
)

type repeat struct {
	last  time.Time
	count int
}

// Repeat logs a message that may come again and again (a capture error every frame) at most once a minute per key,
// saying how many times it happened in between.
func Repeat(key, format string, args ...any) {
	repeatMu.Lock()
	r := repeats[key]
	if r == nil {
		r = &repeat{}
		repeats[key] = r
	}
	now := time.Now()
	if now.Sub(r.last) < repeatOf {
		r.count++
		repeatMu.Unlock()
		return
	}
	extra := ""
	if r.count > 0 {
		extra = fmt.Sprintf(" (%d more times in the last minute)", r.count)
	}
	r.last, r.count = now, 0
	repeatMu.Unlock()
	log.Printf(format+extra, args...)
}
