// Package logfile keeps the log in a file, on Windows.
package logfile

import (
	"os"
	"strings"
)

const maxLogFile = 20 << 20

// File is a log for places where nothing else collects it. When the file is
// full, it becomes <name>.old.log and a new one starts. Only slog may write to
// it, because slog never writes two lines at the same time.
type File struct {
	path string
	max  int64
	file *os.File
	size int64
}

func Open(path string) (*File, error) {
	l := &File{path: path, max: maxLogFile}
	return l, l.open()
}

func (l *File) open() error {
	file, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}
	l.file, l.size = file, info.Size()
	return nil
}

func (l *File) Write(line []byte) (int, error) {
	if l.size > 0 && l.size+int64(len(line)) > l.max {
		// Windows cannot rename an open file. If renaming fails, because someone
		// is reading the file, the log continues in the same file.
		l.file.Close()
		_ = os.Rename(l.path, strings.TrimSuffix(l.path, ".log")+".old.log")
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n, err := l.file.Write(line)
	l.size += int64(n)
	return n, err
}
