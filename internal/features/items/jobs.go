package items

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/jobs"
	"example.com/myapp/internal/core/mail"
	"example.com/myapp/internal/core/users"
)

// itemCreated sends an email after an item was created. Arguments are stored in
// the database: they are only IDs, and the job looks up the rest.
type itemCreated struct {
	OwnerID uuid.UUID `json:"owner_id"`
	ItemID  uuid.UUID `json:"item_id"`
}

func (itemCreated) Kind() string { return "item_created" }

type itemCreatedWorker struct {
	river.WorkerDefaults[itemCreated]
	database  *db.Database
	mail      *mail.Mailer
	publicURL string
}

func init() {
	jobs.Register(func(workers *river.Workers, deps jobs.Deps) {
		river.AddWorker(workers, &itemCreatedWorker{database: deps.Database, mail: deps.Mail, publicURL: deps.PublicURL})
	})
}

func (w *itemCreatedWorker) Work(ctx context.Context, job *river.Job[itemCreated]) error {
	message, err := db.InTx(ctx, w.database, func(tx db.Tx) (message, error) { return newItemMessage(ctx, tx, job.Args) })
	if errors.Is(err, db.ErrNotFound) {
		return nil // deleted in the meantime
	}
	if err != nil {
		return err
	}
	return w.mail.Send(ctx, message.to, "New item: "+message.item,
		fmt.Sprintf("You created the item %q.\n\nYour items: %s/items\n", message.item, w.publicURL))
}

type message struct{ to, item string }

func newItemMessage(ctx context.Context, tx db.Tx, args itemCreated) (message, error) {
	owner, err := users.Get(ctx, tx, args.OwnerID)
	if err != nil {
		return message{}, err
	}
	item, err := get(ctx, tx, owner, args.ItemID)
	return message{to: owner.Email, item: item.Name}, err
}
