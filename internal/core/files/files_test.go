package files

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

const (
	png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	pdf = "%PDF-1.7\n"
)

func zipped(t *testing.T, names ...string) string {
	t.Helper()
	var content bytes.Buffer
	archive := zip.NewWriter(&content)
	for _, name := range names {
		if _, err := archive.Create(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return content.String()
}

func TestContentIsWhatTheNameSays(t *testing.T) {
	sheet, err := excelize.NewFile().WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	word := zipped(t, "[Content_Types].xml", "_rels/.rels", "docProps/app.xml", "word/document.xml")
	for name, test := range map[string]struct {
		extension, content string
		want               bool
	}{
		"image":                       {".png", png, true},
		"photo":                       {".jpg", "\xff\xd8\xff\xe0", true},
		"moving image":                {".gif", "GIF89a", true},
		"webp":                        {".webp", "RIFF\x00\x00\x00\x00WEBPVP8 ", true},
		"PDF":                         {".pdf", pdf, true},
		"text":                        {".txt", "Grüße\n", true},
		"list":                        {".csv", "a;b\n1;2\n", true},
		"sheet":                       {".xlsx", sheet.String(), true},
		"document":                    {".docx", word, true},
		"PDF as an image":             {".png", pdf, false},
		"page as an image":            {".png", "<!DOCTYPE html><script>alert(1)</script>", false},
		"drawing with a script":       {".png", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, false},
		"program as a text":           {".txt", "MZ\x90\x00\x03\x00\x00\x00", false},
		"document as a sheet":         {".xlsx", word, false},
		"any archive as a document":   {".docx", zipped(t, "x.exe"), false},
		"page with the start of none": {".pdf", "<html></html>", false},
	} {
		if got := isOfType([]byte(test.content), types[test.extension]); got != test.want {
			t.Errorf("%s: got %v, want %v", name, got, test.want)
		}
	}
}

func TestCleanName(t *testing.T) {
	for name, want := range map[string]string{
		"Report 2026.pdf":       "Report 2026.pdf",
		"Überblick – é.png":     "Überblick – é.png",
		"../../etc/passwd.txt":  "passwd.txt",
		`C:\Users\me\photo.png`: "photo.png",
		"a\r\nb: c.txt":         "ab c.txt",
		"photo\u202Egnp.pdf":    "photognp.pdf", // turns the rest of the name around
		"..":                    "",
		` ."x".png. `:           "x.png",
	} {
		if got := cleanName(name); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
	for extension := range types {
		if strings.Contains("html.htm.svg.xml.js", strings.TrimPrefix(extension, ".")) {
			t.Errorf("a browser can run %s", extension)
		}
	}
}
