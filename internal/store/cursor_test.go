package store

import (
	"testing"
)

func TestCursor(t *testing.T) {
	createdAt, id := now(), newID()
	gotTime, gotID, err := decodeCursor(encodeCursor(createdAt, id))
	if err != nil || !gotTime.Equal(createdAt) || gotID != id {
		t.Errorf("got %v, %v and error %v; want the same record back", gotTime, gotID, err)
	}
	for _, cursor := range []string{"x", "!", "MSwy", encodeCursor(createdAt, id)[1:]} {
		if _, _, err := decodeCursor(cursor); err != ErrBadCursor {
			t.Errorf("decodeCursor(%q): got error %v, want ErrBadCursor", cursor, err)
		}
	}
}
