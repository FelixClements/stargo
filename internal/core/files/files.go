// Package files keeps the files that people add to a record. The content is in a folder on the server,
// and the database knows the name, the type and the size.
//
// A feature connects files to its records in a table of its own, and makes it with owns_files. Then a
// file goes together with its record. See item_files in the example. The feature also decides who may
// see or change a file: that is never more than for the record itself.
//
//	file, err := h.Files.Add(ctx, member, name, body, func(tx db.Tx, file files.File) error { ... })
package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"

	"example.com/myapp/internal/core/config"
	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/internal/queries"
	"example.com/myapp/internal/core/limits"
	"example.com/myapp/internal/core/problem"
	"example.com/myapp/internal/core/teams"
)

// MaxBytes is the size of the largest file.
const MaxBytes = 25 << 20

// types are the files that people may add, by the last part of the name. The content must be the
// same. Never add one that a browser runs, such as HTML or SVG.
var types = map[string]string{
	".pdf": "application/pdf", ".txt": "text/plain", ".csv": "text/plain",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt":  "application/vnd.oasis.opendocument.text", ".ods": "application/vnd.oasis.opendocument.spreadsheet",
}

var (
	errType     = problem.New(http.StatusUnsupportedMediaType, "file_type", "Files of this type are not possible. Choose a PDF, an image, a text or an Office document.")
	errTooLarge = problem.New(http.StatusRequestEntityTooLarge, "file_too_large", "This file is too large. A file can be 25 MB.")
	errFull     = problem.New(http.StatusConflict, "files_full", "The files of this team take all the space that it has. Delete some first.")
	errEmpty    = problem.Invalid("This file is empty.")
	errCutOff   = problem.Invalid("The file did not arrive completely. Try again.")
	errGone     = problem.New(http.StatusNotFound, "file_gone", "The content of this file is not on the server any more.")
)

// uploads stops somebody who fills the disk by adding and deleting files again and again. What is
// deleted takes space until Clean removes it, and does not count for the team.
var uploads = limits.Limit{Name: "files", Max: 300, Per: 24 * time.Hour}

type Config struct {
	Folder  string
	PerTeam int64 // bytes
}

func LoadConfig(env *config.Env) Config {
	folder := "files"
	if program, err := os.Executable(); err == nil {
		folder = filepath.Join(filepath.Dir(program), folder)
	}
	gigabytes, err := strconv.ParseUint(env.Optional("FILES_PER_TEAM_GB", "5"), 10, 16)
	if err != nil || gigabytes == 0 {
		env.Fail("FILES_PER_TEAM_GB", "is not a whole number of at least 1")
	}
	return Config{Folder: env.Optional("FILES_FOLDER", folder), PerTeam: int64(gigabytes) << 30}
}

// Store is the folder with the files of all teams.
type Store struct {
	folder   *os.Root // nothing outside it can be reached, whatever the name
	database *db.Database
	perTeam  int64
}

// Open makes the folder when it is not there, and checks that the app can write in it.
func Open(config Config, database *db.Database) (*Store, error) {
	if err := os.MkdirAll(config.Folder, 0o700); err != nil {
		return nil, fmt.Errorf("folder for files: %w", err)
	}
	folder, err := os.OpenRoot(config.Folder)
	if err != nil {
		return nil, fmt.Errorf("folder for files: %w", err)
	}
	store := &Store{folder: folder, database: database, perTeam: config.PerTeam}
	if _, err := store.write("test", strings.NewReader("x")); err != nil {
		return nil, fmt.Errorf("the app cannot write in the folder for files: %w", err)
	}
	return store, folder.Remove("test")
}

// File is what the app knows about a file.
type File = queries.File

// Add saves a file of a request. link connects it to a record, and refuses somebody who may not change
// that record. When it fails, there is no file.
func (s *Store) Add(ctx context.Context, member teams.Member, name string, content io.Reader, link func(tx db.Tx, file File) error) (File, error) {
	name = cleanName(name)
	kind, known := types[strings.ToLower(filepath.Ext(name))]
	if !known {
		return File{}, errType
	}
	if err := limits.Count(ctx, s.database, uploads.By(member.UserID.String())); err != nil {
		return File{}, err
	}
	id := db.NewID()
	size, err := s.receive(ctx, member, id, kind, content)
	if err != nil {
		return File{}, err
	}
	refused := true
	file, err := db.InTx(ctx, member.Team, func(tx db.Tx) (File, error) {
		if err := s.checkSpace(ctx, tx, member, size); err != nil {
			return File{}, err
		}
		file, err := queries.New(tx).SaveFile(ctx, queries.SaveFileParams{ID: id, Name: name, Type: kind, Size: size, Now: db.Now()})
		if err != nil {
			return file, fmt.Errorf("save file: %w", err)
		}
		err = link(tx, file)
		refused = err != nil
		return file, err
	})
	// When only the end of the transaction failed, it is not certain that the file is not saved.
	// Then Clean decides, later.
	if err != nil && refused {
		s.remove(id.String())
	}
	return file, err
}

// receive looks at the start of the file before it saves anything.
func (s *Store) receive(ctx context.Context, member teams.Member, id uuid.UUID, kind string, content io.Reader) (int64, error) {
	_, err := db.InTx(ctx, member.Team, func(tx db.Tx) (struct{}, error) { return struct{}{}, s.checkSpace(ctx, tx, member, 1) })
	if err != nil {
		return 0, err
	}
	start := make([]byte, 64<<10)
	n, err := io.ReadFull(content, start)
	if errors.Is(err, io.EOF) {
		return 0, errEmpty
	}
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return 0, arrival(err)
	}
	if !isOfType(start[:n], kind) {
		return 0, errType
	}
	// A file without this end is complete, also for a backup that looks at this moment.
	part := id.String() + ".part"
	size, err := s.write(part, io.MultiReader(bytes.NewReader(start[:n]), content))
	if err == nil {
		err = s.folder.Rename(part, id.String())
	}
	if err != nil {
		s.remove(part)
		return 0, arrival(err)
	}
	// After a power failure, the name of the file must be there too. Windows does this by itself.
	if folder, err := s.folder.Open("."); err == nil {
		_ = folder.Sync()
		_ = folder.Close()
	}
	return size, nil
}

func (s *Store) write(name string, content io.Reader) (int64, error) {
	file, err := s.folder.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	size, err := io.Copy(file, content)
	return size, errors.Join(err, file.Sync(), file.Close())
}

// arrival tells what went wrong while a file came in.
func arrival(err error) error {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return errTooLarge
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, os.ErrDeadlineExceeded):
		return errCutOff
	}
	return fmt.Errorf("save file: %w", err)
}

// checkSpace lets files of one team that come in at the same moment take turns.
func (s *Store) checkSpace(ctx context.Context, tx db.Tx, member teams.Member, more int64) error {
	q := queries.New(tx)
	if err := q.LockText(ctx, "files\n"+member.Team.ID().String()); err != nil {
		return fmt.Errorf("lock files: %w", err)
	}
	used, err := q.SizeOfFiles(ctx)
	if err != nil {
		return fmt.Errorf("size of files: %w", err)
	}
	if used+more > s.perTeam {
		return errFull
	}
	return nil
}

// The library looks at 3 KB. That is too little for some Office documents, so it gets all of the start.
func init() { mimetype.SetLimit(0) }

func isOfType(start []byte, kind string) bool {
	for found := mimetype.Detect(start); found != nil; found = found.Parent() {
		if found.Is(kind) {
			return true
		}
	}
	return false
}

// cleanName keeps what can be in the name of a file on every computer. Signs that nobody sees could
// turn the name around, so that a program looks like a photo.
func cleanName(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) || strings.ContainsRune(`<>:"|?*`, r) {
			return -1
		}
		return r
	}, name)
	return strings.Trim(name, ". ")
}

func (s *Store) remove(name string) {
	// What stays behind, goes with Clean.
	_ = s.folder.Remove(name)
}

// keepAtLeast is longer than the time between two backups. So every file that was in use has been in one.
const keepAtLeast = 48 * time.Hour

// Clean removes content that no team uses: the record is gone, or something failed halfway.
func (s *Store) Clean(ctx context.Context) error {
	folder, err := s.folder.Open(".")
	if err != nil {
		return fmt.Errorf("read folder for files: %w", err)
	}
	defer folder.Close()
	entries, err := folder.ReadDir(-1)
	if err != nil {
		return fmt.Errorf("read folder for files: %w", err)
	}
	old := map[uuid.UUID]string{}
	for _, entry := range entries {
		id, err := uuid.Parse(strings.TrimSuffix(entry.Name(), ".part"))
		if err != nil {
			continue // not of this app
		}
		if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > keepAtLeast {
			old[id] = entry.Name()
		}
	}
	ids := make([]uuid.UUID, 0, len(old))
	for id := range old {
		ids = append(ids, id)
	}
	inUse, err := db.InCore(ctx, s.database, func(tx db.Tx) ([]uuid.UUID, error) { return queries.New(tx).FilesInUse(ctx, ids) })
	if err != nil {
		return fmt.Errorf("find files in use: %w", err)
	}
	for _, id := range inUse {
		delete(old, id)
	}
	for _, name := range old {
		s.remove(name)
	}
	return nil
}
