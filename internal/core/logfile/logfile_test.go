package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	log, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { log.file.Close() }()
	log.max = 10
	for _, line := range []string{"first\n", "second\n", "third\n"} {
		if _, err := log.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	for file, want := range map[string]string{path: "third\n", strings.TrimSuffix(path, ".log") + ".old.log": "second\n"} {
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Errorf("%s: got %q and error %v, want %q", filepath.Base(file), got, err, want)
		}
	}
}
