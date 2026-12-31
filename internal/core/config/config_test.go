package config

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestReadSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.env")
	content := "\ufeffPUBLIC_URL=https://app.example.com\r\n# SMTP_HOST=mail\n\nSMTP_PASSWORD=\"a=b #c\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readSettings(path)
	want := map[string]string{"PUBLIC_URL": "https://app.example.com", "SMTP_PASSWORD": "a=b #c"}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v and error %v, want %v", got, err, want)
	}
	if got, err := readSettings(path + ".missing"); err != nil || len(got) > 0 {
		t.Errorf("missing file: got %v and error %v", got, err)
	}
}
