package items

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/users"
)

// itemCreated sends an email to the author of a new item.
type itemCreated struct {
	ItemID uuid.UUID `json:"item_id"`
}

func (itemCreated) Kind() string { return "item_created" }

func init() { jobs.Register(sendItemCreated) }

func sendItemCreated(ctx context.Context, job jobs.Job, args itemCreated) error {
	type message struct{ to, item string }
	created, err := db.InTx(ctx, job.Team, func(tx db.Tx) (message, error) {
		author, err := users.Get(ctx, tx, job.UserID)
		if err != nil {
			return message{}, err
		}
		item, err := get(ctx, tx, args.ItemID)
		return message{to: author.Email, item: item.Fields.Name}, err
	})
	if errors.Is(err, db.ErrNotFound) {
		return nil // the item or the author is gone in the meantime
	}
	if err != nil {
		return err
	}
	return job.Mail.Send(ctx, created.to, mail.Message{
		Subject: mail.Text("New item: %s", created.item),
		Text:    []mail.Line{mail.Text("You created the item %s. These are the items of the team:", created.item)},
		Link:    fmt.Sprintf("%s/t/%s/items", job.PublicURL, job.TeamID),
	})
}
