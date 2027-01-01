package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"example.com/myapp/internal/core/server"
	"example.com/myapp/internal/gen/api"
)

// Content is the answer with a file.
type Content struct {
	file    File
	content *os.File
}

// Open returns the content of a file. First find the file through its record, so that only somebody
// who may see the record gets it.
func (s *Store) Open(ctx context.Context, file File) (Content, error) {
	content, err := s.folder.Open(file.ID.String())
	if errors.Is(err, os.ErrNotExist) {
		slog.ErrorContext(ctx, "the content of a file is missing", "file", file.ID)
		return Content{}, errGone
	}
	if err != nil {
		return Content{}, fmt.Errorf("open file: %w", err)
	}
	return Content{file, content}, nil
}

// Send sends the file as a download. A page can still show an image in it.
func (c Content) Send(w http.ResponseWriter) error {
	defer c.content.Close()
	kind := "application/octet-stream"
	if strings.HasPrefix(c.file.Type, "image/") {
		kind = c.file.Type
	}
	server.Download(w, c.file.Name, kind)
	w.Header().Set("Content-Length", strconv.FormatInt(c.file.Size, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, c.content) // it only fails when the browser is gone, which then sees that a part is missing
	return nil
}

// Response is a file in an answer of the API.
func Response(file File) api.File {
	return api.File{Id: file.ID, Name: file.Name, Type: file.Type, Size: file.Size, CreatedAt: file.CreatedAt}
}
