package items_test

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/google/uuid"

	"example.com/myapp/internal/apptest"
	"example.com/myapp/internal/core/files"
	"example.com/myapp/internal/gen/api"
)

const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"

func addFile(t *testing.T, person apptest.Person, item, name, content string) api.File {
	t.Helper()
	var file api.File
	if got := person.Upload(item+"/files?name="+url.QueryEscape(name), strings.NewReader(content), &file); got != http.StatusCreated {
		t.Fatalf("add %s: got status %d, want 201", name, got)
	}
	return file
}

func onDisk(t *testing.T, app apptest.App) int {
	t.Helper()
	found, err := os.ReadDir(app.Files)
	if err != nil {
		t.Fatal(err)
	}
	return len(found)
}

func TestFileOfAnItem(t *testing.T) {
	app := apptest.New(t)
	item, other := "items/"+create(app.Member, "Lamp").Id.String(), "items/"+create(app.Member, "Chair").Id.String()
	photo := addFile(t, app.Member, item, `C:\photo "1" é.png`, png)
	if photo.Name != "photo 1 é.png" || photo.Type != "image/png" || photo.Size != int64(len(png)) {
		t.Errorf("got %+v, want the photo", photo)
	}
	text := addFile(t, app.Manager, item, "page.txt", "<html><script>alert(1)</script>")

	var list api.ItemFiles
	app.Colleague.Want(http.StatusOK, "GET", item+"/files", "", &list)
	if len(list.Files) != 2 || list.Files[0] != photo || list.Files[1] != text {
		t.Errorf("got %+v, want both files", list.Files)
	}
	path := item + "/files/" + photo.Id.String()
	for address, want := range map[string]struct{ kind, name, content string }{
		path:                                {"image/png", "attachment; filename*=utf-8''photo%201%20%C3%A9.png", png},
		item + "/files/" + text.Id.String(): {"application/octet-stream", "attachment; filename=page.txt", "<html><script>alert(1)</script>"},
	} {
		got := app.Colleague.Download(address)
		header := got.Header()
		if got.Code != http.StatusOK || got.Body.String() != want.content || header.Get("Content-Type") != want.kind || header.Get("Content-Disposition") != want.name {
			t.Errorf("%s: got status %d, header %v and content %q", address, got.Code, header, got.Body)
		}
		if header.Get("X-Content-Type-Options") != "nosniff" || header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" || header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: a browser could run or keep this: %v", address, header)
		}
	}

	// Somebody gets a file only through its own record, in their own team, and with the rights for it.
	stranger := app.Stranger.InOwnTeam(app)
	theirs := "items/" + create(stranger, "Theirs").Id.String()
	app.Member.Want(http.StatusNotFound, "GET", other+"/files/"+photo.Id.String(), "", nil)
	app.Member.Want(http.StatusNotFound, "DELETE", other+"/files/"+photo.Id.String(), "", nil)
	for _, address := range []string{item, theirs} {
		stranger.Want(http.StatusNotFound, "GET", address+"/files/"+photo.Id.String(), "", nil)
		stranger.Want(http.StatusNotFound, "DELETE", address+"/files/"+photo.Id.String(), "", nil)
	}
	stranger.Want(http.StatusNotFound, "GET", item+"/files", "", nil)
	app.Colleague.Want(http.StatusForbidden, "DELETE", path, "", nil)
	for name, got := range map[string]int{
		"colleague": app.Colleague.Upload(item+"/files?name=x.png", strings.NewReader(png), nil),
		"stranger":  stranger.Upload(item+"/files?name=x.png", strings.NewReader(png), nil),
		"no item":   app.Owner.Upload("items/"+uuid.NewString()+"/files?name=x.png", strings.NewReader(png), nil),
	} {
		if want := map[string]int{"colleague": 403, "stranger": 404, "no item": 404}[name]; got != want {
			t.Errorf("file from a %s: got status %d, want %d", name, got, want)
		}
	}
	if got := onDisk(t, app); got != 2 {
		t.Errorf("got %d files on the disk, want 2: a refused file must not stay", got)
	}

	app.Member.Want(http.StatusNoContent, "DELETE", path, "", nil)
	app.Member.Want(http.StatusNotFound, "GET", path, "", nil)
	app.Member.Want(http.StatusNoContent, "DELETE", item, "", nil)
	app.Member.Want(http.StatusNotFound, "GET", item+"/files/"+text.Id.String(), "", nil)
}

func TestFilesThatAreRefused(t *testing.T) {
	app := apptest.New(t)
	item := "items/" + create(app.Member, "Lamp").Id.String()
	large := func(size int) io.Reader {
		return io.MultiReader(strings.NewReader("%PDF-1.7\n"), io.LimitReader(zeros{}, int64(size-9)))
	}
	for _, test := range []struct {
		name, file string
		content    io.Reader
		want       int
		code       string
	}{
		{"no end that we know", "photo", strings.NewReader(png), 415, "file_type"},
		{"a page", "page.html", strings.NewReader("<html>"), 415, "file_type"},
		{"a drawing that can have a script", "x.svg", strings.NewReader("<svg>"), 415, "file_type"},
		{"something else than the name says", "x.png", strings.NewReader("<html>"), 415, "file_type"},
		{"nothing in it", "x.png", strings.NewReader(""), 400, "invalid_request"},
		{"the connection breaks", "x.png", io.MultiReader(strings.NewReader(png), iotest.ErrReader(io.ErrUnexpectedEOF)), 400, "invalid_request"},
		{"one byte too large", "x.pdf", large(files.MaxBytes + 1), 413, "file_too_large"},
		{"the largest", "x.pdf", large(files.MaxBytes), 201, ""},
		{"more than the team may have", "x.pdf", large(6 << 20), 409, "files_full"},
		{"what still fits", "x.pdf", large(5 << 20), 201, ""},
		{"no place at all", "x.png", strings.NewReader(png), 409, "files_full"},
	} {
		var problem api.Problem
		got := app.Member.Upload(item+"/files?name="+test.file, test.content, &problem)
		if got != test.want || problem.Code != test.code {
			t.Errorf("%s: got status %d and code %q, want %d and %q", test.name, got, problem.Code, test.want, test.code)
		}
	}
	if got := onDisk(t, app); got != 2 {
		t.Errorf("got %d files on the disk, want 2", got)
	}
	app.Member.Want(http.StatusUnsupportedMediaType, "POST", item+"/files?name=x.txt", "{}", nil)
	// The space of one team is not that of another.
	stranger := app.Stranger.InOwnTeam(app)
	addFile(t, stranger, "items/"+create(stranger, "Theirs").Id.String(), "x.png", png)
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestTwoPeopleRemoveAFile(t *testing.T) {
	app := apptest.New(t)
	item := "items/" + create(app.Member, "Lamp").Id.String()
	path := item + "/files/" + addFile(t, app.Member, item, "x.png", png).Id.String()
	var all sync.WaitGroup
	got := make([]int, 2)
	for i, person := range []apptest.Person{app.Member, app.Owner} {
		all.Go(func() { got[i] = person.Send("DELETE", path, "", nil) })
	}
	all.Wait()
	if got[0]+got[1] != http.StatusNoContent+http.StatusNotFound {
		t.Errorf("got %v, want that one removes it and the other hears that it is gone", got)
	}
}

func TestHistoryOfAnItem(t *testing.T) {
	app := apptest.New(t)
	item := "items/" + create(app.Member, "Lamp").Id.String()
	app.Manager.Want(http.StatusOK, "PUT", item, fmt.Sprintf(`{"name":"Lamp","note":"n","quantity":3,"unitPriceCents":1000,"discountPercent":15,"version":%d}`, 1), nil)
	file := addFile(t, app.Member, item, "x.png", png)
	app.Member.Want(http.StatusNoContent, "DELETE", item+"/files/"+file.Id.String(), "", nil)

	describe := func(page api.HistoryPage) string {
		var lines []string
		for _, entry := range page.Entries {
			line := entry.Table + " " + string(entry.Action)
			if entry.PersonName != nil {
				line = *entry.PersonName + " " + line
			}
			for _, change := range entry.Changes {
				if entry.Action == "created" && change.Field != "name" && change.Field != "file" {
					continue // a new item has a value for each column
				}
				line += fmt.Sprintf(" %s:%v>%v", change.Field, change.Before, change.After)
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n")
	}
	var page api.HistoryPage
	app.Colleague.Want(http.StatusOK, "GET", item+"/history", "", &page)
	want := `member item_files deleted file:x.png><nil>
member item_files created file:<nil>>x.png
manager items changed note:>n unit_price_cents:999>1000
member items created name:<nil>>Lamp`
	if got := describe(page); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	app.Stranger.InOwnTeam(app).Want(http.StatusNotFound, "GET", item+"/history", "", nil)

	// What is gone is only in the history of the team, for managers.
	app.Member.Want(http.StatusNoContent, "DELETE", item, "", nil)
	app.Member.Want(http.StatusNotFound, "GET", item+"/history", "", nil)
	app.Member.Want(http.StatusForbidden, "GET", "history", "", nil)
	app.Manager.Want(http.StatusOK, "GET", "history?limit=1", "", &page)
	if len(page.Entries) != 1 || page.Entries[0].Action != "deleted" || *page.Entries[0].RecordName != "Lamp" || page.NextCursor == nil {
		t.Fatalf("got %+v, want that the lamp is deleted, and a next page", page)
	}
	var next api.HistoryPage
	app.Manager.Want(http.StatusOK, "GET", "history?cursor="+*page.NextCursor, "", &next)
	if got := describe(next); got != want || next.NextCursor != nil {
		t.Errorf("next page: got\n%s\nwant\n%s", got, want)
	}
}
