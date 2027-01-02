// Package excel makes an Excel file of a list. Each column has a type, so Excel can count with the
// numbers and sort the times, and a text that looks like a formula stays a text.
//
//	var columns = []excel.Column[item]{
//		excel.Text("Name", func(i item) string { return i.Name }),
//		excel.Money("Price", func(i item) int64 { return i.PriceCents }),
//	}
//	file, err := excel.New("Items", columns, func() ([]item, error) { ... })
package excel

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/xuri/excelize/v2"

	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/server"
)

// MaxRows keeps the time and the memory for one file small: about 200 MB when each row has a text of
// 5,000 signs. Ask the database for one row more, so that New can refuse a list that is too long.
const MaxRows = 10000

// turns lets two people make a file at the same moment. More would take too much memory.
var turns = make(chan struct{}, 2)

var (
	errTooManyRows = problem.New(http.StatusConflict, "too_many_rows", "This list is too long for an Excel file. Search first, so that at most 10,000 rows are left.")
	errBusy        = problem.New(http.StatusTooManyRequests, "busy", "The app is making Excel files for other people. Try again in a moment.")
)

// Column is one column of the file, for a list of T.
type Column[T any] struct {
	title, format string
	width         float64
	value         func(T) any
}

func Text[T any](title string, value func(T) string) Column[T] {
	return Column[T]{title, "@", 30, func(row T) any { return value(row) }}
}

func Number[T any](title string, value func(T) int32) Column[T] {
	return Column[T]{title, "#,##0", 12, func(row T) any { return value(row) }}
}

// Money gets whole cents, and shows an amount.
func Money[T any](title string, value func(T) int64) Column[T] {
	return Column[T]{title, "#,##0.00", 15, func(row T) any { return float64(value(row)) / 100 }}
}

// Percent gets 21 for 21%.
func Percent[T any](title string, value func(T) int32) Column[T] {
	return Column[T]{title, "0%", 12, func(row T) any { return float64(value(row)) / 100 }}
}

// Time shows a moment as the clock has it in the time zone: Excel itself knows no time zones. Without
// a time, the cell is empty.
func Time[T any](title string, zone *time.Location, value func(T) time.Time) Column[T] {
	// Excel counts days from 1900, and thinks that February of that year had 29.
	first := time.Date(1900, time.March, 1, 0, 0, 0, 0, zone)
	return Column[T]{title, "yyyy-mm-dd hh:mm", 18, func(row T) any {
		at := value(row)
		switch {
		case at.IsZero():
			return nil
		case at.Before(first):
			return at.In(zone).Format("2006-01-02 15:04")
		}
		return at.In(zone).Truncate(time.Second)
	}}
}

// File is the answer with an Excel file.
type File struct {
	name    string
	content *bytes.Buffer
}

// CheckFolder tells whether the library can use the folder for temporary files. Otherwise it says
// nothing, and keeps a large sheet in memory.
func CheckFolder() error {
	file, err := os.CreateTemp("", "excel-")
	if err != nil {
		return fmt.Errorf("the app cannot write temporary files: %w", err)
	}
	return errors.Join(file.Close(), os.Remove(file.Name()))
}

// New makes a file with one sheet of the rows that load returns.
func New[T any](name string, columns []Column[T], load func() ([]T, error)) (File, error) {
	select {
	case turns <- struct{}{}:
		defer func() { <-turns }()
	default:
		return File{}, errBusy
	}
	rows, err := load()
	if err != nil {
		return File{}, err
	}
	if len(rows) > MaxRows {
		return File{}, errTooManyRows
	}
	book := excelize.NewFile()
	defer book.Close()
	content, err := write(book, name, columns, rows)
	if err != nil {
		return File{}, fmt.Errorf("make Excel file: %w", err)
	}
	return File{name + ".xlsx", content}, nil
}

func write[T any](book *excelize.File, name string, columns []Column[T], rows []T) (*bytes.Buffer, error) {
	if err := book.SetSheetName("Sheet1", name); err != nil {
		return nil, err
	}
	sheet, err := book.NewStreamWriter(name)
	if err != nil {
		return nil, err
	}
	bold, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	styles, titles := make([]int, len(columns)), make([]any, len(columns))
	for i, column := range columns {
		if styles[i], err = book.NewStyle(&excelize.Style{CustomNumFmt: &column.format}); err != nil {
			return nil, err
		}
		if err := sheet.SetColWidth(i+1, i+1, column.width); err != nil {
			return nil, err
		}
		titles[i] = excelize.Cell{StyleID: bold, Value: column.title}
	}
	// The titles stay in sight when somebody scrolls.
	if err := sheet.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, err
	}
	if err := sheet.SetRow("A1", titles); err != nil {
		return nil, err
	}
	for i, row := range rows {
		cells := make([]any, len(columns))
		for j, column := range columns {
			cells[j] = excelize.Cell{StyleID: styles[j], Value: column.value(row)}
		}
		if err := sheet.SetRow("A"+strconv.Itoa(i+2), cells); err != nil {
			return nil, err
		}
	}
	if err := sheet.Flush(); err != nil {
		return nil, err
	}
	return book.WriteToBuffer()
}

// Send sends the file as a download.
func (f File) Send(w http.ResponseWriter) error {
	server.Download(w, f.name, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Length", strconv.Itoa(f.content.Len()))
	w.WriteHeader(http.StatusOK)
	_, _ = f.content.WriteTo(w) // it only fails when the browser is gone
	return nil
}
