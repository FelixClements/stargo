package db

import (
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/problem"
)

// ErrBadCursor means that a client sent a cursor that this app did not make.
var ErrBadCursor = problem.Invalid("The request is not valid: the cursor is not one of this app")

// EncodeCursor points at the last record of a page, for lists sorted by newest first.
func EncodeCursor(createdAt time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(createdAt.UnixMicro(), 10) + "," + id.String()))
}

// DecodeCursor returns a point after every record when the cursor is empty.
func DecodeCursor(cursor string) (time.Time, uuid.UUID, error) {
	if cursor == "" {
		return time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC), uuid.Max, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, uuid.Nil, ErrBadCursor
	}
	microText, idText, _ := strings.Cut(string(raw), ",")
	micro, err := strconv.ParseInt(microText, 10, 64)
	if err != nil {
		return time.Time{}, uuid.Nil, ErrBadCursor
	}
	id, err := uuid.Parse(idText)
	if err != nil || micro < 0 || micro > 253370764800000000 {
		return time.Time{}, uuid.Nil, ErrBadCursor
	}
	return time.UnixMicro(micro).UTC(), id, nil
}
