package items_test

import (
	"bytes"
	"net/http"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"example.com/myapp/internal/apptest"
)

func TestExport(t *testing.T) {
	app := apptest.New(t)
	create(app.Member, "=1+1")
	create(app.Member, "Other lamp")
	create(app.Member, "Lamp")
	create(app.Stranger.InOwnTeam(app), "Lamp of others")

	got := app.Colleague.Download("items/export?search=LAMP&sort=name&direction=desc")
	if got.Code != http.StatusOK || got.Header().Get("Content-Disposition") != "attachment; filename=Items.xlsx" {
		t.Fatalf("got status %d and header %v", got.Code, got.Header())
	}
	book, err := excelize.OpenReader(bytes.NewReader(got.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := book.GetRows("Items", excelize.Options{RawCellValue: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][0] != "Other lamp" || rows[2][0] != "Lamp" {
		t.Fatalf("got %v, want the titles and two lamps, sorted as in the table", rows)
	}
	if total := rows[2][4]; rows[0][4] != "Total" || total != "25.47" {
		t.Errorf("got total %s, want the number 25.47", total)
	}
	if made, err := time.Parse("2006-01-02 15:04", mustCell(t, book, "G3")); err != nil || time.Since(made).Abs() > 2*time.Minute {
		t.Errorf("got %v and error %v, want the time of now", made, err)
	}

	app.Member.Want(http.StatusNotFound, "GET", "items/export/x", "", nil)
	app.Stranger.Want(http.StatusNotFound, "GET", "items/export", "", nil)
}

func mustCell(t *testing.T, book *excelize.File, cell string) string {
	t.Helper()
	value, err := book.GetCellValue("Items", cell)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
