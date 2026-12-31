package jobs

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"example.com/myapp/internal/platform"
	"example.com/myapp/internal/store"
)

// ItemCreated sends an email after an item was created. Arguments are stored in
// the database: they are only IDs, and the job looks up the rest.
type ItemCreated struct {
	OwnerID uuid.UUID `json:"owner_id"`
	ItemID  uuid.UUID `json:"item_id"`
}

func (ItemCreated) Kind() string { return "item_created" }

type itemCreatedWorker struct {
	river.WorkerDefaults[ItemCreated]
	store     *store.Store
	mail      *platform.Mailer
	publicURL string
}

func init() {
	register(func(workers *river.Workers, deps Deps) {
		river.AddWorker(workers, &itemCreatedWorker{store: deps.Store, mail: deps.Mail, publicURL: deps.PublicURL})
	})
}

func (w *itemCreatedWorker) Work(ctx context.Context, job *river.Job[ItemCreated]) error {
	owner, item, err := w.find(ctx, job.Args)
	if errors.Is(err, store.ErrNotFound) {
		return nil // deleted in the meantime
	}
	if err != nil {
		return err
	}
	return w.mail.Send(ctx, owner.Email, "New item: "+item.Name,
		fmt.Sprintf("You created the item %q.\n\nYour items: %s/items\n", item.Name, w.publicURL))
}

func (w *itemCreatedWorker) find(ctx context.Context, args ItemCreated) (store.Actor, store.Item, error) {
	owner, err := w.store.GetUser(ctx, args.OwnerID)
	if err != nil {
		return store.Actor{}, store.Item{}, err
	}
	item, err := w.store.GetItem(ctx, owner, args.ItemID)
	return owner, item, err
}
