package items

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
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
	return job.Mail.Send(ctx, created.to, "New item: "+created.item,
		fmt.Sprintf("You created the item %q.\n\nThe items of the team: %s/t/%s/items\n", created.item, job.PublicURL, job.TeamID))
}
