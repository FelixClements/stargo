package db

import (
	"testing"
)

func TestCursor(t *testing.T) {
	createdAt, id := Now(), NewID()
	gotTime, gotID, err := DecodeCursor(EncodeCursor(createdAt, id))
	if err != nil || !gotTime.Equal(createdAt) || gotID != id {
		t.Errorf("got %v, %v and error %v; want the same record back", gotTime, gotID, err)
	}
	for _, cursor := range []string{"x", "!", "MSwy", EncodeCursor(createdAt, id)[1:]} {
		if _, _, err := DecodeCursor(cursor); err != ErrBadCursor {
			t.Errorf("DecodeCursor(%q): got error %v, want ErrBadCursor", cursor, err)
		}
	}
}
