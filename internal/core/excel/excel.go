// Package excel makes an Excel file of a list. Each column has a type, so Excel can count with the
// numbers and sort the times, and a text that looks like a formula stays a text.
//
//	var columns = []excel.Column[item]{
//		excel.Text("Name", func(i item) string { return i.Name }),
//		excel.Money("Price", func(i item) int64 { return i.PriceCents }),
//	}
//	file, err := excel.New("Items", columns, rows)
package excel

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/xuri/excelize/v2"

	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/server"
)

// MaxRows keeps the time and the memory for one file small. Ask the database for one row more, so
// that New can refuse a list that is too long.
const MaxRows = 25000

var errTooManyRows = problem.New(http.StatusConflict, "too_many_rows", "This list is too long for an Excel file. Search first, so that at most 25,000 rows are left.")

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

// Time shows a moment as the clock has it in the time zone: Excel itself knows no time zones.
func Time[T any](title string, zone *time.Location, value func(T) time.Time) Column[T] {
	return Column[T]{title, "yyyy-mm-dd hh:mm", 18, func(row T) any { return value(row).In(zone).Truncate(time.Second) }}
}

// File is the answer with an Excel file.
type File struct {
	name    string
	content *bytes.Buffer
}

// New makes a file with one sheet. The library keeps the rows of a large sheet on the disk while it
// works, so only the small, packed file is in memory.
func New[T any](name string, columns []Column[T], rows []T) (File, error) {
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
