package excel

import (
	"errors"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

type line struct {
	text   string
	number int32
	cents  int64
	at     time.Time
}

func columns(zone *time.Location) []Column[line] {
	return []Column[line]{
		Text("Text", func(l line) string { return l.text }),
		Number("Number", func(l line) int32 { return l.number }),
		Money("Money", func(l line) int64 { return l.cents }),
		Percent("Percent", func(l line) int32 { return l.number }),
		Time("Time", zone, func(l line) time.Time { return l.at }),
	}
}

func lines(all []line) func() ([]line, error) { return func() ([]line, error) { return all, nil } }

func TestEachCellHasItsType(t *testing.T) {
	amsterdam, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	file, err := New("Lines", columns(amsterdam), lines([]line{
		{"=HYPERLINK(\"http://x\")", -21, 123456789, time.Date(2026, 7, 1, 22, 30, 15, 999, time.UTC)},
		{"0123", 0, -5, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)},
		{"no time", 0, 0, time.Time{}},
		{"old", 0, 0, time.Date(1899, 12, 31, 12, 0, 0, 0, amsterdam)},
		{"first", 0, 0, time.Date(1900, 3, 1, 12, 0, 0, 0, amsterdam)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(file.content)
	if err != nil {
		t.Fatal(err)
	}
	for cell, want := range map[string]struct {
		raw, shown string
		kind       excelize.CellType
	}{
		"A2": {"=HYPERLINK(\"http://x\")", "=HYPERLINK(\"http://x\")", excelize.CellTypeInlineString},
		"A3": {"0123", "0123", excelize.CellTypeInlineString},
		"B2": {"-21", "-21", excelize.CellTypeUnset}, // a number has no mark
		"C2": {"1234567.89", "1,234,567.89", excelize.CellTypeUnset},
		"C3": {"-0.05", "-0.05", excelize.CellTypeUnset},
		"D2": {"-0.21", "-21%", excelize.CellTypeUnset},
		"E2": {"46205.021006944444", "2026-07-02 00:30", excelize.CellTypeUnset},
		"E3": {"46023.541666666664", "2026-01-01 13:00", excelize.CellTypeUnset},
		"E4": {"", "", excelize.CellTypeUnset},
		"E5": {"1899-12-31 12:00", "1899-12-31 12:00", excelize.CellTypeInlineString},
		"E6": {"61.5", "1900-03-01 12:00", excelize.CellTypeUnset},
	} {
		raw, _ := book.GetCellValue("Lines", cell, excelize.Options{RawCellValue: true})
		shown, _ := book.GetCellValue("Lines", cell)
		kind, _ := book.GetCellType("Lines", cell)
		formula, err := book.GetCellFormula("Lines", cell)
		if raw != want.raw || shown != want.shown || kind != want.kind || formula != "" || err != nil {
			t.Errorf("%s: got %q, shown as %q, type %v, formula %q, error %v, want %+v", cell, raw, shown, kind, formula, err, want)
		}
	}
}

func TestTooManyRows(t *testing.T) {
	if _, err := New("Lines", columns(time.UTC), lines(make([]line, MaxRows))); err != nil {
		t.Errorf("the longest list: %v", err)
	}
	if _, err := New("Lines", columns(time.UTC), lines(make([]line, MaxRows+1))); !errors.Is(err, errTooManyRows) {
		t.Errorf("got error %v, want errTooManyRows", err)
	}
}

func TestTwoFilesAtTheSameMoment(t *testing.T) {
	makeFile := func(load func() ([]line, error)) error { _, err := New("Lines", columns(time.UTC), load); return err }
	err := makeFile(func() ([]line, error) {
		return nil, makeFile(func() ([]line, error) {
			if err := makeFile(lines(nil)); !errors.Is(err, errBusy) {
				t.Errorf("third file: got error %v, want errBusy", err)
			}
			return nil, nil
		})
	})
	if err != nil {
		t.Errorf("two files: %v", err)
	}
	if err := makeFile(lines(nil)); err != nil {
		t.Errorf("afterwards: %v", err)
	}
}
